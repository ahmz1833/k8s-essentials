package bundle

import (
	"bytes"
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

func TestDamagedFilesAreReplaced(t *testing.T) {
	dir := t.TempDir()
	target, err := Extract(dir)
	if err != nil {
		t.Fatal(err)
	}
	chart := filepath.Join(target, "charts/platform/Chart.yaml")
	want, err := os.ReadFile(chart)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(chart); err != nil {
		t.Fatal(err)
	}
	if _, err := Extract(dir); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(chart); !bytes.Equal(got, want) {
		t.Error("the damaged file is still used")
	}
}
