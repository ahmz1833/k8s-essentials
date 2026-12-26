package run

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

type Command struct {
	Name  string
	Args  []string
	Stdin []byte
}

func (c Command) String() string {
	words := []string{c.Name}
	for _, arg := range c.Args {
		words = append(words, Quote(arg))
	}
	return strings.Join(words, " ")
}

// Quote makes text safe to use as one shell word.
func Quote(text string) string {
	if text != "" && !strings.ContainsAny(text, " \t\n\"'`$&|;<>(){}[]*?#~\\!") {
		return text
	}
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

type Runner interface {
	// Read runs a command quietly and returns its output.
	Read(ctx context.Context, command Command) ([]byte, error)
	// Stream shows the command and its output as it runs.
	Stream(ctx context.Context, command Command) error
}

type Shell struct {
	Out io.Writer
}

func (s Shell) Read(ctx context.Context, command Command) ([]byte, error) {
	var out, problems bytes.Buffer
	process := prepare(ctx, command)
	process.Stdout, process.Stderr = &out, &problems
	if err := process.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w: %s%s", command, err, strings.TrimSpace(problems.String()), hint(problems.String()))
	}
	return out.Bytes(), nil
}

func hint(problems string) string {
	if !strings.Contains(problems, `context "`) || !strings.Contains(problems, "does not exist") {
		return ""
	}
	used := os.Getenv("KUBECONFIG")
	if used == "" {
		used = "~/.kube/config"
	}
	return fmt.Sprintf("\nThe kubeconfig in use is %s. If the context is in another file, set KUBECONFIG to it and start again.", used)
}

func (s Shell) Stream(ctx context.Context, command Command) error {
	if _, err := fmt.Fprintf(s.Out, "$ %s\n", command); err != nil {
		return err
	}
	process := prepare(ctx, command)
	process.Stdout, process.Stderr = s.Out, s.Out
	if err := process.Run(); err != nil {
		return fmt.Errorf("%s: %w", command.Name, err)
	}
	return nil
}

func prepare(ctx context.Context, command Command) *exec.Cmd {
	process := exec.CommandContext(ctx, command.Name, command.Args...) //nolint:gosec // Arguments never pass through a shell.
	process.Stdin = bytes.NewReader(command.Stdin)
	// Killing Helm would leave the release locked; an interrupt lets it record the failure.
	process.Cancel = func() error { return process.Process.Signal(os.Interrupt) }
	process.WaitDelay = 30 * time.Second
	return process
}
