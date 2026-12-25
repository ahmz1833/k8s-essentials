package deploy

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ahmz1833/k8s-essentials/internal/cluster"
	"github.com/ahmz1833/k8s-essentials/internal/run"
)

// Export writes the charts, values and a script that installs them with only helm and kubectl.
func (d Deployer) Export(ctx context.Context, dir string) error {
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s is not empty", dir)
	}
	var releases []cluster.Release
	for _, release := range d.Cluster.Releases {
		if release.Enabled {
			releases = append(releases, release)
		}
	}
	if err := d.fetchCharts(ctx, releases); err != nil {
		return err
	}
	charts := filepath.Join(dir, "charts")
	if err := os.MkdirAll(charts, 0o750); err != nil {
		return err
	}
	namespaces, err := d.namespaces()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "namespaces.json"), namespaces, 0o600); err != nil {
		return err
	}

	script := &strings.Builder{}
	fmt.Fprintln(script, "#!/bin/sh")
	fmt.Fprintln(script, "# Installs or upgrades everything in this folder. Set CONTEXT to use another cluster.")
	fmt.Fprintln(script, "set -eu")
	fmt.Fprintln(script, `cd "$(dirname "$0")"`)
	fmt.Fprintf(script, "CONTEXT=${CONTEXT:-%s}\n\n", run.Quote(d.Cluster.Settings.Context))
	fmt.Fprintln(script, apply("namespaces.json"))
	if err := d.exportSecrets(dir, script); err != nil {
		return err
	}
	storage, others := splitStorage(releases)
	if err := d.exportReleases(ctx, dir, storage, script); err != nil {
		return err
	}
	if class := d.Cluster.Settings.DefaultStorageClass; class != "" {
		fmt.Fprintln(script, "\n# Default StorageClass")
		fmt.Fprintf(script, "kubectl --context \"$CONTEXT\" wait --for=create storageclass/%s --timeout=60s\n", class)
		fmt.Fprintf(script, "kubectl --context \"$CONTEXT\" annotate --overwrite storageclass --all %s=false\n", defaultClassAnnotation)
		fmt.Fprintf(script, "kubectl --context \"$CONTEXT\" annotate --overwrite storageclass %s %s=true\n", class, defaultClassAnnotation)
	}
	if err := d.exportReleases(ctx, dir, others, script); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "install.sh"), []byte(script.String()), 0o700) //nolint:gosec // The script must be executable.
}

// exportSecrets copies the file still encrypted.
func (d Deployer) exportSecrets(dir string, script *strings.Builder) error {
	data, err := os.ReadFile(d.Cluster.SecretsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(script, "sops decrypt secrets.sops.yaml | "+apply("-"))
	return os.WriteFile(filepath.Join(dir, "secrets.sops.yaml"), data, 0o600)
}

func (d Deployer) exportReleases(ctx context.Context, dir string, releases []cluster.Release, script *strings.Builder) error {
	for _, release := range releases {
		chart, err := d.exportChart(filepath.Join(dir, "charts"), release)
		if err != nil {
			return err
		}
		if _, err := d.writeValues(filepath.Join(dir, "values"), release); err != nil {
			return err
		}
		crds, err := d.Runner.Read(ctx, run.Command{Name: "helm", Args: []string{"show", "crds", release.ChartPath}})
		if err != nil {
			return err
		}
		fmt.Fprintf(script, "\n# %s\n", release.Name)
		if len(strings.TrimSpace(string(crds))) > 0 {
			fmt.Fprintf(script, "helm show crds charts/%s | %s\n", chart, apply("-"))
		}
		fmt.Fprintf(script, "helm upgrade --install --skip-crds --reset-values --wait --timeout 10m %s charts/%s \\\n  --namespace %s --kube-context \"$CONTEXT\" --values values/%s.yaml\n",
			release.Name, chart, release.Namespace, release.Name)
	}
	return nil
}

func (d Deployer) exportChart(charts string, release cluster.Release) (string, error) {
	info, err := os.Stat(release.ChartPath)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		name := filepath.Base(release.ChartPath)
		// All tenants share one chart.
		if _, err := os.Stat(filepath.Join(charts, name)); err == nil {
			return name, nil
		}
		return name, os.CopyFS(filepath.Join(charts, name), os.DirFS(release.ChartPath))
	}
	data, err := os.ReadFile(release.ChartPath)
	if err != nil {
		return "", err
	}
	name := filepath.Base(release.ChartPath)
	return name, os.WriteFile(filepath.Join(charts, name), data, 0o600)
}

func apply(file string) string {
	return `kubectl --context "$CONTEXT" apply --server-side --force-conflicts --field-manager k8s-essentials -f ` + file
}
