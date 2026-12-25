package run

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func TestQuoteKeepsTextAsOneShellWord(t *testing.T) {
	for text, want := range map[string]string{
		"plain":   "plain",
		"":        "''",
		"a b":     "'a b'",
		"it's $x": `'it'\''s $x'`,
	} {
		if got := Quote(text); got != want {
			t.Errorf("Quote(%q) = %s, want %s", text, got, want)
		}
	}
}

func TestCancelLetsTheCommandCleanUp(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	out := &bytes.Buffer{}
	time.AfterFunc(300*time.Millisecond, cancel)
	script := `trap 'echo cleaned; exit 1' INT; while :; do sleep 0.05; done`
	if err := (Shell{Out: out}).Stream(ctx, Command{Name: "sh", Args: []string{"-c", script}}); err == nil {
		t.Fatal("got no error")
	}
	if !strings.HasSuffix(out.String(), "\ncleaned\n") {
		t.Fatalf("got %q", out)
	}
}
