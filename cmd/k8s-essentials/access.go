package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/ahmz1833/k8s-essentials/internal/access"
	"github.com/ahmz1833/k8s-essentials/internal/cluster"
	"github.com/ahmz1833/k8s-essentials/internal/deploy"
)

const dateFormat = "2006-01-02"

func accessCommand(root *string) *cobra.Command {
	command := &cobra.Command{Use: "access", Short: "Give people and pipelines access to a tenant, or take it away"}
	command.AddCommand(listAccessCommand(root), addUserCommand(root), addPipelineCommand(root),
		rotateCommand(root), revokeCommand(root), kubeconfigCommand(root))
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

func addUserCommand(root *string) *cobra.Command {
	var options accessOptions
	var role string
	command := &cobra.Command{
		Use:   "add-user <cluster> <tenant> <email>",
		Short: "Create a person's kubeconfig, valid for a year",
		Args:  cobra.ExactArgs(3),
		RunE: func(command *cobra.Command, args []string) error {
			return changeAccess(command, *root, args[0], args[1], options, func(file *access.TenantFile, _ *cluster.Access) (*grant, error) {
				return addPerson(file, args[2], role)
			})
		},
	}
	command.Flags().StringVar(&role, "role", "editor", "editor or viewer")
	options.addOut(command)
	options.addYes(command)
	return command
}

func addPipelineCommand(root *string) *cobra.Command {
	var options accessOptions
	command := &cobra.Command{
		Use:   "add-pipeline <cluster> <tenant> <name>",
		Short: "Create a pipeline's kubeconfig, valid until revoked",
		Args:  cobra.ExactArgs(3),
		RunE: func(command *cobra.Command, args []string) error {
			return changeAccess(command, *root, args[0], args[1], options, func(file *access.TenantFile, _ *cluster.Access) (*grant, error) {
				return addPipeline(file, args[2])
			})
		},
	}
	options.addOut(command)
	options.addYes(command)
	return command
}

func rotateCommand(root *string) *cobra.Command {
	var options accessOptions
	var keepOld bool
	command := &cobra.Command{
		Use:   "rotate <cluster> <tenant> <identity>",
		Short: "Replace a person's or pipeline's kubeconfig with a new one",
		Args:  cobra.ExactArgs(3),
		RunE: func(command *cobra.Command, args []string) error {
			return changeAccess(command, *root, args[0], args[1], options, func(file *access.TenantFile, current *cluster.Access) (*grant, error) {
				old := args[2]
				if !keepOld && !file.Remove(old) {
					return nil, unknownIdentity(old, args[1])
				}
				for _, user := range current.Users {
					if user.Identity == old {
						return addPerson(file, access.BaseName(old), user.Role)
					}
				}
				if !slices.Contains(current.Pipelines, old) {
					return nil, unknownIdentity(old, args[1])
				}
				return addPipeline(file, access.BaseName(old))
			})
		},
	}
	command.Flags().BoolVar(&keepOld, "keep-old", false, "keep the old one working until you revoke it")
	options.addOut(command)
	options.addYes(command)
	return command
}

func revokeCommand(root *string) *cobra.Command {
	var options accessOptions
	command := &cobra.Command{
		Use:   "revoke <cluster> <tenant> <identity>",
		Short: "Take away a person's or pipeline's access at once",
		Args:  cobra.ExactArgs(3),
		RunE: func(command *cobra.Command, args []string) error {
			return changeAccess(command, *root, args[0], args[1], options, func(file *access.TenantFile, _ *cluster.Access) (*grant, error) {
				if !file.Remove(args[2]) {
					return nil, unknownIdentity(args[2], args[1])
				}
				return nil, nil
			})
		},
	}
	options.addYes(command)
	return command
}

func kubeconfigCommand(root *string) *cobra.Command {
	var options accessOptions
	command := &cobra.Command{
		Use:   "kubeconfig <cluster> <tenant> <pipeline>",
		Short: "Create the kubeconfig of an existing pipeline again",
		Args:  cobra.ExactArgs(3),
		RunE: func(command *cobra.Command, args []string) error {
			deployer, tenant, err := loadTenant(command, *root, args[0], args[1])
			if err != nil {
				return err
			}
			if !slices.Contains(tenant.Access.Pipelines, args[2]) {
				return fmt.Errorf("%s has no pipeline %s; a person's key is never stored, so use rotate for people", args[1], args[2])
			}
			credential, err := issuerFor(deployer).Token(command.Context(), tenant.Tenant, args[2])
			if err != nil {
				return err
			}
			return writeKubeconfig(command, deployer, tenant, credential, options.out)
		},
	}
	options.addOut(command)
	command.Flags().Lookup("out").Usage = "file to create, or - to print it (default <identity>.kubeconfig)"
	return command
}

func listAccessCommand(root *string) *cobra.Command {
	return &cobra.Command{
		Use:   "list <cluster>",
		Short: "Show who has access to each tenant",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			deployer, err := newDeployer(command, *root, args[0])
			if err != nil {
				return err
			}
			created, err := issuerFor(deployer).PipelinesCreated(command.Context())
			if err != nil {
				return err
			}
			table := tabwriter.NewWriter(command.OutOrStdout(), 0, 0, 3, ' ', 0)
			fmt.Fprintln(table, "TENANT\tIDENTITY\tROLE\tVALIDITY")
			for _, release := range deployer.Cluster.Releases {
				if release.Access == nil {
					continue
				}
				for _, user := range release.Access.Users {
					fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", release.Tenant, user.Identity, user.Role, validity(user.Expires, time.Now()))
				}
				for _, pipeline := range release.Access.Pipelines {
					age := "not applied yet"
					if since, installed := created[release.Tenant+"-"+pipeline]; installed {
						age = fmt.Sprintf("no expiry, %d days old", int(time.Since(since).Hours()/24))
					}
					fmt.Fprintf(table, "%s\t%s\tpipeline\t%s\n", release.Tenant, pipeline, age)
				}
			}
			return table.Flush()
		},
	}
}

func validity(expires string, now time.Time) string {
	date, err := time.Parse(dateFormat, expires)
	if err != nil {
		return "expiry unknown"
	}
	days := int(date.Sub(now).Hours() / 24)
	if date.Before(now) {
		return "expired " + expires
	}
	return fmt.Sprintf("until %s, %d days left", expires, days)
}

// grant is the new access a change gives. Revoking gives none.
type grant struct {
	person   string
	pipeline string
}

func addPerson(file *access.TenantFile, email, role string) (*grant, error) {
	identity, err := access.NewIdentity(email)
	if err != nil {
		return nil, err
	}
	expires := time.Now().Add(access.CertificateLifetime).UTC().Format(dateFormat)
	return &grant{person: identity}, file.AddPerson(access.Person{Identity: identity, Role: role, Expires: expires})
}

func addPipeline(file *access.TenantFile, name string) (*grant, error) {
	identity, err := access.NewIdentity(name)
	if err != nil {
		return nil, err
	}
	return &grant{pipeline: identity}, file.AddPipeline(identity)
}

// changeAccess edits the tenant file, shows the effect, and applies it. The file is restored unless the change goes ahead.
func changeAccess(command *cobra.Command, root, clusterName, tenantName string, options accessOptions,
	edit func(*access.TenantFile, *cluster.Access) (*grant, error),
) (err error) {
	before, tenant, err := loadTenant(command, root, clusterName, tenantName)
	if err != nil {
		return err
	}
	file, err := access.OpenTenant(before.Cluster.Dir, tenantName)
	if err != nil {
		return err
	}
	granted, err := edit(file, tenant.Access)
	if err != nil {
		return err
	}
	if granted != nil {
		if err := checkOut(outPath(options.out, granted.person+granted.pipeline)); err != nil {
			return err
		}
	}
	if err := file.Save(); err != nil {
		return err
	}
	goingAhead := false
	defer func() {
		if !goingAhead {
			err = errors.Join(err, file.Restore())
		}
	}()

	deployer, plan, err := preview(command, root, clusterName, []string{tenant.Name})
	if err != nil {
		return err
	}
	if !options.yes && !confirm(command, deployer.Cluster.Settings.Context) {
		_, err := fmt.Fprintln(command.OutOrStdout(), "Nothing was changed.")
		return err
	}
	issuer := issuerFor(deployer)
	if granted != nil && granted.person != "" {
		credential, err := issuer.Certificate(command.Context(), granted.person)
		if err != nil {
			return err
		}
		file.SetExpiry(granted.person, credential.Expires.UTC().Format(dateFormat))
		if err := errors.Join(file.Save(), writeKubeconfig(command, deployer, tenant, credential, options.out)); err != nil {
			return err
		}
	}
	goingAhead = true
	if err := deployer.Apply(command.Context(), plan); err != nil {
		return fmt.Errorf("%w\nThe tenant file is updated; run apply again to finish", err)
	}
	if granted != nil && granted.pipeline != "" {
		credential, err := issuer.Token(command.Context(), tenantName, granted.pipeline)
		if err != nil {
			return err
		}
		return writeKubeconfig(command, deployer, tenant, credential, options.out)
	}
	return nil
}

func loadTenant(command *cobra.Command, root, clusterName, tenantName string) (deploy.Deployer, cluster.Release, error) {
	deployer, err := newDeployer(command, root, clusterName)
	if err != nil {
		return deployer, cluster.Release{}, err
	}
	for _, release := range deployer.Cluster.Releases {
		if release.Access != nil && release.Tenant == tenantName {
			return deployer, release, nil
		}
	}
	return deployer, cluster.Release{}, fmt.Errorf("%s has no tenant %s", clusterName, tenantName)
}

func issuerFor(deployer deploy.Deployer) access.Issuer {
	settings := deployer.Cluster.Settings
	return access.Issuer{Runner: deployer.Runner, Context: settings.Context, Server: settings.APIServer}
}

func writeKubeconfig(command *cobra.Command, deployer deploy.Deployer, tenant cluster.Release, credential access.Credential, out string) error {
	endpoint, err := issuerFor(deployer).Endpoint(command.Context())
	if err != nil {
		return err
	}
	if access.OnlyLocal(endpoint) {
		fmt.Fprintf(command.ErrOrStderr(), "Warning: %s only works on this computer. Set apiServer in cluster.yaml to the address others use.\n", endpoint["server"])
	}
	name := filepath.Base(deployer.Cluster.Dir)
	content, err := access.Kubeconfig(name, tenant.TenantNamespaces[0], endpoint, credential)
	if err != nil {
		return err
	}
	path := outPath(out, credential.Name)
	if path == "-" {
		_, err := command.OutOrStdout().Write(content)
		return err
	}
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

// checkOut fails before anything is issued, because a key that can't be saved is lost.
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

func unknownIdentity(identity, tenant string) error {
	return fmt.Errorf("%s has no access to %s; see access list", identity, tenant)
}
