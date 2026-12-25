package cluster

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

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
	Context             string   `json:"context"`
	DefaultStorageClass string   `json:"defaultStorageClass,omitempty"`
	PodCIDRs            []string `json:"podCIDRs,omitempty"`
}

// Release is a catalog operator or a chart of this repository, with this cluster's values.
type Release struct {
	catalog.Operator
	Enabled bool
	// Status is Helm's status of the installed release, or empty.
	Status string
	// ChartPath is the chart on disk: part of the repository, or downloaded.
	ChartPath string
}

const (
	// AdminNamespace holds central services and the release records tenants must not read.
	AdminNamespace  = "k8s-essentials"
	platformRelease = "platform"
)

type choice struct {
	Enabled bool           `json:"enabled"`
	Version string         `json:"version,omitempty"`
	Values  map[string]any `json:"values,omitempty"`
}

// Load reads a cluster by its name in clusters/, or by a path such as examples/org-centralized.
func Load(root, name string, operators []catalog.Operator) (*Cluster, error) {
	dir := name
	if !strings.ContainsRune(name, filepath.Separator) {
		dir = filepath.Join(root, "clusters", name)
	}
	cluster := &Cluster{Dir: dir}
	if err := read(root, "cluster", filepath.Join(dir, "cluster.yaml"), &cluster.Settings); err != nil {
		return nil, err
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
		operator.Values = merge(operator.Values, picked.Values)
		if err := operator.Validate(); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", path, operator.Name, err)
		}
		cluster.Releases = append(cluster.Releases, Release{Operator: operator, Enabled: picked.Enabled})
	}
	if len(choices) > 0 {
		unknown := slices.Sorted(maps.Keys(choices))
		return nil, fmt.Errorf("%s: not in the catalog: %s", path, strings.Join(unknown, ", "))
	}

	platform, err := loadPlatform(root, filepath.Join(dir, "platform.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return cluster, nil
	}
	if err != nil {
		return nil, err
	}
	cluster.Releases = append(cluster.Releases, platform)
	return cluster, nil
}

func loadPlatform(root, path string) (Release, error) {
	chart := filepath.Join(root, "charts", "platform")
	values, err := loadValues(chart, path)
	return Release{
		Enabled:   true,
		ChartPath: chart,
		Operator: catalog.Operator{
			Name:      platformRelease,
			Namespace: AdminNamespace,
			// The log collector reads container logs from each node's disk.
			Privileged: true,
			Values:     values,
		},
	}, err
}

// loadValues returns the file's values after checking them, combined with the chart's defaults, against its schema.
func loadValues(chart, path string) (map[string]any, error) {
	var values, defaults map[string]any
	for file, into := range map[string]*map[string]any{path: &values, filepath.Join(chart, "values.yaml"): &defaults} {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		if err := yaml.UnmarshalStrict(data, into); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
	}
	rules, err := schema.Load(filepath.Join(chart, "values.schema.json"))
	if err != nil {
		return nil, err
	}
	if err := rules.Validate(merge(defaults, values)); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if values == nil {
		values = map[string]any{}
	}
	return values, nil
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
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return yaml.UnmarshalStrict(data, into)
}

// merge follows Helm: maps combine, and anything else is replaced.
func merge(base, override map[string]any) map[string]any {
	merged := maps.Clone(base)
	if merged == nil {
		merged = map[string]any{}
	}
	for key, value := range override {
		below, isMap := merged[key].(map[string]any)
		above, wantsMap := value.(map[string]any)
		if isMap && wantsMap {
			merged[key] = merge(below, above)
		} else {
			merged[key] = value
		}
	}
	return merged
}
