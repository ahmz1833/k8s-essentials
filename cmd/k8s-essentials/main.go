package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/ahmz1833/k8s-essentials/internal/catalog"
	"github.com/ahmz1833/k8s-essentials/internal/cluster"
	"github.com/ahmz1833/k8s-essentials/internal/deploy"
	"github.com/ahmz1833/k8s-essentials/internal/run"
	"github.com/ahmz1833/k8s-essentials/internal/schema"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := newCommand().ExecuteContext(ctx); err != nil {
		stop()
		os.Exit(1) //nolint:gocritic // stop has already run.
	}
}

func newCommand() *cobra.Command {
	var root string
	command := &cobra.Command{
		Use:          "k8s-essentials",
		Short:        "Bootstrap Kubernetes clusters and share them between tenants",
		SilenceUsage: true,
	}
	command.PersistentFlags().StringVar(&root, "root", ".", "path to the k8s-essentials repository")
	command.AddCommand(validateCommand(&root), diffCommand(&root), applyCommand(&root), exportCommand(&root), accessCommand(&root))
	return command
}

func validateCommand(root *string) *cobra.Command {
	return &cobra.Command{
		Use:   "validate [cluster...]",
		Short: "Check the catalog, the schemas and any clusters given",
		RunE: func(command *cobra.Command, clusters []string) error {
			operators, err := catalog.Load(*root)
			if err != nil {
				return err
			}
			for _, format := range []string{"cluster", "operators"} {
				if _, err := schema.Load(filepath.Join(*root, "schemas", format+".schema.json")); err != nil {
					return err
				}
			}
			for _, name := range clusters {
				if _, err := cluster.Load(*root, name, operators); err != nil {
					return err
				}
			}
			_, err = fmt.Fprintf(command.OutOrStdout(), "Valid: %d operators, %d clusters\n", len(operators), len(clusters))
			return err
		},
	}
}

func diffCommand(root *string) *cobra.Command {
	var only []string
	command := &cobra.Command{
		Use:   "diff <cluster>",
		Short: "Show what apply would change",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			if err := checkOnlyFlag(command, only); err != nil {
				return err
			}
			_, _, err := preview(command, *root, args[0], only)
			return err
		},
	}
	addOnlyFlag(command, &only)
	return command
}

func applyCommand(root *string) *cobra.Command {
	var only []string
	var yes bool
	command := &cobra.Command{
		Use:   "apply <cluster>",
		Short: "Show the changes, then install them after you confirm",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			if err := checkOnlyFlag(command, only); err != nil {
				return err
			}
			deployer, plan, err := preview(command, *root, args[0], only)
			if err != nil {
				return err
			}
			if !yes && !confirm(command, deployer.Cluster.Settings.Context) {
				_, err := fmt.Fprintln(command.OutOrStdout(), "Nothing was changed.")
				return err
			}
			return deployer.Apply(command.Context(), plan)
		},
	}
	addOnlyFlag(command, &only)
	command.Flags().BoolVarP(&yes, "yes", "y", false, "apply without asking")
	return command
}

func addOnlyFlag(command *cobra.Command, only *[]string) {
	command.Flags().StringSliceVar(only, "only", nil, "limit to these releases, such as traefik or platform")
}

// checkOnlyFlag stops an empty variable in a script from selecting everything.
func checkOnlyFlag(command *cobra.Command, only []string) error {
	if command.Flags().Changed("only") && (len(only) == 0 || slices.Contains(only, "")) {
		return errors.New("--only names no release")
	}
	return nil
}

func exportCommand(root *string) *cobra.Command {
	return &cobra.Command{
		Use:   "export <cluster> <folder>",
		Short: "Write charts, values and a script to install them without this tool",
		Args:  cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, args []string) error {
			deployer, err := newDeployer(command, *root, args[0])
			if err != nil {
				return err
			}
			if err := deployer.Export(command.Context(), args[1]); err != nil {
				return err
			}
			_, err = fmt.Fprintf(command.OutOrStdout(), "Run %s to install.\n", filepath.Join(args[1], "install.sh"))
			return err
		},
	}
}

func newDeployer(command *cobra.Command, root, name string) (deploy.Deployer, error) {
	operators, err := catalog.Load(root)
	if err != nil {
		return deploy.Deployer{}, err
	}
	target, err := cluster.Load(root, name, operators)
	if err != nil {
		return deploy.Deployer{}, err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return deploy.Deployer{}, err
	}
	out := command.OutOrStdout()
	return deploy.Deployer{
		Cluster:    target,
		Runner:     run.Shell{Out: out},
		Out:        out,
		Color:      isTerminal(os.Stdout),
		CacheDir:   filepath.Join(cache, "k8s-essentials"),
		RetryDelay: 2 * time.Second,
	}, nil
}

func preview(command *cobra.Command, root, name string, only []string) (deploy.Deployer, *deploy.Plan, error) {
	deployer, err := newDeployer(command, root, name)
	if err != nil {
		return deployer, nil, err
	}
	plan, err := deployer.Plan(command.Context(), only)
	if err != nil {
		return deployer, nil, err
	}
	changed, err := deployer.Diff(command.Context(), plan)
	if err == nil && len(changed.Releases) == 0 {
		_, err = fmt.Fprintln(command.OutOrStdout(), "No release changes.")
	}
	return deployer, changed, err
}

func confirm(command *cobra.Command, kubeContext string) bool {
	fmt.Fprintf(command.OutOrStdout(), "Apply to %s? [y/N] ", kubeContext)
	answers := make(chan string, 1)
	go func() {
		answer, _ := bufio.NewReader(command.InOrStdin()).ReadString('\n')
		answers <- answer
	}()
	select {
	case answer := <-answers:
		return strings.EqualFold(strings.TrimSpace(answer), "y")
	case <-command.Context().Done():
		return false
	}
}

func isTerminal(file *os.File) bool {
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
