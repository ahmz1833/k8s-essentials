package cluster

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ahmz1833/k8s-essentials/internal/catalog"
)

const root = "../.."

func TestValuesOverrideCatalogDefaults(t *testing.T) {
	cluster, err := load(t, "context: test", `
traefik:
  enabled: true
  version: 99.0.0
  values: {deployment: {kind: DaemonSet}}
`)
	if err != nil {
		t.Fatal(err)
	}
	for _, release := range cluster.Releases {
		if release.Name != "traefik" {
			if release.Enabled {
				t.Errorf("%s is enabled without being asked for", release.Name)
			}
			continue
		}
		want := map[string]any{"replicas": float64(2), "kind": "DaemonSet"}
		if !release.Enabled || release.Chart.Version != "99.0.0" || !reflect.DeepEqual(release.Values["deployment"], want) {
			t.Errorf("got %+v", release)
		}
	}
}

func TestInvalidConfigIsRejected(t *testing.T) {
	tests := map[string]struct{ settings, operators, want string }{
		"no context":        {"description: x", "", "context"},
		"unknown setting":   {"{context: a, color: red}", "", "color"},
		"unknown operator":  {"context: a", "ghost: {enabled: true}", "not in the catalog: ghost"},
		"two documents":     {"context: a\n---\ncontext: b", "", "one YAML document"},
		"impossible range":  {"{context: a, podCIDRs: [10.0.0.0/44]}", "", "podCIDRs"},
		"unsafe class name": {"{context: a, defaultStorageClass: 'a b'}", "", "defaultStorageClass"},
		"one-copy default":  {"{context: a, defaultStorageClass: longhorn-local}", "", "longhorn-local"},
		"unsafe version":    {"context: a", "logging-operator: {enabled: true, version: 6.5.0}", "oldest safe"},
		"class made later":  {"context: a", "victoria-logs: {enabled: true, values: {server: {persistentVolume: {storageClassName: longhorn-local}}}}", "victoria-logs can't use longhorn-local"},
		"value not allowed": {"context: a", "traefik: {enabled: true, values: {deployment: {replicas: 0}}}", "traefik"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := load(t, test.settings, test.operators)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got error %v, want one containing %q", err, test.want)
			}
		})
	}
}

func load(t *testing.T, settings, operators string) (*Cluster, error) {
	t.Helper()
	return loadFiles(t, map[string]string{"cluster.yaml": settings, "operators.yaml": operators})
}

func loadFiles(t *testing.T, files map[string]string) (*Cluster, error) {
	t.Helper()
	catalog, err := catalog.Load(root, "")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return Load(root, dir, catalog)
}

func TestPlatformIsInstalledLastWhenConfigured(t *testing.T) {
	cluster, err := loadFiles(t, map[string]string{"cluster.yaml": "context: a", "platform.yaml": "{metrics: {enabled: false}, logging: {enabled: false}}"})
	if err != nil {
		t.Fatal(err)
	}
	last := cluster.Releases[len(cluster.Releases)-1]
	if last.Name != "platform" || !last.Enabled || last.Namespace != AdminNamespace {
		t.Fatalf("got %+v", last)
	}
	if len(last.Values) != 2 {
		t.Fatalf("got values %v, want only the ones set by the cluster", last.Values)
	}
}

func TestInvalidPlatformValuesAreRejected(t *testing.T) {
	_, err := loadFiles(t, map[string]string{"cluster.yaml": "context: a", "platform.yaml": "certificates: {email: nobody}"})
	if err == nil || !strings.Contains(err.Error(), "/certificates/email") {
		t.Fatalf("got error %v", err)
	}
}
