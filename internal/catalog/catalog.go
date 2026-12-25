package catalog

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/ahmz1833/k8s-essentials/internal/schema"
)

type Operator struct {
	Name          string         `json:"name"`
	Title         string         `json:"title"`
	Description   string         `json:"description"`
	Category      string         `json:"category"`
	Homepage      string         `json:"homepage"`
	MinKubernetes string         `json:"minKubernetes,omitempty"`
	Requirements  []string       `json:"requirements,omitempty"`
	Chart         Chart          `json:"chart"`
	Namespace     string         `json:"namespace"`
	Privileged    bool           `json:"privileged,omitempty"`
	Requires      []string       `json:"requires,omitempty"`
	Preinstalled  *ObjectRef     `json:"preinstalled,omitempty"`
	Values        map[string]any `json:"values,omitempty"`
	Schema        map[string]any `json:"schema"`
}

type Chart struct {
	Repository string `json:"repository"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	// MinVersion keeps a cluster from choosing a version with a known security hole.
	MinVersion string `json:"minVersion,omitempty"`
}

type ObjectRef struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
}

// Load returns the operators in install order: the built-in ones in root, and your own in extra, which win over those of the same name.
func Load(root, extra string) ([]Operator, error) {
	format, err := schema.Load(filepath.Join(root, "schemas", "operator.schema.json"))
	if err != nil {
		return nil, err
	}
	paths, err := filepath.Glob(filepath.Join(root, "catalog", "operators", "*.yaml"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no operators found in %s", filepath.Join(root, "catalog", "operators"))
	}
	own, err := filepath.Glob(filepath.Join(extra, "*.yaml"))
	if err != nil {
		return nil, err
	}
	paths = slices.DeleteFunc(paths, func(path string) bool {
		return slices.ContainsFunc(own, func(replacement string) bool { return filepath.Base(replacement) == filepath.Base(path) })
	})
	paths = append(paths, own...)

	var operators []Operator
	var problems []error
	for _, path := range paths {
		operator, err := loadOperator(path, format)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", path, err))
			continue
		}
		operators = append(operators, operator)
	}
	if len(problems) > 0 {
		return nil, errors.Join(problems...)
	}
	return installOrder(operators)
}

func loadOperator(path string, format *schema.Schema) (Operator, error) {
	var operator Operator
	document, err := schema.ReadYAML(path)
	if err != nil {
		return operator, err
	}
	if err := format.Validate(document); err != nil {
		return operator, err
	}
	if err := schema.Decode(path, &operator); err != nil {
		return operator, err
	}
	if want := strings.TrimSuffix(filepath.Base(path), ".yaml"); operator.Name != want {
		return operator, fmt.Errorf("name is %q but the file name says %q", operator.Name, want)
	}

	if err := operator.Validate(); err != nil {
		return operator, fmt.Errorf("default values: %w", err)
	}
	return operator, nil
}

// Validate checks the operator's version, and its values against its own schema.
func (o Operator) Validate() error {
	if o.Chart.MinVersion != "" && semver.Compare(canonical(o.Chart.Version), canonical(o.Chart.MinVersion)) < 0 {
		return fmt.Errorf("chart version %s is older than %s, the oldest safe one", o.Chart.Version, o.Chart.MinVersion)
	}
	settings, err := schema.Compile(o.Name, o.Schema)
	if err != nil {
		return err
	}
	if o.Values == nil {
		return settings.Validate(map[string]any{})
	}
	return settings.Validate(o.Values)
}

func canonical(version string) string {
	return "v" + strings.TrimPrefix(version, "v")
}

func installOrder(operators []Operator) ([]Operator, error) {
	known := map[string]bool{}
	storage := map[string]bool{}
	for _, operator := range operators {
		known[operator.Name] = true
		storage[operator.Name] = operator.Category == "storage"
	}
	for _, operator := range operators {
		for _, name := range operator.Requires {
			if !known[name] {
				return nil, fmt.Errorf("%s requires the unknown operator %q", operator.Name, name)
			}
			if storage[operator.Name] && !storage[name] {
				return nil, fmt.Errorf("%s can't require %s, because storage is installed first", operator.Name, name)
			}
		}
	}

	placed := map[string]bool{}
	ordered := make([]Operator, 0, len(operators))
	for len(ordered) < len(operators) {
		before := len(ordered)
		for _, operator := range operators {
			if !placed[operator.Name] && allPlaced(operator.Requires, placed) {
				placed[operator.Name] = true
				ordered = append(ordered, operator)
			}
		}
		if len(ordered) == before {
			return nil, errors.New("operators require each other in a circle")
		}
	}
	return ordered, nil
}

func allPlaced(names []string, placed map[string]bool) bool {
	for _, name := range names {
		if !placed[name] {
			return false
		}
	}
	return true
}
