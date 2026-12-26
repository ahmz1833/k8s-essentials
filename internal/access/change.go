package access

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ahmz1833/k8s-essentials/internal/cluster"
	"github.com/ahmz1833/k8s-essentials/internal/deploy"
)

const dateFormat = "2006-01-02"

// Grant is the new access a change gives. Revoking gives none.
type Grant struct {
	Identity string
	pipeline bool
}

// Edit changes who a tenant file lists, and returns the new access, if any.
type Edit func(*TenantFile, *cluster.Access) (*Grant, error)

func AddPerson(email, role string) Edit {
	return func(file *TenantFile, _ *cluster.Access) (*Grant, error) {
		return addPerson(file, email, role)
	}
}

func AddPipeline(name string) Edit {
	return func(file *TenantFile, _ *cluster.Access) (*Grant, error) {
		return addPipeline(file, name)
	}
}

func Rotate(old string, keepOld bool) Edit {
	return func(file *TenantFile, current *cluster.Access) (*Grant, error) {
		if !keepOld && !file.Remove(old) {
			return nil, unknownIdentity(old)
		}
		for _, user := range current.Users {
			if user.Identity == old {
				return addPerson(file, BaseName(old), user.Role)
			}
		}
		if !slices.Contains(current.Pipelines, old) {
			return nil, unknownIdentity(old)
		}
		return addPipeline(file, BaseName(old))
	}
}

func Revoke(identity string) Edit {
	return func(file *TenantFile, _ *cluster.Access) (*Grant, error) {
		if !file.Remove(identity) {
			return nil, unknownIdentity(identity)
		}
		return nil, nil
	}
}

func addPerson(file *TenantFile, email, role string) (*Grant, error) {
	identity, err := NewIdentity(email)
	if err != nil {
		return nil, err
	}
	expires := time.Now().Add(CertificateLifetime).UTC().Format(dateFormat)
	return &Grant{Identity: identity}, file.AddPerson(Person{Identity: identity, Role: role, Expires: expires})
}

func addPipeline(file *TenantFile, name string) (*Grant, error) {
	identity, err := NewIdentity(name)
	if err != nil {
		return nil, err
	}
	return &Grant{Identity: identity, pipeline: true}, file.AddPipeline(identity)
}

func unknownIdentity(identity string) error {
	return fmt.Errorf("the tenant has nobody called %s", identity)
}

// Change edits who may use a tenant, shows the effect, and applies it once confirmed.
type Change struct {
	Load    func() (deploy.Deployer, error)
	Tenant  string
	Edit    Edit
	Confirm func(*deploy.Plan) bool
	// Ready fails before anything is issued if the kubeconfig could not be delivered, because its key would be lost.
	Ready   func(identity string) error
	Deliver func(identity string, kubeconfig []byte) error
	Out     io.Writer
}

// Run restores the tenant file unless the change goes ahead.
func (c Change) Run(ctx context.Context) (err error) {
	before, err := c.Load()
	if err != nil {
		return err
	}
	tenant, err := FindTenant(before.Cluster, c.Tenant)
	if err != nil {
		return err
	}
	file, err := OpenTenant(before.Cluster.Dir, c.Tenant)
	if err != nil {
		return err
	}
	grant, err := c.Edit(file, tenant.Access)
	if err != nil {
		return err
	}
	if grant != nil {
		name := grant.Identity
		if grant.pipeline {
			name = accountName(c.Tenant, name)
		}
		if err := c.Ready(name); err != nil {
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

	// The edited file is read back, so that what is previewed is what the file says.
	deployer, err := c.Load()
	if err != nil {
		return err
	}
	plan, err := deployer.Preview(ctx, []string{tenant.Name})
	if err != nil {
		return err
	}
	if !c.Confirm(plan) {
		_, err := fmt.Fprintln(c.Out, "Nothing was changed.")
		return err
	}
	issuer := IssuerFor(deployer)
	if grant != nil && !grant.pipeline {
		credential, err := issuer.Certificate(ctx, grant.Identity)
		if err != nil {
			return err
		}
		file.SetExpiry(grant.Identity, credential.Expires.UTC().Format(dateFormat))
		if err := errors.Join(file.Save(), c.deliver(ctx, deployer, tenant, credential)); err != nil {
			return err
		}
	}
	goingAhead = true
	if err := deployer.Apply(ctx, plan); err != nil {
		return fmt.Errorf("%w\nThe tenant file is updated; run apply again to finish", err)
	}
	if grant != nil && grant.pipeline {
		credential, err := issuer.Token(ctx, c.Tenant, grant.Identity)
		if err != nil {
			return err
		}
		return c.deliver(ctx, deployer, tenant, credential)
	}
	return nil
}

func (c Change) deliver(ctx context.Context, deployer deploy.Deployer, tenant cluster.Release, credential Credential) error {
	content, warning, err := BuildKubeconfig(ctx, deployer, tenant, credential)
	if err != nil {
		return err
	}
	if warning != "" {
		fmt.Fprintln(c.Out, "Warning:", warning)
	}
	return c.Deliver(credential.Name, content)
}

// PipelineKubeconfig creates the kubeconfig of an existing pipeline again.
func PipelineKubeconfig(ctx context.Context, deployer deploy.Deployer, tenantName, pipeline string) (content []byte, warning string, err error) {
	tenant, err := FindTenant(deployer.Cluster, tenantName)
	if err != nil {
		return nil, "", err
	}
	if !slices.Contains(tenant.Access.Pipelines, pipeline) {
		return nil, "", fmt.Errorf("%s has no pipeline %s; a person's key is never stored, so rotate it instead", tenantName, pipeline)
	}
	credential, err := IssuerFor(deployer).Token(ctx, tenantName, pipeline)
	if err != nil {
		return nil, "", err
	}
	return BuildKubeconfig(ctx, deployer, tenant, credential)
}

func BuildKubeconfig(ctx context.Context, deployer deploy.Deployer, tenant cluster.Release, credential Credential) (content []byte, warning string, err error) {
	endpoint, err := IssuerFor(deployer).Endpoint(ctx)
	if err != nil {
		return nil, "", err
	}
	if OnlyLocal(endpoint) {
		warning = fmt.Sprintf("%s only works on this computer. Set apiServer in cluster.yaml to the address others use.", endpoint["server"])
	}
	content, err = Kubeconfig(filepath.Base(deployer.Cluster.Dir), tenant.TenantNamespaces[0], endpoint, credential)
	return content, warning, err
}

func FindTenant(target *cluster.Cluster, name string) (cluster.Release, error) {
	var tenants []string
	for _, release := range target.Releases {
		if release.Access == nil {
			continue
		}
		if release.Tenant == name {
			return release, nil
		}
		tenants = append(tenants, release.Tenant)
	}
	if len(tenants) == 0 {
		return cluster.Release{}, fmt.Errorf("the cluster has no tenant %s: create tenants/%s.yaml first", name, name)
	}
	return cluster.Release{}, fmt.Errorf("the cluster has no tenant %s, only %s", name, strings.Join(tenants, ", "))
}

func IssuerFor(deployer deploy.Deployer) Issuer {
	settings := deployer.Cluster.Settings
	return Issuer{Runner: deployer.Runner, Context: settings.Context, Server: settings.APIServer}
}

// Entry is one person or pipeline with access.
type Entry struct {
	Tenant   string `json:"tenant"`
	Identity string `json:"identity"`
	// Role is editor or viewer for people, and pipeline for pipelines.
	Role    string `json:"role"`
	Expires string `json:"expires,omitempty"`
	// Created is when a pipeline got its token, or nil if the tenant isn't applied yet.
	Created *time.Time `json:"created,omitempty"`
}

func List(ctx context.Context, deployer deploy.Deployer) ([]Entry, error) {
	created, err := IssuerFor(deployer).PipelinesCreated(ctx)
	if err != nil {
		return nil, err
	}
	entries := []Entry{}
	for _, release := range deployer.Cluster.Releases {
		if release.Access == nil {
			continue
		}
		for _, user := range release.Access.Users {
			entries = append(entries, Entry{Tenant: release.Tenant, Identity: user.Identity, Role: user.Role, Expires: user.Expires})
		}
		for _, pipeline := range release.Access.Pipelines {
			entry := Entry{Tenant: release.Tenant, Identity: pipeline, Role: "pipeline"}
			if since, installed := created[accountName(release.Tenant, pipeline)]; installed {
				entry.Created = &since
			}
			entries = append(entries, entry)
		}
	}
	return entries, nil
}
