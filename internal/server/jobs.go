package server

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/ahmz1833/k8s-essentials/internal/deploy"
)

// confirmTimeout frees a cluster when the browser was closed at the question.
const confirmTimeout = 15 * time.Minute

const (
	stateRunning   = "running"
	stateConfirm   = "confirm"
	stateDone      = "done"
	stateFailed    = "failed"
	stateCancelled = "cancelled"
)

// job is a change to one cluster: it shows a preview, waits for an answer, and applies.
type job struct {
	ID      string
	Cluster string

	mutex    sync.Mutex
	log      []byte
	context  string
	state    string
	declined bool
	problem  string
	releases []string
	grants   map[string][]byte
	// updated is closed and replaced whenever something changes.
	updated chan struct{}
	answer  chan bool
	cancel  context.CancelFunc
}

type jobView struct {
	ID       string   `json:"id"`
	Cluster  string   `json:"cluster"`
	Context  string   `json:"context"`
	State    string   `json:"state"`
	Problem  string   `json:"problem,omitempty"`
	Releases []string `json:"releases"`
	// Kubeconfigs can each be downloaded once.
	Kubeconfigs []string `json:"kubeconfigs"`
}

type jobs struct {
	mutex  sync.Mutex
	latest map[string]*job
	group  sync.WaitGroup
}

type work func(ctx context.Context, job *job) error

// start runs one job per cluster at a time, because Helm locks releases and files would change under a preview.
func (j *jobs) start(ctx context.Context, cluster string, do work) (*job, error) {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	if last := j.latest[cluster]; last != nil && last.active() {
		return nil, conflict("finish or cancel the change in progress first")
	}
	ctx, cancel := context.WithCancel(ctx)
	created := &job{
		ID: rand.Text(), Cluster: cluster, state: stateRunning, releases: []string{}, grants: map[string][]byte{},
		updated: make(chan struct{}), answer: make(chan bool), cancel: cancel,
	}
	j.latest[cluster] = created
	j.group.Go(func() {
		defer cancel()
		created.finish(ctx, do(ctx, created))
	})
	return created, nil
}

func (j *jobs) find(id string) *job {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	for _, job := range j.latest {
		if job.ID == id {
			return job
		}
	}
	return nil
}

func (j *jobs) of(cluster string) *job {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	return j.latest[cluster]
}

// whenIdle runs an edit only while no job uses the cluster's files.
func (j *jobs) whenIdle(cluster string, edit func() error) error {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	if last := j.latest[cluster]; last != nil && last.active() {
		return conflict("finish or cancel the change in progress first")
	}
	return edit()
}

func (j *job) change(edit func()) {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	edit()
	close(j.updated)
	j.updated = make(chan struct{})
}

func (j *job) active() bool {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	return j.state == stateRunning || j.state == stateConfirm
}

// Write adds to the log.
func (j *job) Write(output []byte) (int, error) {
	j.change(func() { j.log = append(j.log, output...) })
	return len(output), nil
}

func (j *job) finish(ctx context.Context, err error) {
	j.change(func() {
		switch {
		case err == nil && !j.declined:
			j.state = stateDone
		case err != nil && ctx.Err() == nil:
			j.state, j.problem = stateFailed, err.Error()
		case err != nil && !errors.Is(err, context.Canceled):
			// An interrupted Helm still reports what it left behind.
			j.state, j.problem = stateCancelled, err.Error()
		default:
			j.state = stateCancelled
		}
	})
}

// confirm asks the browser and waits. An empty plan can still hold namespaces and secrets to apply.
func (j *job) confirm(ctx context.Context, plan *deploy.Plan) bool {
	j.change(func() {
		j.state = stateConfirm
		for _, release := range plan.Releases {
			j.releases = append(j.releases, release.Name)
		}
	})
	accepted := false
	select {
	case accepted = <-j.answer:
	case <-ctx.Done():
	case <-time.After(confirmTimeout):
	}
	// A declined job still runs until it has undone its edits.
	j.change(func() { j.state, j.declined = stateRunning, !accepted })
	return accepted
}

// reply answers the question. It fails if none is open, such as after a second click.
func (j *job) reply(ctx context.Context, accepted bool) error {
	j.mutex.Lock()
	waiting := j.state == stateConfirm
	j.mutex.Unlock()
	if !waiting {
		return conflict("nothing is waiting for confirmation")
	}
	select {
	case j.answer <- accepted:
		return nil
	case <-time.After(time.Second):
		return conflict("nothing is waiting for confirmation")
	case <-ctx.Done():
		return ctx.Err()
	}
}

// take hands a kubeconfig over once, so that keys don't stay in memory.
func (j *job) take(identity string) []byte {
	var content []byte
	j.change(func() {
		content = j.grants[identity]
		delete(j.grants, identity)
	})
	return content
}

func (j *job) view() jobView {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	return j.viewLocked()
}

func (j *job) viewLocked() jobView {
	view := jobView{ID: j.ID, Cluster: j.Cluster, Context: j.context, State: j.state, Problem: j.problem, Releases: j.releases, Kubeconfigs: []string{}}
	for identity := range j.grants {
		view.Kubeconfigs = append(view.Kubeconfigs, identity)
	}
	return view
}

// since returns the state, the log after a position, and a channel that closes at the next change.
func (j *job) since(position int) (jobView, []byte, <-chan struct{}) {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	return j.viewLocked(), j.log[min(position, len(j.log)):], j.updated
}

var _ io.Writer = (*job)(nil)
