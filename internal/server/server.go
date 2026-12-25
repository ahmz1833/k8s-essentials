// Package server is the local web UI's API. It serves only the person who started it.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ahmz1833/k8s-essentials/internal/access"
	"github.com/ahmz1833/k8s-essentials/internal/catalog"
	"github.com/ahmz1833/k8s-essentials/internal/cluster"
	"github.com/ahmz1833/k8s-essentials/internal/deploy"
	"github.com/ahmz1833/k8s-essentials/internal/run"
	"github.com/ahmz1833/k8s-essentials/internal/schema"
	"github.com/ahmz1833/k8s-essentials/internal/status"
)

const maxBody = 1 << 20

type Server struct {
	// Root holds the catalog, charts, schemas and examples. Clusters holds a folder per cluster.
	Root     string
	Clusters string
	// Pages is the built web app.
	Pages fs.FS
	// Deployer prepares a cluster, sending the output of commands to a writer.
	Deployer func(name string, out io.Writer) (deploy.Deployer, error)
	Runner   run.Runner

	token string
	jobs  jobs
	// lifetime ends with the server and stops its jobs.
	lifetime context.Context //nolint:containedctx // Jobs outlive the request that starts them.
}

// Run serves until the context ends, then undoes changes nobody confirmed.
func (s *Server) Run(ctx context.Context, listener net.Listener, ready func(url string)) error {
	s.token = rand.Text()
	s.lifetime = ctx
	s.jobs.latest = map[string]*job{}
	address := listener.Addr().String()
	server := &http.Server{Handler: s.handler(address), ReadHeaderTimeout: 10 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	ready("http://" + address + "/?token=" + s.token)
	var err error
	select {
	case err = <-failed:
	case <-ctx.Done():
	}
	_ = server.Close()
	s.jobs.group.Wait()
	return err
}

func (s *Server) handler(address string) http.Handler {
	api := http.NewServeMux()
	handle := func(pattern string, do func(*http.Request) (any, error)) {
		api.HandleFunc(pattern, func(response http.ResponseWriter, request *http.Request) {
			result, err := do(request)
			respond(response, result, err)
		})
	}
	handle("GET /api/setup", s.setup)
	handle("GET /api/contexts", s.contexts)
	handle("GET /api/clusters", s.listClusters)
	handle("POST /api/clusters", s.addCluster)
	handle("GET /api/clusters/{cluster}", s.showCluster)
	handle("PUT /api/clusters/{cluster}/files/{path...}", s.saveFile)
	handle("DELETE /api/clusters/{cluster}/files/{path...}", s.deleteFile)
	handle("GET /api/clusters/{cluster}/suggestions", s.suggestions)
	handle("GET /api/clusters/{cluster}/status", s.status)
	handle("GET /api/clusters/{cluster}/access", s.listAccess)
	handle("POST /api/clusters/{cluster}/access", s.changeAccess)
	handle("POST /api/clusters/{cluster}/apply", s.apply)
	handle("POST /api/jobs/{job}/answer", s.answer)
	handle("POST /api/jobs/{job}/cancel", s.cancel)
	api.HandleFunc("GET /api/jobs/{job}/events", s.events)
	api.HandleFunc("POST /api/jobs/{job}/kubeconfig", s.downloadGrant)
	api.HandleFunc("POST /api/clusters/{cluster}/kubeconfig", s.downloadPipeline)
	api.Handle("GET /", http.FileServerFS(s.Pages))
	return s.guard(address, http.NewCrossOriginProtection().Handler(api))
}

// guard keeps other websites and other users of this computer out.
func (s *Server) guard(address string, next http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(address)
	hosts := []string{address, "localhost:" + port}
	cookieName := "k8s-essentials-" + port
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		// A hostile site can point its own name at 127.0.0.1, but can't change the Host header.
		if !slices.Contains(hosts, request.Host) {
			http.Error(response, "unknown host", http.StatusForbidden)
			return
		}
		header := response.Header()
		header.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; worker-src 'self' blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Cache-Control", "no-store")
		if s.valid(request.URL.Query().Get("token")) && request.URL.Path == "/" {
			http.SetCookie(response, &http.Cookie{Name: cookieName, Value: s.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode}) //nolint:gosec // The server has no TLS: it only listens on this computer.
			// A page rather than a redirect: browsers withhold strict cookies when another program opened the link.
			header.Set("Content-Type", "text/html; charset=utf-8")
			header.Set("Refresh", "0; url=/")
			return
		}
		cookie, err := request.Cookie(cookieName)
		if err != nil || !s.valid(cookie.Value) {
			http.Error(response, "Open the link that k8s-essentials ui printed in the terminal.", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(response, request)
	})
}

func (s *Server) valid(token string) bool {
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.token)) == 1
}

func respond(response http.ResponseWriter, result any, err error) {
	code := http.StatusOK
	if err != nil {
		code = http.StatusInternalServerError
		var known httpError
		if errors.As(err, &known) {
			code = known.status
		}
		result = map[string]string{"error": err.Error()}
	}
	response.Header().Set("Content-Type", "application/json")
	response.WriteHeader(code)
	_ = json.NewEncoder(response).Encode(result)
}

func decode(request *http.Request, into any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(nil, request.Body, maxBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return badRequest("invalid request: %s", err)
	}
	return nil
}

type chartInfo struct {
	Schema   json.RawMessage `json:"schema"`
	Defaults map[string]any  `json:"defaults"`
}

type operatorInfo struct {
	catalog.Operator
	Schema json.RawMessage `json:"schema"`
}

// setup returns everything the forms are built from.
func (s *Server) setup(*http.Request) (any, error) {
	operators, err := s.operators()
	if err != nil {
		return nil, err
	}
	settings, err := ordered(filepath.Join(s.Root, "schemas", "cluster.schema.json"), "")
	if err != nil {
		return nil, err
	}
	choices, err := ordered(filepath.Join(s.Root, "schemas", "operators.schema.json"), "")
	if err != nil {
		return nil, err
	}
	charts := map[string]chartInfo{}
	for _, name := range []string{"platform", "tenant"} {
		var chart chartInfo
		dir := filepath.Join(s.Root, "charts", name)
		if chart.Schema, err = ordered(filepath.Join(dir, "values.schema.json"), ""); err != nil {
			return nil, err
		}
		if err := schema.Decode(filepath.Join(dir, "values.yaml"), &chart.Defaults); err != nil {
			return nil, err
		}
		charts[name] = chart
	}
	examples, err := describe(filepath.Join(s.Root, "examples"))
	if err != nil {
		return nil, err
	}
	return map[string]any{"operators": operators, "clusterSchema": settings, "operatorsSchema": choices, "charts": charts, "examples": examples}, nil
}

func (s *Server) operators() ([]operatorInfo, error) {
	own := filepath.Join(s.Clusters, "catalog")
	operators, err := catalog.Load(s.Root, own)
	if err != nil {
		return nil, err
	}
	var infos []operatorInfo
	for _, operator := range operators {
		file := operator.Name + ".yaml"
		fields, err := ordered(filepath.Join(own, file), "schema")
		if errors.Is(err, fs.ErrNotExist) {
			fields, err = ordered(filepath.Join(s.Root, "catalog", "operators", file), "schema")
		}
		if err != nil {
			return nil, err
		}
		infos = append(infos, operatorInfo{Operator: operator, Schema: fields})
	}
	return infos, nil
}

type clusterInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Context     string `json:"context"`
}

func describe(parent string) ([]clusterInfo, error) {
	names, err := folders(parent)
	if err != nil {
		return nil, err
	}
	found := []clusterInfo{}
	for _, name := range names {
		info := clusterInfo{Name: name}
		// A broken file is still listed, so that it can be opened and repaired.
		var settings cluster.Settings
		if schema.Decode(filepath.Join(parent, name, "cluster.yaml"), &settings) == nil {
			info.Description, info.Context = settings.Description, settings.Context
		}
		found = append(found, info)
	}
	return found, nil
}

func (s *Server) contexts(request *http.Request) (any, error) {
	output, err := s.Runner.Read(request.Context(), run.Command{Name: "kubectl", Args: []string{"config", "get-contexts", "-o", "name"}})
	if err != nil {
		return nil, err
	}
	return append([]string{}, strings.Fields(string(output))...), nil
}

func (s *Server) listClusters(*http.Request) (any, error) {
	return describe(s.Clusters)
}

func (s *Server) addCluster(request *http.Request) (any, error) {
	var body struct {
		Name    string `json:"name"`
		Example string `json:"example"`
		Context string `json:"context"`
	}
	if err := decode(request, &body); err != nil {
		return nil, err
	}
	return body, createCluster(filepath.Join(s.Root, "examples"), s.Clusters, body.Name, body.Example, body.Context)
}

func (s *Server) clusterDir(request *http.Request) (name, dir string, err error) {
	name = request.PathValue("cluster")
	names, err := folders(s.Clusters)
	if err != nil {
		return "", "", err
	}
	if !slices.Contains(names, name) {
		return "", "", httpError{status: http.StatusNotFound, message: "there is no cluster named " + name}
	}
	return name, filepath.Join(s.Clusters, name), nil
}

func (s *Server) showCluster(request *http.Request) (any, error) {
	name, dir, err := s.clusterDir(request)
	if err != nil {
		return nil, err
	}
	files, err := readConfig(dir)
	if err != nil {
		return nil, err
	}
	extras, err := extraFiles(dir)
	if err != nil {
		return nil, err
	}
	view := map[string]any{"name": name, "files": files, "extras": extras, "problem": s.check(name), "job": nil}
	if last := s.jobs.of(name); last != nil {
		view["job"] = last.view()
	}
	return view, nil
}

func (s *Server) check(name string) string {
	if _, err := s.Deployer(name, io.Discard); err != nil {
		return strings.ReplaceAll(err.Error(), filepath.Join(s.Clusters, name)+string(filepath.Separator), "")
	}
	return ""
}

func (s *Server) saveFile(request *http.Request) (any, error) {
	name, dir, err := s.clusterDir(request)
	if err != nil {
		return nil, err
	}
	var body struct {
		Content string `json:"content"`
		Version string `json:"version"`
	}
	if err := decode(request, &body); err != nil {
		return nil, err
	}
	var version string
	err = s.jobs.whenIdle(name, func() error {
		version, err = writeConfig(dir, request.PathValue("path"), body.Content, body.Version)
		return err
	})
	// Settings that depend on another file may be saved before that one, so problems are shown but don't block.
	return map[string]string{"version": version, "problem": s.check(name)}, err
}

func (s *Server) deleteFile(request *http.Request) (any, error) {
	name, dir, err := s.clusterDir(request)
	if err != nil {
		return nil, err
	}
	err = s.jobs.whenIdle(name, func() error {
		return deleteTenant(dir, request.PathValue("path"), request.URL.Query().Get("version"))
	})
	return map[string]string{}, err
}

func (s *Server) suggestions(request *http.Request) (any, error) {
	name, dir, err := s.clusterDir(request)
	if err != nil {
		return nil, err
	}
	secrets, err := secretNames(filepath.Join(dir, "secrets.sops.yaml"))
	if err != nil {
		return nil, err
	}
	classes := []string{}
	// Without a connection the fields still accept any text.
	if deployer, err := s.Deployer(name, io.Discard); err == nil {
		output, err := s.Runner.Read(request.Context(), run.Command{Name: "kubectl", Args: []string{
			"--context", deployer.Cluster.Settings.Context, "get", "storageclasses", "-o", "name", "--request-timeout=5s",
		}})
		if err == nil {
			for _, class := range strings.Fields(string(output)) {
				classes = append(classes, class[strings.LastIndex(class, "/")+1:])
			}
		}
	}
	return map[string]any{"secret-name": secrets, "storage-class": classes}, nil
}

func (s *Server) status(request *http.Request) (any, error) {
	deployer, err := s.load(request)
	if err != nil {
		return nil, err
	}
	return status.Read(request.Context(), s.Runner, deployer.Cluster)
}

func (s *Server) listAccess(request *http.Request) (any, error) {
	deployer, err := s.load(request)
	if err != nil {
		return nil, err
	}
	return access.List(request.Context(), deployer)
}

func (s *Server) load(request *http.Request) (deploy.Deployer, error) {
	name, _, err := s.clusterDir(request)
	if err != nil {
		return deploy.Deployer{}, err
	}
	return s.Deployer(name, io.Discard)
}

func (s *Server) startJob(request *http.Request, do func(ctx context.Context, name string, job *job) error) (any, error) {
	name, _, err := s.clusterDir(request)
	if err != nil {
		return nil, err
	}
	started, err := s.jobs.start(s.lifetime, name, func(ctx context.Context, job *job) error { return do(ctx, name, job) })
	if err != nil {
		return nil, err
	}
	return started.view(), nil
}

// apply previews the releases, or all if none is named, and installs them once confirmed.
func (s *Server) apply(request *http.Request) (any, error) {
	var body struct {
		Only []string `json:"only"`
	}
	if err := decode(request, &body); err != nil {
		return nil, err
	}
	return s.startJob(request, func(ctx context.Context, name string, job *job) error {
		deployer, err := s.Deployer(name, job)
		if err != nil {
			return err
		}
		plan, err := deployer.Preview(ctx, body.Only)
		if err != nil || !job.confirm(ctx, plan) {
			return err
		}
		return deployer.Apply(ctx, plan)
	})
}

type accessRequest struct {
	Action  string `json:"action"`
	Tenant  string `json:"tenant"`
	Name    string `json:"name"`
	Role    string `json:"role"`
	KeepOld bool   `json:"keepOld"`
}

func (r accessRequest) edit() (access.Edit, error) {
	switch r.Action {
	case "add-user":
		return access.AddPerson(r.Name, r.Role), nil
	case "add-pipeline":
		return access.AddPipeline(r.Name), nil
	case "rotate":
		return access.Rotate(r.Name, r.KeepOld), nil
	case "revoke":
		return access.Revoke(r.Name), nil
	}
	return nil, badRequest("unknown action %q", r.Action)
}

func (s *Server) changeAccess(request *http.Request) (any, error) {
	var body accessRequest
	if err := decode(request, &body); err != nil {
		return nil, err
	}
	edit, err := body.edit()
	if err != nil {
		return nil, err
	}
	return s.startJob(request, func(ctx context.Context, name string, job *job) error {
		return access.Change{
			Load:    func() (deploy.Deployer, error) { return s.Deployer(name, job) },
			Tenant:  body.Tenant,
			Edit:    edit,
			Confirm: func(plan *deploy.Plan) bool { return job.confirm(ctx, plan) },
			Ready:   func(string) error { return nil },
			Deliver: func(identity string, content []byte) error {
				job.change(func() { job.grants[identity] = content })
				return nil
			},
			Out: job,
		}.Run(ctx)
	})
}

func (s *Server) answer(request *http.Request) (any, error) {
	var body struct {
		Accept bool `json:"accept"`
	}
	if err := decode(request, &body); err != nil {
		return nil, err
	}
	job := s.jobs.find(request.PathValue("job"))
	if job == nil {
		return nil, unknownJob
	}
	return map[string]string{}, job.reply(request.Context(), body.Accept)
}

func (s *Server) cancel(request *http.Request) (any, error) {
	job := s.jobs.find(request.PathValue("job"))
	if job == nil {
		return nil, unknownJob
	}
	job.cancel()
	return map[string]string{}, nil
}

var unknownJob = httpError{status: http.StatusNotFound, message: "this change is no longer known"}

// events streams the log and state of a job until it ends.
func (s *Server) events(response http.ResponseWriter, request *http.Request) {
	job := s.jobs.find(request.PathValue("job"))
	if job == nil {
		respond(response, nil, unknownJob)
		return
	}
	response.Header().Set("Content-Type", "text/event-stream")
	stream := http.NewResponseController(response)
	position := 0
	for {
		// The state is read first: once it is final, the log that follows is complete.
		view := job.view()
		output, updated := job.since(position)
		position += len(output)
		event, err := json.Marshal(map[string]any{"job": view, "log": string(output)})
		if err != nil {
			return
		}
		if _, err := fmt.Fprintf(response, "data: %s\n\n", event); err != nil || stream.Flush() != nil {
			return
		}
		select {
		case <-updated:
		case <-request.Context().Done():
			return
		case <-s.lifetime.Done():
			return
		}
	}
}

func (s *Server) downloadGrant(response http.ResponseWriter, request *http.Request) {
	job := s.jobs.find(request.PathValue("job"))
	if job == nil {
		respond(response, nil, unknownJob)
		return
	}
	content := job.take(request.FormValue("identity"))
	if content == nil {
		respond(response, nil, httpError{status: http.StatusGone, message: "this kubeconfig was already downloaded; rotate it to get a new one"})
		return
	}
	sendFile(response, content)
}

func (s *Server) downloadPipeline(response http.ResponseWriter, request *http.Request) {
	deployer, err := s.load(request)
	if err != nil {
		respond(response, nil, err)
		return
	}
	content, _, err := access.PipelineKubeconfig(request.Context(), deployer, request.FormValue("tenant"), request.FormValue("pipeline"))
	if err != nil {
		respond(response, nil, err)
		return
	}
	sendFile(response, content)
}

func sendFile(response http.ResponseWriter, content []byte) {
	response.Header().Set("Content-Type", "application/octet-stream")
	_, _ = response.Write(content) //nolint:gosec // The type above keeps browsers from showing it as a page.
}
