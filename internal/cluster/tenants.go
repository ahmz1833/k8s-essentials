package cluster

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/ahmz1833/k8s-essentials/internal/catalog"
)

type tenantValues struct {
	Name       string `json:"name"`
	Namespaces []struct {
		Name string `json:"name"`
	} `json:"namespaces"`
	Domains    []string `json:"domains"`
	Monitoring struct {
		Dedicated bool `json:"dedicated"`
	} `json:"monitoring"`
	Access
}

type Access struct {
	Users []struct {
		Identity string `json:"identity"`
		Role     string `json:"role"`
		Expires  string `json:"expires"`
	} `json:"users"`
	Pipelines []string `json:"pipelines"`
}

func loadTenants(root, dir string, podCIDRs []string) ([]Release, error) {
	shared, err := readValues(filepath.Join(dir, "tenant-defaults.yaml"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(dir, "tenants", "*.yaml"))
	if err != nil {
		return nil, err
	}
	for _, key := range []string{"users", "pipelines"} {
		if shared[key] != nil {
			return nil, fmt.Errorf("tenant-defaults.yaml can't hold %s, because a tenant's own list would replace them", key)
		}
	}
	var tenants []Release
	for _, file := range files {
		tenant, err := loadTenant(root, file, shared, podCIDRs)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		tenants = append(tenants, tenant)
	}
	return tenants, nil
}

func loadTenant(root, file string, shared map[string]any, podCIDRs []string) (Release, error) {
	own, err := readValues(file)
	if err != nil {
		return Release{}, err
	}
	name := strings.TrimSuffix(filepath.Base(file), ".yaml")
	if own["name"] == nil {
		own["name"] = name
	}
	if own["name"] != name {
		return Release{}, fmt.Errorf("the tenant is named %v, but the file %s", own["name"], name)
	}
	combined := Merge(shared, own)
	if lookup(combined, "network.podCIDRs") != nil {
		return Release{}, errors.New("set podCIDRs in cluster.yaml: they are the same for every tenant")
	}
	if len(podCIDRs) > 0 {
		combined = Merge(combined, map[string]any{"network": map[string]any{"podCIDRs": podCIDRs}})
	}
	dashboards, rules, err := readExtras(strings.TrimSuffix(file, ".yaml"))
	if err != nil {
		return Release{}, err
	}
	if len(dashboards)+len(rules) > 0 && lookup(combined, "monitoring.dedicated") != true {
		return Release{}, errors.New("own dashboards and rules need monitoring.dedicated: true")
	}
	combined = Merge(Merge(combined, nested("monitoring.grafana.dashboards", dashboards)), nested("monitoring.rules", rules))
	values, err := plain(combined)
	if err != nil {
		return Release{}, err
	}
	chart := filepath.Join(root, "charts", "tenant")
	if err := validateValues(chart, values); err != nil {
		return Release{}, err
	}
	settings, err := tenantSettings(values)
	if err != nil {
		return Release{}, err
	}
	release := Release{
		Enabled:   true,
		Tenant:    name,
		Access:    &settings.Access,
		ChartPath: chart,
		Operator:  catalog.Operator{Name: "tenant-" + name, Namespace: AdminNamespace, Values: values},
	}
	for _, namespace := range settings.Namespaces {
		release.TenantNamespaces = append(release.TenantNamespaces, namespace.Name)
	}
	if settings.Monitoring.Dedicated {
		release.TenantNamespaces = append(release.TenantNamespaces, name+"-ops")
	}
	return release, nil
}

// checkTenants finds what one tenant file can't show: two owners of the same namespace or domain.
func checkTenants(others, tenants []Release) error {
	namespaces := map[string]string{}
	for _, release := range others {
		namespaces[release.Namespace] = release.Name
	}
	domains := map[string]string{}
	for _, tenant := range tenants {
		for _, namespace := range tenant.TenantNamespaces {
			if owner := namespaces[namespace]; owner != "" {
				return fmt.Errorf("%s and %s both use the namespace %s", owner, tenant.Name, namespace)
			}
			namespaces[namespace] = tenant.Name
		}
		settings, err := tenantSettings(tenant.Values)
		if err != nil {
			return err
		}
		for _, domain := range settings.Domains {
			for taken, owner := range domains {
				if owner != tenant.Name && overlap(domain, taken) {
					return fmt.Errorf("%s has the domain %s, which overlaps with %s of %s", tenant.Name, domain, taken, owner)
				}
			}
			domains[domain] = tenant.Name
		}
	}
	return nil
}

func overlap(a, b string) bool {
	return a == b || strings.HasSuffix(a, "."+b) || strings.HasSuffix(b, "."+a)
}

func tenantSettings(values map[string]any) (tenantValues, error) {
	var settings tenantValues
	data, err := json.Marshal(values)
	if err != nil {
		return settings, err
	}
	return settings, json.Unmarshal(data, &settings)
}

// plain turns Go types into the generic ones that schema validation understands.
func plain(values map[string]any) (map[string]any, error) {
	data, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	result := map[string]any{}
	return result, json.Unmarshal(data, &result)
}
