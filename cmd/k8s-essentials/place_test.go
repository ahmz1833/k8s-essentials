package main

import "testing"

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
