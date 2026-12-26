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

func TestAMissingContextSaysWhichKubeconfigIsUsed(t *testing.T) {
	t.Setenv("KUBECONFIG", "/my/config")
	_, err := Shell{}.Read(t.Context(), Command{Name: "sh", Args: []string{"-c", `echo 'error: context "a" does not exist' >&2; exit 1`}})
	if err == nil || !strings.Contains(err.Error(), "in use is /my/config") {
		t.Fatalf("got error %v", err)
	}
}
