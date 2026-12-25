package deploy

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ahmz1833/k8s-essentials/internal/catalog"
	"github.com/ahmz1833/k8s-essentials/internal/cluster"
	"github.com/ahmz1833/k8s-essentials/internal/run"
)

type fake struct {
	answers map[string]string
	streams []run.Command
}

func (f *fake) Read(_ context.Context, command run.Command) ([]byte, error) {
	for prefix, answer := range f.answers {
		if strings.Contains(command.String(), prefix) {
			return []byte(answer), nil
		}
	}
	return nil, nil
}

func (f *fake) Stream(_ context.Context, command run.Command) error {
	f.streams = append(f.streams, command)
	return nil
}

func newDeployer(t *testing.T, releases ...cluster.Release) (Deployer, *fake) {
	t.Helper()
	runner := &fake{answers: map[string]string{
		"kubectl --context test version": `{"serverVersion":{"gitVersion":"v1.33.2+k3s1"}}`,
		"helm plugin list":               "NAME\tVERSION\ndiff\t3.15.16\n",
		"helm list":                      `[]`,
	}}
	return Deployer{
		Cluster: &cluster.Cluster{Dir: t.TempDir(), Settings: cluster.Settings{Context: "test"}, Releases: releases},
		Runner:  runner,
		Out:     io.Discard,
	}, runner
}

func release(name string) cluster.Release {
	return cluster.Release{Enabled: true, Operator: catalog.Operator{
		Name: name, Namespace: name + "-system", Values: map[string]any{},
		Chart: catalog.Chart{Repository: "https://example.com", Name: name, Version: "1.0.0"},
	}}
}

func planOf(releases ...cluster.Release) *Plan {
	return &Plan{KubernetesVersion: "v1.33.2", Releases: releases}
}

func names(plan *Plan) []string {
	var names []string
	for _, release := range plan.Releases {
		names = append(names, release.Name)
	}
	return names
}

func TestPlanSkipsDisabledAndPreinstalledOperators(t *testing.T) {
	off := release("off")
	off.Enabled = false
	shipped := release("shipped")
	shipped.Preinstalled = &catalog.ObjectRef{Kind: "Deployment", Namespace: "kube-system", Name: "shipped"}
	deployer, runner := newDeployer(t, off, shipped, release("app"))
	runner.answers["get Deployment shipped"] = "deployment.apps/shipped"

	plan, err := deployer.Plan(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(plan); !slices.Equal(got, []string{"app"}) {
		t.Fatalf("got plan %v", got)
	}
}

func TestPlanKeepsManagingAnOperatorWeInstalled(t *testing.T) {
	shipped := release("shipped")
	shipped.Preinstalled = &catalog.ObjectRef{Kind: "Deployment", Namespace: "kube-system", Name: "shipped"}
	deployer, runner := newDeployer(t, shipped)
	runner.answers["get Deployment shipped"] = "deployment.apps/shipped"
	runner.answers["helm list"] = `[{"name":"shipped","namespace":"shipped-system","status":"deployed"}]`

	plan, err := deployer.Plan(t.Context(), nil)
	if err != nil || len(plan.Releases) != 1 || plan.Releases[0].Status != "deployed" {
		t.Fatalf("got plan %+v, error %v", plan, err)
	}
}

func TestPlanRefusesBadRequests(t *testing.T) {
	newer := release("newer")
	newer.MinKubernetes = "1.34"
	tests := map[string]struct {
		only []string
		edit func(*fake)
		want string
	}{
		"old cluster":      {nil, func(*fake) {}, "newer needs Kubernetes 1.34, but this cluster runs 1.33"},
		"unknown operator": {[]string{"ghost"}, func(*fake) {}, "ghost is not an enabled operator"},
		"no helm-diff":     {nil, func(f *fake) { f.answers["helm plugin list"] = "NAME\n" }, "helm-diff"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			deployer, runner := newDeployer(t, newer)
			test.edit(runner)
			_, err := deployer.Plan(t.Context(), test.only)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got error %v, want one containing %q", err, test.want)
			}
		})
	}
}

func TestDiffShowsOnlyChangedReleasesInOrder(t *testing.T) {
	deployer, runner := newDeployer(t)
	var out strings.Builder
	deployer.Out = &out
	runner.answers["app-b"] = "+ second"
	runner.answers["app-a"] = "+ first"
	same := release("same")
	same.Status = "deployed"

	changed, err := deployer.Diff(t.Context(), planOf(release("app-a"), same, release("app-b")))
	if err != nil {
		t.Fatal(err)
	}
	if got := names(changed); !slices.Equal(got, []string{"app-a", "app-b"}) {
		t.Fatalf("got changed releases %v", got)
	}
	first, second := strings.Index(out.String(), "+ first"), strings.Index(out.String(), "+ second")
	if first < 0 || second < first || strings.Contains(out.String(), "same") {
		t.Fatalf("got output %q", out.String())
	}
}

func TestDiffRetriesFailedReleases(t *testing.T) {
	deployer, _ := newDeployer(t)
	failed := release("app")
	failed.Status = "failed"
	changed, err := deployer.Diff(t.Context(), planOf(failed))
	if err != nil || len(changed.Releases) != 1 {
		t.Fatalf("got %+v, error %v", changed, err)
	}
}

func TestApplyCreatesNamespacesAndSecretsBeforeReleases(t *testing.T) {
	deployer, runner := newDeployer(t)
	if err := os.WriteFile(filepath.Join(deployer.Cluster.Dir, "secrets.sops.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	runner.answers["sops decrypt"] = "decrypted"
	runner.answers["helm show crds"] = "crds"
	privileged := release("app")
	privileged.Privileged = true

	if err := deployer.Apply(t.Context(), planOf(privileged)); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, command := range runner.streams {
		got = append(got, command.Name+" "+string(command.Stdin))
	}
	namespace := `{"apiVersion":"v1","kind":"Namespace","metadata":{"labels":{"pod-security.kubernetes.io/enforce":"privileged"},"name":"app-system"}}`
	want := []string{"kubectl " + namespace, "kubectl decrypted", "kubectl crds", "helm {}\n"}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	for _, command := range runner.streams {
		if strings.Contains(command.String(), "decrypted") {
			t.Fatal("a secret appears in a printed command")
		}
	}
}

func TestApplyIgnoresDownloadMessagesInCRDs(t *testing.T) {
	const pulled = "Pulled: example.com/app:1.0.0\nDigest: sha256:abc\n"
	tests := map[string]struct {
		output string
		want   []string
	}{
		"no CRDs": {pulled, []string{"helm"}},
		"CRDs":    {pulled + "---\nkind: X\n", []string{"kubectl ---\nkind: X\n", "helm"}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			deployer, runner := newDeployer(t)
			runner.answers["helm show crds"] = test.output
			if err := deployer.applyRelease(t.Context(), release("app")); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, command := range runner.streams {
				if command.Name == "helm" {
					got = append(got, "helm")
				} else {
					got = append(got, "kubectl "+string(command.Stdin))
				}
			}
			if !slices.Equal(got, test.want) {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestApplyLeavesOneDefaultStorageClass(t *testing.T) {
	deployer, runner := newDeployer(t)
	deployer.Cluster.Settings.DefaultStorageClass = "longhorn"
	runner.answers["get storageclass"] = `{"items":[
		{"metadata":{"name":"local-path","annotations":{"storageclass.kubernetes.io/is-default-class":"true"}}},
		{"metadata":{"name":"longhorn"}},
		{"metadata":{"name":"nfs"}}]}`

	if err := deployer.Apply(t.Context(), planOf()); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, command := range runner.streams {
		got = append(got, strings.Join(command.Args[len(command.Args)-2:], " "))
	}
	want := []string{"local-path " + defaultClassAnnotation + "=false", "longhorn " + defaultClassAnnotation + "=true"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDefaultStorageClassIsSetBeforeOperatorsThatNeedVolumes(t *testing.T) {
	deployer, runner := newDeployer(t)
	deployer.Cluster.Settings.DefaultStorageClass = "disk"
	runner.answers["get storageclass"] = `{"items":[{"metadata":{"name":"disk"}}]}`
	disk := release("disk")
	disk.Category = "storage"

	if err := deployer.Apply(t.Context(), planOf(release("app"), disk)); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, command := range runner.streams {
		line := command.String()
		switch {
		case strings.Contains(line, "annotate"):
			got = append(got, "default class")
		case strings.HasPrefix(line, "helm") && strings.Contains(line, "disk-system"):
			got = append(got, "disk")
		case strings.HasPrefix(line, "helm"):
			got = append(got, "app")
		}
	}
	if want := []string{"disk", "default class", "app"}; !slices.Equal(got, want) {
		t.Fatalf("got order %v, want %v", got, want)
	}
}
