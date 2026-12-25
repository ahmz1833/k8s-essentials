package bundle

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtractIsCompleteAndReused(t *testing.T) {
	dir := t.TempDir()
	first, err := Extract(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"catalog/operators/traefik.yaml", "charts/platform/Chart.yaml", "charts/tenant/files/rules.yaml", "schemas/cluster.schema.json"} {
		if _, err := os.Stat(filepath.Join(first, path)); err != nil {
			t.Error(err)
		}
	}
	second, err := Extract(dir)
	if err != nil || second != first {
		t.Errorf("got %s, %v; want %s again", second, err, first)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("left %d entries behind, want 1", len(entries))
	}
}
