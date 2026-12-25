// Package status reads the health of a cluster. It never changes anything.
package status

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/ahmz1833/k8s-essentials/internal/cluster"
	"github.com/ahmz1833/k8s-essentials/internal/run"
)

const startupGrace = 10 * time.Minute

type Report struct {
	KubernetesVersion     string        `json:"kubernetesVersion"`
	Nodes                 []Node        `json:"nodes"`
	Releases              []Release     `json:"releases"`
	Quotas                []Quota       `json:"quotas"`
	Pods                  []Pod         `json:"pods"`
	Certificates          []Certificate `json:"certificates"`
	Databases             []Database    `json:"databases"`
	DefaultStorageClasses []string      `json:"defaultStorageClasses"`
	// Problems are the parts that could not be read.
	Problems []string `json:"problems"`
}

type Node struct {
	Name    string `json:"name"`
	Ready   bool   `json:"ready"`
	Version string `json:"version"`
	// Warnings are conditions such as DiskPressure, and a node closed for new pods.
	Warnings []string `json:"warnings"`
}

type Release struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Status    string `json:"status"`
	// Version is what runs, and Wanted what the files ask for. Charts of this repository have no Wanted.
	Version string    `json:"version"`
	Wanted  string    `json:"wanted,omitempty"`
	Updated time.Time `json:"updated"`
}

type Quota struct {
	Namespace string            `json:"namespace"`
	Hard      map[string]string `json:"hard"`
	Used      map[string]string `json:"used"`
}

type Pod struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Reason    string `json:"reason"`
	Restarts  int    `json:"restarts"`
}

type Certificate struct {
	Namespace string    `json:"namespace"`
	Name      string    `json:"name"`
	Ready     bool      `json:"ready"`
	Expires   time.Time `json:"expires,omitzero"`
}

type Database struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Instances int    `json:"instances"`
	Ready     int    `json:"ready"`
	Backup    bool   `json:"backup"`
	// BackupFailed also covers changes that can't be archived.
	BackupFailed bool `json:"backupFailed"`
	// Replica marks a copy of another database, which needs no backup of its own.
	Replica bool `json:"replica"`
}

type metadata struct {
	Name        string            `json:"name"`
	Namespace   string            `json:"namespace"`
	Annotations map[string]string `json:"annotations"`
	Created     time.Time         `json:"creationTimestamp"`
}

type condition struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type reader struct {
	run.Runner
	context string
}

// Read collects every part at once. One that fails is listed in Problems instead of hiding the others.
func Read(ctx context.Context, runner run.Runner, target *cluster.Cluster) (Report, error) {
	read := reader{Runner: runner, context: target.Settings.Context}
	report := Report{}
	var err error
	if report.KubernetesVersion, err = read.version(ctx); err != nil {
		return report, err
	}
	parts := []func() error{
		func() (err error) { report.Nodes, err = read.nodes(ctx); return },
		func() (err error) { report.Releases, err = read.releases(ctx, target); return },
		func() (err error) { report.Quotas, err = read.quotas(ctx); return },
		func() (err error) { report.Pods, err = read.pods(ctx, time.Now()); return },
		func() (err error) { report.Certificates, err = read.certificates(ctx); return },
		func() (err error) { report.Databases, err = read.databases(ctx); return },
		func() (err error) { report.DefaultStorageClasses, err = read.defaultStorageClasses(ctx); return },
	}
	failures := make([]error, len(parts))
	var group errgroup.Group
	for i, part := range parts {
		group.Go(func() error {
			failures[i] = part()
			return nil
		})
	}
	_ = group.Wait()
	report.Problems = []string{}
	for _, failure := range failures {
		if failure != nil {
			report.Problems = append(report.Problems, failure.Error())
		}
	}
	return report, ctx.Err()
}

func (r reader) version(ctx context.Context) (string, error) {
	var version struct {
		ServerVersion struct {
			GitVersion string `json:"gitVersion"`
		} `json:"serverVersion"`
	}
	err := r.json(ctx, &version, "version", "-o", "json", "--request-timeout=10s")
	return version.ServerVersion.GitVersion, err
}

func (r reader) nodes(ctx context.Context) ([]Node, error) {
	var list struct {
		Items []struct {
			Metadata metadata `json:"metadata"`
			Spec     struct {
				Unschedulable bool `json:"unschedulable"`
			} `json:"spec"`
			Status struct {
				Conditions []condition `json:"conditions"`
				NodeInfo   struct {
					KubeletVersion string `json:"kubeletVersion"`
				} `json:"nodeInfo"`
			} `json:"status"`
		} `json:"items"`
	}
	err := r.list(ctx, &list, "nodes")
	nodes := []Node{}
	for _, item := range list.Items {
		node := Node{Name: item.Metadata.Name, Version: item.Status.NodeInfo.KubeletVersion, Warnings: []string{}}
		if item.Spec.Unschedulable {
			node.Warnings = append(node.Warnings, "Cordoned")
		}
		for _, condition := range item.Status.Conditions {
			switch {
			case condition.Type == "Ready":
				node.Ready = condition.Status == "True"
			case condition.Status == "True":
				node.Warnings = append(node.Warnings, condition.Type)
			}
		}
		nodes = append(nodes, node)
	}
	return nodes, err
}

func (r reader) releases(ctx context.Context, target *cluster.Cluster) ([]Release, error) {
	output, err := r.Read(ctx, run.Command{Name: "helm", Args: []string{
		"list", "--all-namespaces", "--output", "json", "--max", "0", "--time-format", time.RFC3339, "--kube-context", r.context,
	}})
	if err != nil {
		return []Release{}, err
	}
	var installed []struct {
		Name      string    `json:"name"`
		Namespace string    `json:"namespace"`
		Status    string    `json:"status"`
		Chart     string    `json:"chart"`
		Updated   time.Time `json:"updated"`
	}
	if err := json.Unmarshal(output, &installed); err != nil {
		return []Release{}, err
	}
	releases := []Release{}
	for _, wanted := range target.Releases {
		release := Release{Name: wanted.Name, Namespace: wanted.Namespace}
		for _, found := range installed {
			if found.Name == wanted.Name && found.Namespace == wanted.Namespace && found.Status != "uninstalled" {
				release.Status, release.Updated = found.Status, found.Updated
				release.Version = chartVersion(found.Chart)
			}
		}
		if wanted.Enabled {
			release.Wanted = wanted.Chart.Version
		}
		if wanted.Enabled || release.Status != "" {
			releases = append(releases, release)
		}
	}
	return releases, nil
}

// chartVersion splits a chart such as traefik-43.4.0, whose name may hold dashes too.
func chartVersion(chart string) string {
	parts := strings.Split(chart, "-")
	for i, part := range parts[1:] {
		if digits := strings.TrimPrefix(part, "v"); digits != "" && digits[0] >= '0' && digits[0] <= '9' && strings.Contains(digits, ".") {
			return strings.Join(parts[i+1:], "-")
		}
	}
	return ""
}

func (r reader) quotas(ctx context.Context) ([]Quota, error) {
	var list struct {
		Items []struct {
			Metadata metadata `json:"metadata"`
			Status   struct {
				Hard map[string]string `json:"hard"`
				Used map[string]string `json:"used"`
			} `json:"status"`
		} `json:"items"`
	}
	err := r.list(ctx, &list, "resourcequotas", "--all-namespaces")
	quotas := []Quota{}
	for _, item := range list.Items {
		quotas = append(quotas, Quota{Namespace: item.Metadata.Namespace, Hard: item.Status.Hard, Used: item.Status.Used})
	}
	return quotas, err
}

type containerStatus struct {
	RestartCount int  `json:"restartCount"`
	Ready        bool `json:"ready"`
	State        struct {
		Waiting *struct {
			Reason string `json:"reason"`
		} `json:"waiting"`
	} `json:"state"`
}

type podStatus struct {
	Phase          string            `json:"phase"`
	Reason         string            `json:"reason"`
	Conditions     []condition       `json:"conditions"`
	InitContainers []containerStatus `json:"initContainerStatuses"`
	Containers     []containerStatus `json:"containerStatuses"`
}

func (r reader) pods(ctx context.Context, now time.Time) ([]Pod, error) {
	var list struct {
		Items []struct {
			Metadata metadata  `json:"metadata"`
			Status   podStatus `json:"status"`
		} `json:"items"`
	}
	err := r.list(ctx, &list, "pods", "--all-namespaces", "--field-selector", "status.phase!=Succeeded")
	pods := []Pod{}
	for _, item := range list.Items {
		reason := failure(item.Status, now.Sub(item.Metadata.Created))
		if reason == "" {
			continue
		}
		pod := Pod{Namespace: item.Metadata.Namespace, Name: item.Metadata.Name, Reason: reason}
		for _, container := range slices.Concat(item.Status.InitContainers, item.Status.Containers) {
			pod.Restarts += container.RestartCount
		}
		pods = append(pods, pod)
	}
	return pods, err
}

// failure explains why a pod doesn't work, or returns nothing if it does or is still starting.
func failure(status podStatus, age time.Duration) string {
	if status.Phase == "Failed" {
		if status.Reason != "" {
			return status.Reason
		}
		return "Failed"
	}
	for _, container := range slices.Concat(status.InitContainers, status.Containers) {
		if waiting := container.State.Waiting; waiting != nil && waiting.Reason != "ContainerCreating" && waiting.Reason != "PodInitializing" {
			return waiting.Reason
		}
	}
	if age < startupGrace {
		return ""
	}
	for _, condition := range status.Conditions {
		if condition.Type == "PodScheduled" && condition.Status == "False" {
			return "Unschedulable"
		}
	}
	if status.Phase == "Pending" {
		return "Pending"
	}
	for _, container := range status.Containers {
		if !container.Ready {
			return "NotReady"
		}
	}
	return ""
}

func (r reader) certificates(ctx context.Context) ([]Certificate, error) {
	var list struct {
		Items []struct {
			Metadata metadata `json:"metadata"`
			Status   struct {
				NotAfter   time.Time   `json:"notAfter"`
				Conditions []condition `json:"conditions"`
			} `json:"status"`
		} `json:"items"`
	}
	err := r.optional(ctx, &list, "cert-manager.io", "certificates")
	certificates := []Certificate{}
	for _, item := range list.Items {
		certificates = append(certificates, Certificate{
			Namespace: item.Metadata.Namespace, Name: item.Metadata.Name, Expires: item.Status.NotAfter,
			Ready: slices.ContainsFunc(item.Status.Conditions, func(c condition) bool { return c.Type == "Ready" && c.Status == "True" }),
		})
	}
	slices.SortFunc(certificates, func(a, b Certificate) int { return a.Expires.Compare(b.Expires) })
	return certificates, err
}

func (r reader) databases(ctx context.Context) ([]Database, error) {
	var clusters struct {
		Items []struct {
			Metadata metadata `json:"metadata"`
			Spec     struct {
				Instances int `json:"instances"`
				Replica   struct {
					Enabled bool `json:"enabled"`
				} `json:"replica"`
			} `json:"spec"`
			Status struct {
				ReadyInstances int         `json:"readyInstances"`
				Conditions     []condition `json:"conditions"`
			} `json:"status"`
		} `json:"items"`
	}
	var schedules struct {
		Items []struct {
			Metadata metadata `json:"metadata"`
			Spec     struct {
				Suspend bool `json:"suspend"`
				Cluster struct {
					Name string `json:"name"`
				} `json:"cluster"`
			} `json:"spec"`
		} `json:"items"`
	}
	err := errors.Join(
		r.optional(ctx, &clusters, "postgresql.cnpg.io", "clusters"),
		r.optional(ctx, &schedules, "postgresql.cnpg.io", "scheduledbackups"),
	)
	databases := []Database{}
	for _, item := range clusters.Items {
		database := Database{
			Namespace: item.Metadata.Namespace, Name: item.Metadata.Name,
			Instances: item.Spec.Instances, Ready: item.Status.ReadyInstances, Replica: item.Spec.Replica.Enabled,
		}
		for _, condition := range item.Status.Conditions {
			if (condition.Type == "LastBackupSucceeded" || condition.Type == "ContinuousArchiving") && condition.Status == "False" {
				database.BackupFailed = true
			}
		}
		for _, schedule := range schedules.Items {
			if !schedule.Spec.Suspend && schedule.Metadata.Namespace == database.Namespace && schedule.Spec.Cluster.Name == database.Name {
				database.Backup = true
			}
		}
		databases = append(databases, database)
	}
	return databases, err
}

func (r reader) defaultStorageClasses(ctx context.Context) ([]string, error) {
	var list struct {
		Items []struct {
			Metadata metadata `json:"metadata"`
		} `json:"items"`
	}
	err := r.list(ctx, &list, "storageclasses")
	names := []string{}
	for _, item := range list.Items {
		if item.Metadata.Annotations["storageclass.kubernetes.io/is-default-class"] == "true" {
			names = append(names, item.Metadata.Name)
		}
	}
	return names, err
}

// optional lists objects of an operator that may not be installed.
func (r reader) optional(ctx context.Context, into any, group, resource string) error {
	name := resource + "." + group
	found, err := r.Read(ctx, r.kubectl("get", "customresourcedefinition", name, "--ignore-not-found", "-o", "name"))
	if err != nil || len(found) == 0 {
		return err
	}
	return r.list(ctx, into, name, "--all-namespaces")
}

func (r reader) list(ctx context.Context, into any, args ...string) error {
	return r.json(ctx, into, append([]string{"get", "-o", "json", "--request-timeout=20s"}, args...)...)
}

func (r reader) json(ctx context.Context, into any, args ...string) error {
	output, err := r.Read(ctx, r.kubectl(args...))
	if err != nil {
		return err
	}
	return json.Unmarshal(output, into)
}

func (r reader) kubectl(args ...string) run.Command {
	return run.Command{Name: "kubectl", Args: append([]string{"--context", r.context}, args...)}
}
