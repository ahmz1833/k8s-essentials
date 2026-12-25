package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/ahmz1833/k8s-essentials/internal/catalog"
	"github.com/ahmz1833/k8s-essentials/internal/schema"
)

func main() {
	if err := newCommand().Execute(); err != nil {
		os.Exit(1)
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
	command.AddCommand(&cobra.Command{
		Use:   "validate",
		Short: "Check the operator catalog and schemas",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			operators, err := catalog.Load(root)
			if err != nil {
				return err
			}
			if _, err := schema.Load(filepath.Join(root, "schemas", "cluster.schema.json")); err != nil {
				return err
			}
			_, err = fmt.Fprintf(command.OutOrStdout(), "Catalog and schemas are valid (operators: %d)\n", len(operators))
			return err
		},
	})
	return command
}
