package run

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

type Command struct {
	Name  string
	Args  []string
	Stdin []byte
}

func (c Command) String() string {
	words := []string{c.Name}
	for _, arg := range c.Args {
		if arg == "" || strings.ContainsAny(arg, " \t\n\"'`$&|;<>(){}[]*?#~\\") {
			arg = "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
		}
		words = append(words, arg)
	}
	return strings.Join(words, " ")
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
		return nil, fmt.Errorf("%s: %w: %s", command, err, strings.TrimSpace(problems.String()))
	}
	return out.Bytes(), nil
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
	return process
}
