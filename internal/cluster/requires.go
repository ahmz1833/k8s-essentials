package cluster

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
)

type requirement struct {
	Operator string         `json:"operator"`
	Platform string         `json:"platform"`
	When     map[string]any `json:"when"`
}

// resolveRequirements completes each release's Requires from its chart, and reports everything that is missing at once.
func (c *Cluster) resolveRequirements(root string) error {
	var platform map[string]any
	var problems []error
	for i := range c.Releases {
		release := &c.Releases[i]
		if !release.Enabled {
			continue
		}
		if release.ChartPath != "" {
			values, err := chartValues(release)
			if err != nil {
				return err
			}
			if release.Name == PlatformRelease {
				platform = values
			}
			missing, err := release.readRequirements(root, values, platform)
			if err != nil {
				return err
			}
			problems = append(problems, missing...)
		}
		for _, name := range release.Requires {
			if !slices.ContainsFunc(c.Releases, func(r Release) bool { return r.Name == name && (r.Enabled || r.External) }) {
				problems = append(problems, fmt.Errorf("%s needs %s: enable it in operators.yaml, or set external: true if the cluster already has it", release.Name, name))
			}
		}
	}
	return errors.Join(problems...)
}

func (r *Release) readRequirements(root string, values, platform map[string]any) ([]error, error) {
	var requirements []requirement
	if err := read(root, "requires", filepath.Join(r.ChartPath, "requires.yaml"), &requirements); err != nil {
		return nil, err
	}
	if r.Name != PlatformRelease {
		r.Requires = append(r.Requires, PlatformRelease)
	}
	var problems []error
	for _, needed := range requirements {
		if !matches(values, needed.When) {
			continue
		}
		if needed.Operator != "" && !slices.Contains(r.Requires, needed.Operator) {
			r.Requires = append(r.Requires, needed.Operator)
		}
		if needed.Platform != "" && lookup(platform, needed.Platform) != true {
			problems = append(problems, fmt.Errorf("%s needs %s: true in platform.yaml", r.Name, needed.Platform))
		}
	}
	return problems, nil
}

func chartValues(release *Release) (map[string]any, error) {
	defaults, err := readValues(filepath.Join(release.ChartPath, "values.yaml"))
	if err != nil {
		return nil, err
	}
	return Merge(defaults, release.Values), nil
}

func matches(values, when map[string]any) bool {
	for path, want := range when {
		if !reflect.DeepEqual(lookup(values, path), want) {
			return false
		}
	}
	return true
}

func lookup(values map[string]any, path string) any {
	var found any = values
	for _, key := range strings.Split(path, ".") {
		inner, isMap := found.(map[string]any)
		if !isMap {
			return nil
		}
		found = inner[key]
	}
	return found
}
