package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ahmz1833/k8s-essentials/internal/catalog"
	"github.com/ahmz1833/k8s-essentials/internal/cluster"
	"github.com/ahmz1833/k8s-essentials/internal/run"
)

type fake struct {
	mutex   sync.Mutex
	answers map[string]string
	streams []run.Command
	// failures counts how many downloads fail before one works.
	failures int
	pulls    int
}

func (f *fake) Read(_ context.Context, command run.Command) ([]byte, error) {
	if len(command.Args) > 0 && command.Args[0] == "pull" {
		f.mutex.Lock()
		defer f.mutex.Unlock()
		f.pulls++
		if f.pulls <= f.failures {
			return nil, errors.New("503")
		}
		destination := command.Args[len(command.Args)-1]
		return nil, os.WriteFile(filepath.Join(destination, "any-name.tgz"), nil, 0o600)
	}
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
		Cluster:  &cluster.Cluster{Dir: t.TempDir(), Settings: cluster.Settings{Context: "test"}, Releases: releases},
		Runner:   runner,
		Out:      io.Discard,
		CacheDir: t.TempDir(),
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
		"unknown operator": {[]string{"ghost"}, func(*fake) {}, "ghost is not enabled in this cluster"},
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

func TestDiffAsksTheServerOnlyWhenItKnowsEveryResource(t *testing.T) {
	platform := release("platform")
	platform.Status, platform.Requires = "deployed", []string{"operator"}
	for status, fromServer := range map[string]bool{"": false, "deployed": true} {
		deployer, runner := newDeployer(t)
		operator := release("operator")
		operator.Status = status
		runner.answers["--dry-run=server --reset-values platform"] = "+ from the server"
		changed, err := deployer.Diff(t.Context(), planOf(operator, platform))
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Contains(names(changed), "platform"); got != fromServer {
			t.Errorf("operator status %q: asked the server: %v", status, got)
		}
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
	privileged := release("app")
	privileged.Privileged = true
	deployer, runner := newDeployer(t, privileged)
	if err := os.WriteFile(filepath.Join(deployer.Cluster.Dir, "secrets.sops.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	runner.answers["sops decrypt"] = "decrypted"
	runner.answers["helm show crds"] = "crds"
	if err := deployer.Apply(t.Context(), planOf(privileged)); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, command := range runner.streams {
		got = append(got, command.Name+" "+string(command.Stdin))
	}
	namespace := `{"apiVersion":"v1","items":[{"apiVersion":"v1","kind":"Namespace","metadata":{"labels":{"pod-security.kubernetes.io/enforce":"privileged"},"name":"app-system"}}],"kind":"List"}`
	want := []string{"kubectl " + namespace, "kubectl decrypted", "kubectl crds", "helm "}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	for _, command := range runner.streams {
		if strings.Contains(command.String(), "decrypted") {
			t.Fatal("a secret appears in a printed command")
		}
	}
}

func TestChartsAreDownloadedOnceWithRetries(t *testing.T) {
	deployer, runner := newDeployer(t, release("app"))
	runner.failures = 2
	var path string
	for range 2 {
		plan, err := deployer.Plan(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		path = plan.Releases[0].ChartPath
	}
	if _, err := os.Stat(path); err != nil || filepath.Base(path) != "app-1.0.0.tgz" {
		t.Fatalf("got chart %q, error %v", path, err)
	}
	if runner.pulls != 3 {
		t.Fatalf("got %d downloads, want 2 failures and 1 success", runner.pulls)
	}
}

func TestFailedDownloadLeavesNothingInTheCache(t *testing.T) {
	deployer, runner := newDeployer(t, release("app"))
	runner.failures = downloadAttempts
	if _, err := deployer.Plan(t.Context(), nil); err == nil {
		t.Fatal("got no error")
	}
	files, _ := filepath.Glob(filepath.Join(deployer.CacheDir, "charts", "*", "*"))
	if len(files) > 0 {
		t.Fatalf("left %v", files)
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
		if !slices.Contains(command.Args, "annotate") {
			continue
		}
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

func TestExportWritesAnInstallScriptInOrder(t *testing.T) {
	disk := release("disk")
	disk.Category = "storage"
	off := release("off")
	off.Enabled = false
	deployer, runner := newDeployer(t, release("app"), disk, off)
	deployer.Cluster.Settings.DefaultStorageClass = "disk"
	runner.answers["helm show crds"] = "crds"
	if err := os.WriteFile(filepath.Join(deployer.Cluster.Dir, "secrets.sops.yaml"), []byte("encrypted"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "out")
	if err := deployer.Export(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(filepath.Join(dir, "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	rest := string(script)
	for _, part := range []string{"namespaces.json", "sops decrypt", "charts/disk-1.0.0.tgz", "storageclass disk", "charts/app-1.0.0.tgz"} {
		_, after, found := strings.Cut(rest, part)
		if !found {
			t.Fatalf("%q is missing or out of order in:\n%s", part, script)
		}
		rest = after
	}
	if strings.Contains(string(script), "off") {
		t.Fatal("a disabled operator was exported")
	}
	for _, file := range []string{"values/app.yaml", "charts/app-1.0.0.tgz", "namespaces.json"} {
		if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
			t.Error(err)
		}
	}
	if err := deployer.Export(t.Context(), dir); err == nil {
		t.Fatal("overwrote an existing folder")
	}
}

func TestHelmForgetsValuesThatWereRemoved(t *testing.T) {
	deployer, runner := newDeployer(t, release("app"))
	if err := deployer.Apply(t.Context(), planOf(release("app"))); err != nil {
		t.Fatal(err)
	}
	last := runner.streams[len(runner.streams)-1]
	if last.Name != "helm" || !slices.Contains(last.Args, "--reset-values") {
		t.Fatalf("got %s", last)
	}
}

func TestTenantNamespacesCanBeAdoptedByHelm(t *testing.T) {
	admin, tenant := release("platform"), release("tenant-red")
	admin.Namespace, admin.Privileged = "admin", true
	tenant.Namespace, tenant.Tenant, tenant.TenantNamespaces = "admin", "red", []string{"red"}
	manifest, err := namespaceList([]cluster.Release{admin, tenant})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"apiVersion":"v1","items":[` +
		`{"apiVersion":"v1","kind":"Namespace","metadata":{"labels":{"pod-security.kubernetes.io/enforce":"privileged"},"name":"admin"}},` +
		`{"apiVersion":"v1","kind":"Namespace","metadata":{"annotations":{"meta.helm.sh/release-name":"tenant-red","meta.helm.sh/release-namespace":"admin"},` +
		`"labels":{"app.kubernetes.io/managed-by":"Helm","k8s-essentials.io/tenant":"red"},"name":"red"}}],"kind":"List"}`
	if string(manifest) != want {
		t.Fatalf("got\n%s\nwant\n%s", manifest, want)
	}
}

func TestPartialInstallNeedsWhatItDependsOn(t *testing.T) {
	base, app := release("base"), release("app")
	app.Requires = []string{"base"}
	deployer, runner := newDeployer(t, base, app)
	if _, err := deployer.Plan(t.Context(), []string{"app"}); err == nil || !strings.Contains(err.Error(), "app needs base") {
		t.Fatalf("got error %v", err)
	}
	if _, err := deployer.Plan(t.Context(), []string{"app", "base"}); err != nil {
		t.Fatalf("both picked: %v", err)
	}
	runner.answers["helm list"] = `[{"name":"base","namespace":"base-system","status":"deployed"}]`
	if _, err := deployer.Plan(t.Context(), []string{"app"}); err != nil {
		t.Fatalf("already installed: %v", err)
	}
}

func TestTenantsNeverTakeOverOthersNamespaces(t *testing.T) {
	tenant := release("tenant-red")
	tenant.Tenant, tenant.TenantNamespaces = "red", []string{"red"}
	deployer, runner := newDeployer(t, tenant)
	existing := `{"items":[{"metadata":{"name":"red","annotations":{"meta.helm.sh/release-name":"%s"}}}]}`

	runner.answers["get namespaces"] = fmt.Sprintf(existing, "tenant-red")
	if _, err := deployer.Plan(t.Context(), nil); err != nil {
		t.Fatalf("its own namespace: %v", err)
	}
	for _, owner := range []string{"", "tenant-blue"} {
		runner.answers["get namespaces"] = fmt.Sprintf(existing, owner)
		if _, err := deployer.Plan(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "does not belong to tenant-red") {
			t.Fatalf("owner %q: got error %v", owner, err)
		}
	}
}

func TestPartialInstallLeavesTheRestAlone(t *testing.T) {
	app, other := release("app"), release("other")
	deployer, runner := newDeployer(t, app, other)
	deployer.Cluster.Settings.DefaultStorageClass = "disk"
	runner.answers["get storageclass"] = `{"items":[{"metadata":{"name":"disk"}}]}`
	runner.answers["sops decrypt"] = "metadata: {name: a, namespace: app-system}\n---\nmetadata: {name: b, namespace: other-system}\n"
	if err := os.WriteFile(deployer.Cluster.SecretsPath(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	plan, err := deployer.Plan(t.Context(), []string{"app"})
	if err != nil {
		t.Fatal(err)
	}
	if err := deployer.Apply(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	for _, command := range runner.streams {
		if text := command.String() + string(command.Stdin); strings.Contains(text, "other") || strings.Contains(text, "storageclass") {
			t.Errorf("touched more than app: %s", text)
		}
	}
	if len(runner.streams) != 3 {
		t.Errorf("got %d commands, want the namespace, the secret and the release", len(runner.streams))
	}
}

func TestPickingOnlyASkippedReleaseChangesNothing(t *testing.T) {
	shipped := release("traefik")
	shipped.Preinstalled = &catalog.ObjectRef{Kind: "Deployment", Namespace: "kube-system", Name: "traefik"}
	deployer, runner := newDeployer(t, shipped, release("other"))
	runner.answers["get Deployment traefik"] = "deployment.apps/traefik"
	plan, err := deployer.Plan(t.Context(), []string{"traefik"})
	if err != nil {
		t.Fatal(err)
	}
	if err := deployer.Apply(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	for _, command := range runner.streams {
		if strings.Contains(string(command.Stdin), "other") {
			t.Errorf("touched other: %s", command.Stdin)
		}
	}
}

func TestRunsWithDifferentValuesDoNotShareAFile(t *testing.T) {
	deployer, _ := newDeployer(t)
	first, second := release("app"), release("app")
	second.Values = map[string]any{"replicas": 2}
	var paths []string
	for _, r := range []cluster.Release{first, second, first} {
		path, err := deployer.cacheValues(r)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	if paths[0] == paths[1] || paths[0] != paths[2] {
		t.Fatalf("got %v", paths)
	}
}
