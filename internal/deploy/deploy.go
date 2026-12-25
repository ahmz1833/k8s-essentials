package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"

	"golang.org/x/sync/errgroup"
	"sigs.k8s.io/yaml"

	"github.com/ahmz1833/k8s-essentials/internal/cluster"
	"github.com/ahmz1833/k8s-essentials/internal/run"
)

const defaultClassAnnotation = "storageclass.kubernetes.io/is-default-class"

const parallelDiffs = 6

type Deployer struct {
	Cluster *cluster.Cluster
	Runner  run.Runner
	Out     io.Writer
	Color   bool
	// CacheDir keeps downloaded charts and the values passed to Helm, so printed commands can be run by hand.
	CacheDir   string
	RetryDelay time.Duration
}

type Plan struct {
	KubernetesVersion string
	Releases          []cluster.Release
}

// Plan checks the cluster and picks the releases to install, before anything is changed.
func (d Deployer) Plan(ctx context.Context, only []string) (*Plan, error) {
	version, err := d.kubernetesVersion(ctx)
	if err != nil {
		return nil, err
	}
	minor := minorOf(version)
	plan := &Plan{KubernetesVersion: version}
	plugins, err := d.Runner.Read(ctx, run.Command{Name: "helm", Args: []string{"plugin", "list"}})
	if err != nil {
		return nil, err
	}
	if !regexp.MustCompile(`(?m)^diff\s`).Match(plugins) {
		return nil, errors.New("the helm-diff plugin is missing; see https://github.com/databus23/helm-diff#install")
	}
	installed, err := d.installed(ctx)
	if err != nil {
		return nil, err
	}

	for _, name := range only {
		if !slices.ContainsFunc(d.Cluster.Releases, func(r cluster.Release) bool { return r.Name == name && r.Enabled }) {
			return nil, fmt.Errorf("%s is not enabled in this cluster", name)
		}
	}
	var problems []error
	for _, release := range d.Cluster.Releases {
		if len(only) > 0 && !slices.Contains(only, release.Name) {
			continue
		}
		release.Status = installed[release.Namespace+"/"+release.Name]
		if !release.Enabled {
			if release.Status != "" && !release.External {
				d.note("%s is disabled but still installed. To remove it: helm uninstall %s -n %s --kube-context %s",
					release.Name, release.Name, release.Namespace, d.Cluster.Settings.Context)
			}
			continue
		}
		if needed := minorOf(release.MinKubernetes); needed > minor {
			problems = append(problems, fmt.Errorf("%s needs Kubernetes %s, but this cluster runs 1.%d", release.Name, release.MinKubernetes, minor))
			continue
		}
		shipped, err := d.preinstalled(ctx, release)
		if err != nil {
			return nil, err
		}
		if shipped && release.Status == "" {
			d.note("%s is skipped: the cluster already has one in %s", release.Name, release.Preinstalled.Namespace)
			continue
		}
		plan.Releases = append(plan.Releases, release)
	}
	if len(only) > 0 {
		missing, err := d.missingRequirements(ctx, plan.Releases, only, installed)
		if err != nil {
			return nil, err
		}
		problems = append(problems, missing...)
	}
	if err := errors.Join(problems...); err != nil {
		return nil, err
	}
	return plan, d.fetchCharts(ctx, plan.Releases)
}

// missingRequirements finds what a partial install would need but neither installs nor finds in the cluster.
func (d Deployer) missingRequirements(ctx context.Context, picked []cluster.Release, only []string, installed map[string]string) ([]error, error) {
	var problems []error
	for _, needed := range d.Cluster.Releases {
		if needed.External || slices.Contains(only, needed.Name) || installed[needed.Namespace+"/"+needed.Name] == "deployed" {
			continue
		}
		user := slices.IndexFunc(picked, func(r cluster.Release) bool { return slices.Contains(r.Requires, needed.Name) })
		if user < 0 {
			continue
		}
		shipped, err := d.preinstalled(ctx, needed)
		if err != nil {
			return nil, err
		}
		if !shipped {
			problems = append(problems, fmt.Errorf("%s needs %s, which is not installed: add --only %s", picked[user].Name, needed.Name, needed.Name))
		}
	}
	return problems, nil
}

// Diff shows what would change and returns a plan of only the releases that need it.
func (d Deployer) Diff(ctx context.Context, plan *Plan) (*Plan, error) {
	commands := make([]run.Command, len(plan.Releases))
	diffs := make([][]byte, len(plan.Releases))
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(parallelDiffs)
	for i, release := range plan.Releases {
		verb := []string{"diff", "upgrade", "--install", "--context", "3", "--normalize-manifests"}
		if release.Status != "" {
			// Charts read back the certificates they generated, or every diff would show new ones.
			verb = append(verb, "--dry-run=server")
		} else {
			// The CRDs a chart uses may not exist yet, so the server can't check it.
			verb = append(verb, "--disable-validation", "--kube-version", plan.KubernetesVersion)
		}
		if d.Color {
			verb = append(verb, "--color=always")
		}
		command, err := d.helm(release, verb...)
		if err != nil {
			return nil, err
		}
		commands[i] = command
		group.Go(func() error {
			diffs[i], err = d.Runner.Read(ctx, command)
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}

	changed := &Plan{KubernetesVersion: plan.KubernetesVersion}
	for i, diff := range diffs {
		release := plan.Releases[i]
		if len(bytes.TrimSpace(diff)) == 0 {
			// A failed release can match its manifest and still need another attempt.
			if release.Status != "deployed" {
				d.note("%s will be retried: its last status is %q", release.Name, release.Status)
				changed.Releases = append(changed.Releases, release)
			}
			continue
		}
		changed.Releases = append(changed.Releases, release)
		if _, err := fmt.Fprintf(d.Out, "$ %s\n%s\n", commands[i], diff); err != nil {
			return nil, err
		}
	}
	return changed, nil
}

func (d Deployer) Apply(ctx context.Context, plan *Plan) error {
	if err := d.applyNamespaces(ctx); err != nil {
		return err
	}
	if err := d.applySecrets(ctx); err != nil {
		return err
	}
	storage, others := splitStorage(plan.Releases)
	if err := d.applyReleases(ctx, storage); err != nil {
		return err
	}
	if err := d.applyDefaultStorageClass(ctx); err != nil {
		return err
	}
	return d.applyReleases(ctx, others)
}

// splitStorage separates what must go first, because other operators may wait for a volume from the default StorageClass.
func splitStorage(releases []cluster.Release) (storage, others []cluster.Release) {
	for _, release := range releases {
		if release.Category == "storage" {
			storage = append(storage, release)
		} else {
			others = append(others, release)
		}
	}
	return storage, others
}

func (d Deployer) applyReleases(ctx context.Context, releases []cluster.Release) error {
	for _, release := range releases {
		if err := d.applyRelease(ctx, release); err != nil {
			return fmt.Errorf("apply %s: %w", release.Name, err)
		}
	}
	return nil
}

// applyNamespaces covers every enabled release, because the secrets file is always applied as a whole.
func (d Deployer) applyNamespaces(ctx context.Context) error {
	manifest, err := d.namespaces()
	if err != nil {
		return err
	}
	return d.Runner.Stream(ctx, d.kubectlApply(manifest))
}

func (d Deployer) namespaces() ([]byte, error) {
	namespaces := []map[string]any{}
	// Releases can share a namespace, and one of them may need it privileged.
	labels := map[string]map[string]string{}
	for _, release := range d.Cluster.Releases {
		if !release.Enabled {
			continue
		}
		if labels[release.Namespace] == nil {
			labels[release.Namespace] = map[string]string{}
			namespaces = append(namespaces, map[string]any{
				"apiVersion": "v1",
				"kind":       "Namespace",
				"metadata":   map[string]any{"name": release.Namespace, "labels": labels[release.Namespace]},
			})
		}
		if release.Privileged {
			labels[release.Namespace]["pod-security.kubernetes.io/enforce"] = "privileged"
		}
		for _, name := range release.TenantNamespaces {
			namespaces = append(namespaces, tenantNamespace(name, release))
		}
	}
	return json.Marshal(map[string]any{"apiVersion": "v1", "kind": "List", "items": namespaces})
}

// tenantNamespace marks the namespace as Helm's, or the tenant chart would refuse to manage it.
func tenantNamespace(name string, release cluster.Release) map[string]any {
	return map[string]any{
		"apiVersion": "v1",
		"kind":       "Namespace",
		"metadata": map[string]any{
			"name": name,
			"labels": map[string]string{
				"app.kubernetes.io/managed-by": "Helm",
				"k8s-essentials.io/tenant":     release.Tenant,
			},
			"annotations": map[string]string{
				"meta.helm.sh/release-name":      release.Name,
				"meta.helm.sh/release-namespace": release.Namespace,
			},
		},
	}
}

func (d Deployer) applySecrets(ctx context.Context) error {
	path := d.Cluster.SecretsPath()
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	secrets, err := d.Runner.Read(ctx, run.Command{Name: "sops", Args: []string{"decrypt", path}})
	if err != nil {
		return err
	}
	return d.Runner.Stream(ctx, d.kubectlApply(secrets))
}

func (d Deployer) applyRelease(ctx context.Context, release cluster.Release) error {
	// Helm installs a chart's crds/ directory once and never upgrades it.
	crds, err := d.Runner.Read(ctx, run.Command{Name: "helm", Args: []string{"show", "crds", release.ChartPath}})
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(crds)) > 0 {
		if err := d.Runner.Stream(ctx, d.kubectlApply(crds)); err != nil {
			return err
		}
	}
	command, err := d.helm(release, "upgrade", "--install", "--skip-crds", "--wait", "--timeout", "10m")
	if err != nil {
		return err
	}
	return d.Runner.Stream(ctx, command)
}

func (d Deployer) applyDefaultStorageClass(ctx context.Context) error {
	want := d.Cluster.Settings.DefaultStorageClass
	if want == "" {
		return nil
	}
	// Longhorn creates its class shortly after its release is ready.
	if _, err := d.Runner.Read(ctx, d.kubectl("wait", "--for=create", "storageclass/"+want, "--timeout=60s")); err != nil {
		return fmt.Errorf("default StorageClass: %w", err)
	}
	output, err := d.Runner.Read(ctx, d.kubectl("get", "storageclass", "-o", "json"))
	if err != nil {
		return err
	}
	var classes struct {
		Items []struct {
			Metadata struct {
				Name        string            `json:"name"`
				Annotations map[string]string `json:"annotations"`
			} `json:"metadata"`
		} `json:"items"`
	}
	if err := json.Unmarshal(output, &classes); err != nil {
		return err
	}
	for _, class := range classes.Items {
		isDefault := class.Metadata.Annotations[defaultClassAnnotation] == "true"
		shouldBe := class.Metadata.Name == want
		if isDefault == shouldBe {
			continue
		}
		annotation := fmt.Sprintf("%s=%t", defaultClassAnnotation, shouldBe)
		if err := d.Runner.Stream(ctx, d.kubectl("annotate", "--overwrite", "storageclass", class.Metadata.Name, annotation)); err != nil {
			return err
		}
	}
	return nil
}

func (d Deployer) kubernetesVersion(ctx context.Context) (string, error) {
	output, err := d.Runner.Read(ctx, d.kubectl("version", "-o", "json"))
	if err != nil {
		return "", err
	}
	var version struct {
		ServerVersion struct {
			GitVersion string `json:"gitVersion"`
		} `json:"serverVersion"`
	}
	if err := json.Unmarshal(output, &version); err != nil {
		return "", err
	}
	if minorOf(version.ServerVersion.GitVersion) == 0 {
		return "", fmt.Errorf("cannot read the Kubernetes version %q", version.ServerVersion.GitVersion)
	}
	return version.ServerVersion.GitVersion, nil
}

func (d Deployer) installed(ctx context.Context) (map[string]string, error) {
	output, err := d.Runner.Read(ctx, run.Command{Name: "helm", Args: []string{
		"list", "--all-namespaces", "--output", "json", "--max", "0", "--kube-context", d.Cluster.Settings.Context,
	}})
	if err != nil {
		return nil, err
	}
	var releases []struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
		Status    string `json:"status"`
	}
	if err := json.Unmarshal(output, &releases); err != nil {
		return nil, err
	}
	statuses := map[string]string{}
	for _, release := range releases {
		if release.Status != "uninstalled" {
			statuses[release.Namespace+"/"+release.Name] = release.Status
		}
	}
	return statuses, nil
}

func (d Deployer) preinstalled(ctx context.Context, release cluster.Release) (bool, error) {
	object := release.Preinstalled
	if object == nil {
		return false, nil
	}
	output, err := d.Runner.Read(ctx, d.kubectl("get", object.Kind, object.Name, "-n", object.Namespace, "--ignore-not-found", "-o", "name"))
	return len(output) > 0, err
}

func (d Deployer) helm(release cluster.Release, verb ...string) (run.Command, error) {
	values, err := d.writeValues(filepath.Join(d.CacheDir, "values", d.Cluster.Settings.Context), release)
	if err != nil {
		return run.Command{}, err
	}
	// Without values of its own, a release would silently keep the ones from its last install.
	args := append(verb, "--reset-values", release.Name, release.ChartPath, "--namespace", release.Namespace, "--kube-context", d.Cluster.Settings.Context, "--values", values)
	return run.Command{Name: "helm", Args: args}, nil
}

func (d Deployer) writeValues(dir string, release cluster.Release) (string, error) {
	values, err := yaml.Marshal(release.Values)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, release.Name+".yaml")
	return path, os.WriteFile(path, values, 0o600)
}

func (d Deployer) kubectl(args ...string) run.Command {
	return run.Command{Name: "kubectl", Args: append([]string{"--context", d.Cluster.Settings.Context}, args...)}
}

func (d Deployer) kubectlApply(manifest []byte) run.Command {
	command := d.kubectl("apply", "--server-side", "--force-conflicts", "--field-manager", "k8s-essentials", "-f", "-")
	command.Stdin = manifest
	return command
}

func (d Deployer) note(format string, args ...any) {
	fmt.Fprintf(d.Out, "Note: "+format+"\n", args...)
}

func minorOf(version string) int {
	match := regexp.MustCompile(`^v?1\.(\d+)`).FindStringSubmatch(version)
	if match == nil {
		return 0
	}
	minor, _ := strconv.Atoi(match[1])
	return minor
}
