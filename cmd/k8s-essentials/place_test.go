package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOnlyThePinnedVersionMayChangeACluster(t *testing.T) {
	tests := []struct {
		pinned, running string
		allowed         bool
	}{
		{"", "v0.2.0", true},
		{"0.2.0", "v0.2.0", true},
		{"0.1.0", "v0.2.0", false},
		{"0.1.0", "dev", true},
	}
	for _, test := range tests {
		if err := checkPin(test.pinned, test.running); (err == nil) != test.allowed {
			t.Errorf("pinned %q, running %q: got %v", test.pinned, test.running, err)
		}
	}
}

func TestAWrongClusterNameSaysWhatExists(t *testing.T) {
	parent := t.TempDir()
	if err := os.MkdirAll(filepath.Join(parent, "production"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "production", "cluster.yaml"), []byte("context: a"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := map[string]struct{ clusters, want string }{
		"other name":        {parent, "has: production"},
		"empty folder":      {t.TempDir(), "set --clusters"},
		"cluster as folder": {filepath.Join(parent, "production"), "--clusters " + parent + ", and production as"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			place := place{clusters: test.clusters}
			_, err := place.load("my-cluster")
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got error %v, want one containing %q", err, test.want)
			}
		})
	}
}
