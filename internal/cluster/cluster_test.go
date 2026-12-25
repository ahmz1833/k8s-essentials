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
		want := map[string]any{"deployment": map[string]any{"replicas": float64(2), "kind": "DaemonSet"}}
		if !release.Enabled || release.Chart.Version != "99.0.0" || !reflect.DeepEqual(release.Values, want) {
			t.Errorf("got %+v", release)
		}
	}
}

func TestInvalidConfigIsRejected(t *testing.T) {
	tests := map[string]struct{ settings, operators, want string }{
		"no context":        {"description: x", "", "context"},
		"unknown setting":   {"{context: a, color: red}", "", "color"},
		"unknown operator":  {"context: a", "ghost: {enabled: true}", "not in the catalog: ghost"},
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
	catalog, err := catalog.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, content := range map[string]string{"cluster.yaml": settings, "operators.yaml": operators} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return Load(root, dir, catalog)
}
