package cluster

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ahmz1833/k8s-essentials/internal/catalog"
	"github.com/ahmz1833/k8s-essentials/internal/schema"
)

type Cluster struct {
	Dir      string
	Settings Settings
	Releases []Release
}

type Settings struct {
	Description         string   `json:"description,omitempty"`
	Version             string   `json:"version,omitempty"`
	Context             string   `json:"context"`
	DefaultStorageClass string   `json:"defaultStorageClass,omitempty"`
	PodCIDRs            []string `json:"podCIDRs,omitempty"`
	APIServer           string   `json:"apiServer,omitempty"`
	Mirrors             []Mirror `json:"mirrors,omitempty"`
}

// Mirror replaces the start of image names, such as a registry or a folder in it.
type Mirror struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Release is a catalog operator or a chart of this repository, with this cluster's values.
type Release struct {
	catalog.Operator
	Enabled bool
	// External means it was installed by other means and is left alone.
	External bool
	// Status is Helm's status of the installed release, or empty.
	Status string
	// Tenant is the tenant this release belongs to, or empty.
	Tenant string
	// Access lists who may use the tenant. Only tenants have it.
	Access *Access
	// TenantNamespaces are created by the chart, but secrets may be needed in them first.
	TenantNamespaces []string
	// ChartPath is the chart on disk: part of the repository, or downloaded.
	ChartPath string
}

const (
	// AdminNamespace holds central services and the release records tenants must not read.
	AdminNamespace  = "k8s-essentials"
	PlatformRelease = "platform"
	longhornLocal   = "longhorn-local"
)

type choice struct {
	Enabled  bool           `json:"enabled"`
	External bool           `json:"external,omitempty"`
	Version  string         `json:"version,omitempty"`
	Values   map[string]any `json:"values,omitempty"`
}

// check covers what the schema can't express.
func (s Settings) check() error {
	if s.DefaultStorageClass == longhornLocal {
		return errors.New("longhorn-local can't be the default StorageClass: it keeps one copy, for databases that replicate themselves")
	}
	for _, cidr := range s.PodCIDRs {
		if _, err := netip.ParsePrefix(cidr); err != nil {
			return fmt.Errorf("podCIDRs: %w", err)
		}
	}
	return nil
}

// Load reads the cluster described in dir, using the charts and schemas in root.
func Load(root, dir string, operators []catalog.Operator) (*Cluster, error) {
	cluster := &Cluster{Dir: dir}
	if err := read(root, "cluster", filepath.Join(dir, "cluster.yaml"), &cluster.Settings); err != nil {
		return nil, err
	}

	if err := cluster.Settings.check(); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, "cluster.yaml"), err)
	}

	path := filepath.Join(dir, "operators.yaml")
	choices := map[string]choice{}
	if err := read(root, "operators", path, &choices); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, operator := range operators {
		picked := choices[operator.Name]
		delete(choices, operator.Name)
		if picked.Version != "" {
			operator.Chart.Version = picked.Version
		}
		operator.Values = Merge(operator.Values, picked.Values)
		if err := operator.Validate(); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", path, operator.Name, err)
		}
		// The platform creates this class after the operators, so the first install would wait for it forever.
		if picked.Enabled && mentions(operator.Values, longhornLocal) {
			return nil, fmt.Errorf("%s: %s can't use %s, which is only for databases that replicate themselves: choose another StorageClass", path, operator.Name, longhornLocal)
		}
		cluster.Releases = append(cluster.Releases, Release{Operator: operator, Enabled: picked.Enabled, External: picked.External})
	}
	if len(choices) > 0 {
		unknown := slices.Sorted(maps.Keys(choices))
		return nil, fmt.Errorf("%s: not in the catalog: %s", path, strings.Join(unknown, ", "))
	}

	platform, err := loadPlatform(root, dir)
	hasPlatform := !errors.Is(err, fs.ErrNotExist)
	if err != nil && hasPlatform {
		return nil, err
	}
	tenants, err := loadTenants(root, dir, cluster.Settings.PodCIDRs)
	if err != nil {
		return nil, err
	}
	if len(tenants) > 0 && !hasPlatform {
		return nil, fmt.Errorf("%s: tenants need a platform.yaml, because it defines their roles", dir)
	}
	if hasPlatform {
		cluster.Releases = append(cluster.Releases, platform)
	}
	if err := checkTenants(cluster.Releases, tenants); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, "tenants"), err)
	}
	cluster.Releases = append(cluster.Releases, tenants...)
	return cluster, cluster.resolveRequirements(root)
}

func mentions(value any, text string) bool {
	switch value := value.(type) {
	case map[string]any:
		return slices.ContainsFunc(slices.Collect(maps.Values(value)), func(inner any) bool { return mentions(inner, text) })
	case []any:
		return slices.ContainsFunc(value, func(inner any) bool { return mentions(inner, text) })
	}
	return value == text
}

func loadPlatform(root, dir string) (Release, error) {
	chart := filepath.Join(root, "charts", "platform")
	path := filepath.Join(dir, "platform.yaml")
	values, err := readValues(path)
	if err != nil {
		return Release{}, err
	}
	dashboards, rules, err := readExtras(dir)
	if err != nil {
		return Release{}, err
	}
	values = Merge(Merge(values, nested("grafana.dashboards", dashboards)), nested("alerting.rules", rules))
	if err := validateValues(chart, values); err != nil {
		return Release{}, fmt.Errorf("%s: %w", path, err)
	}
	return Release{
		Enabled:   true,
		ChartPath: chart,
		Operator: catalog.Operator{
			Name:      PlatformRelease,
			Namespace: AdminNamespace,
			// The log collector reads container logs from each node's disk.
			Privileged: true,
			Values:     values,
		},
	}, nil
}

func readValues(path string) (map[string]any, error) {
	values := map[string]any{}
	err := schema.Decode(path, &values)
	return values, err
}

// validateValues checks the values as Helm will see them, combined with the chart's defaults.
func validateValues(chart string, values map[string]any) error {
	defaults, err := readValues(filepath.Join(chart, "values.yaml"))
	if err != nil {
		return err
	}
	rules, err := schema.Load(filepath.Join(chart, "values.schema.json"))
	if err != nil {
		return err
	}
	return rules.Validate(withoutNulls(Merge(defaults, values)))
}

// withoutNulls follows Helm, where null removes a default.
func withoutNulls(values map[string]any) map[string]any {
	kept := map[string]any{}
	for key, value := range values {
		if nested, isMap := value.(map[string]any); isMap {
			kept[key] = withoutNulls(nested)
		} else if value != nil {
			kept[key] = value
		}
	}
	return kept
}

func (c *Cluster) SecretsPath() string {
	return filepath.Join(c.Dir, "secrets.sops.yaml")
}

func read(root, format, path string, into any) error {
	document, err := schema.ReadYAML(path)
	if err != nil {
		return err
	}
	if document == nil {
		document = map[string]any{}
	}
	rules, err := schema.Load(filepath.Join(root, "schemas", format+".schema.json"))
	if err != nil {
		return err
	}
	if err := rules.Validate(document); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return schema.Decode(path, into)
}

// Merge follows Helm: maps combine, and anything else is replaced.
func Merge(base, override map[string]any) map[string]any {
	merged := maps.Clone(base)
	if merged == nil {
		merged = map[string]any{}
	}
	for key, value := range override {
		below, isMap := merged[key].(map[string]any)
		above, wantsMap := value.(map[string]any)
		if isMap && wantsMap {
			merged[key] = Merge(below, above)
		} else {
			merged[key] = value
		}
	}
	return merged
}
