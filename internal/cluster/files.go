package cluster

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ahmz1833/k8s-essentials/internal/schema"
)

// maxDashboard is what fits in a ConfigMap.
const maxDashboard = 1 << 20

// fileName also names the object in the cluster.
var fileName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,40}[a-z0-9])?$`)

// datasources are the ones in the platform's and tenants' Grafana, by the plugin a dashboard asks for.
var datasources = map[string]string{"prometheus": "metrics", "victoriametrics-logs-datasource": "logs"}

// readExtras loads the dashboards and alert rules kept as separate files next to a cluster's or tenant's settings.
func readExtras(dir string) (dashboards, rules map[string]any, err error) {
	dashboards, err = readEach(filepath.Join(dir, "dashboards", "*.json"), readDashboard)
	if err != nil {
		return nil, nil, err
	}
	rules, err = readEach(filepath.Join(dir, "rules", "*.yaml"), readRules)
	return dashboards, rules, err
}

func readEach(pattern string, read func(path string) (any, error)) (map[string]any, error) {
	paths, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	found := map[string]any{}
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		if !fileName.MatchString(name) {
			return nil, fmt.Errorf("%s: use up to 42 lowercase letters, digits and dashes in the file name", path)
		}
		if found[name], err = read(path); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	return found, nil
}

// readDashboard also fills in the data sources that dashboards from grafana.com ask for when imported by hand.
func readDashboard(path string) (any, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(content) > maxDashboard {
		return nil, errors.New("a dashboard can't be larger than 1 MiB")
	}
	var dashboard struct {
		Title  string `json:"title"`
		Inputs []struct {
			Name   string `json:"name"`
			Plugin string `json:"pluginId"`
		} `json:"__inputs"`
	}
	if err := json.Unmarshal(content, &dashboard); err != nil {
		return nil, err
	}
	if dashboard.Title == "" {
		return nil, errors.New("this is not a Grafana dashboard: it has no title")
	}
	text := string(content)
	for _, input := range dashboard.Inputs {
		if source := datasources[input.Plugin]; source != "" {
			text = strings.ReplaceAll(text, "${"+input.Name+"}", source)
		}
	}
	return text, nil
}

func readRules(path string) (any, error) {
	rules := map[string]any{}
	if err := schema.Decode(path, &rules); err != nil {
		return nil, err
	}
	if _, isList := rules["groups"].([]any); !isList {
		return nil, errors.New("a rule file needs a list of groups")
	}
	return rules, nil
}

// nested builds {a: {b: value}} from a.b, or nothing for an empty map.
func nested(path string, value map[string]any) map[string]any {
	if len(value) == 0 {
		return nil
	}
	keys := strings.Split(path, ".")
	for i := len(keys) - 1; i >= 0; i-- {
		value = map[string]any{keys[i]: value}
	}
	return value
}
