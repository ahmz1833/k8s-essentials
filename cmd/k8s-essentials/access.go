package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/ahmz1833/k8s-essentials/internal/access"
	"github.com/ahmz1833/k8s-essentials/internal/deploy"
)

func accessCommand(place *place) *cobra.Command {
	command := &cobra.Command{Use: "access", Short: "Give people and pipelines access to a tenant, or take it away"}
	command.AddCommand(listAccessCommand(place), addUserCommand(place), addPipelineCommand(place),
		rotateCommand(place), revokeCommand(place), kubeconfigCommand(place))
	return command
}

type accessOptions struct {
	out string
	yes bool
}

func (o *accessOptions) addYes(command *cobra.Command) {
	command.Flags().BoolVarP(&o.yes, "yes", "y", false, "apply without asking")
}

func (o *accessOptions) addOut(command *cobra.Command) {
	command.Flags().StringVarP(&o.out, "out", "o", "", "file to create (default <identity>.kubeconfig)")
}

func addUserCommand(place *place) *cobra.Command {
	var options accessOptions
	var role string
	command := &cobra.Command{
		Use:   "add-user <cluster> <tenant> <email>",
		Short: "Create a person's kubeconfig, valid for a year",
		Args:  cobra.ExactArgs(3),
		RunE: func(command *cobra.Command, args []string) error {
			return changeAccess(command, *place, args, options, access.AddPerson(args[2], role))
		},
	}
	command.Flags().StringVar(&role, "role", "editor", "editor or viewer")
	options.addOut(command)
	options.addYes(command)
	return command
}

func addPipelineCommand(place *place) *cobra.Command {
	var options accessOptions
	command := &cobra.Command{
		Use:   "add-pipeline <cluster> <tenant> <name>",
		Short: "Create a pipeline's kubeconfig, valid until revoked",
		Args:  cobra.ExactArgs(3),
		RunE: func(command *cobra.Command, args []string) error {
			return changeAccess(command, *place, args, options, access.AddPipeline(args[2]))
		},
	}
	options.addOut(command)
	options.addYes(command)
	return command
}

func rotateCommand(place *place) *cobra.Command {
	var options accessOptions
	var keepOld bool
	command := &cobra.Command{
		Use:   "rotate <cluster> <tenant> <identity>",
		Short: "Replace a person's or pipeline's kubeconfig with a new one",
		Args:  cobra.ExactArgs(3),
		RunE: func(command *cobra.Command, args []string) error {
			return changeAccess(command, *place, args, options, access.Rotate(args[2], keepOld))
		},
	}
	command.Flags().BoolVar(&keepOld, "keep-old", false, "keep the old one working until you revoke it")
	options.addOut(command)
	options.addYes(command)
	return command
}

func revokeCommand(place *place) *cobra.Command {
	var options accessOptions
	command := &cobra.Command{
		Use:   "revoke <cluster> <tenant> <identity>",
		Short: "Take away a person's or pipeline's access at once",
		Args:  cobra.ExactArgs(3),
		RunE: func(command *cobra.Command, args []string) error {
			return changeAccess(command, *place, args, options, access.Revoke(args[2]))
		},
	}
	options.addYes(command)
	return command
}

func kubeconfigCommand(place *place) *cobra.Command {
	var options accessOptions
	command := &cobra.Command{
		Use:   "kubeconfig <cluster> <tenant> <pipeline>",
		Short: "Create the kubeconfig of an existing pipeline again",
		Args:  cobra.ExactArgs(3),
		RunE: func(command *cobra.Command, args []string) error {
			deployer, err := newDeployer(command, *place, args[0])
			if err != nil {
				return err
			}
			content, warning, err := access.PipelineKubeconfig(command.Context(), deployer, args[1], args[2])
			if err != nil {
				return err
			}
			if warning != "" {
				fmt.Fprintln(command.ErrOrStderr(), "Warning:", warning)
			}
			if options.out == "-" {
				_, err := command.OutOrStdout().Write(content)
				return err
			}
			return writeKubeconfig(command, outPath(options.out, args[1]+"-"+args[2]), content)
		},
	}
	options.addOut(command)
	command.Flags().Lookup("out").Usage = "file to create, or - to print it (default <identity>.kubeconfig)"
	return command
}

func listAccessCommand(place *place) *cobra.Command {
	return &cobra.Command{
		Use:   "list <cluster>",
		Short: "Show who has access to each tenant",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			deployer, err := newDeployer(command, *place, args[0])
			if err != nil {
				return err
			}
			entries, err := access.List(command.Context(), deployer)
			if err != nil {
				return err
			}
			table := tabwriter.NewWriter(command.OutOrStdout(), 0, 0, 3, ' ', 0)
			fmt.Fprintln(table, "TENANT\tIDENTITY\tROLE\tVALIDITY")
			for _, entry := range entries {
				fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", entry.Tenant, entry.Identity, entry.Role, validity(entry, time.Now()))
			}
			return table.Flush()
		},
	}
}

func validity(entry access.Entry, now time.Time) string {
	if entry.Role == "pipeline" {
		if entry.Created == nil {
			return "not applied yet"
		}
		return fmt.Sprintf("no expiry, %d days old", int(now.Sub(*entry.Created).Hours()/24))
	}
	date, err := time.Parse(time.DateOnly, entry.Expires)
	if err != nil {
		return "expiry unknown"
	}
	if date.Before(now) {
		return "expired " + entry.Expires
	}
	return fmt.Sprintf("until %s, %d days left", entry.Expires, int(date.Sub(now).Hours()/24))
}

func changeAccess(command *cobra.Command, place place, args []string, options accessOptions, edit access.Edit) error {
	var kubeContext string
	return access.Change{
		Load: func() (deploy.Deployer, error) {
			deployer, err := newDeployer(command, place, args[0])
			if err == nil {
				kubeContext = deployer.Cluster.Settings.Context
			}
			return deployer, err
		},
		Tenant:  args[1],
		Edit:    edit,
		Confirm: func(*deploy.Plan) bool { return options.yes || confirm(command, kubeContext) },
		Ready:   func(identity string) error { return checkOut(outPath(options.out, identity)) },
		Deliver: func(identity string, content []byte) error {
			return writeKubeconfig(command, outPath(options.out, identity), content)
		},
		Out: command.OutOrStdout(),
	}.Run(command.Context())
}

func writeKubeconfig(command *cobra.Command, path string, content []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(content)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	_, err = fmt.Fprintf(command.OutOrStdout(), "Created %s. Send it over a private channel, then delete it.\n", path)
	return err
}

func outPath(out, identity string) string {
	if out != "" {
		return out
	}
	return strings.ReplaceAll(identity, "/", "_") + ".kubeconfig"
}

func checkOut(path string) error {
	if path == "-" {
		return errors.New("printing would mix with the changes shown; for a pipeline, use access kubeconfig --out - afterwards")
	}
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	}
	if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
		return fmt.Errorf("the folder of %s does not exist", path)
	}
	return nil
}
