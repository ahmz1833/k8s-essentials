package cluster

import (
	"strings"
	"testing"
)

const needed = `
victoria-metrics-operator: {enabled: true}
logging-operator: {enabled: true}
victoria-logs: {enabled: true}
`

func TestDashboardsAndRulesComeFromFiles(t *testing.T) {
	cluster, err := loadFiles(t, map[string]string{
		"cluster.yaml":         "context: a",
		"operators.yaml":       needed,
		"platform.yaml":        "",
		"dashboards/shop.json": `{"title": "Shop", "uid": "${DS_MAIN}", "__inputs": [{"name": "DS_MAIN", "pluginId": "prometheus"}]}`,
		"rules/shop.yaml":      "groups: [{name: shop, rules: []}]",
	})
	if err != nil {
		t.Fatal(err)
	}
	platform := cluster.Releases[len(cluster.Releases)-1].Values
	dashboard, _ := lookup(platform, "grafana.dashboards.shop").(string)
	if !strings.Contains(dashboard, `"uid": "metrics"`) {
		t.Errorf("the data source was not filled in: %s", dashboard)
	}
	if lookup(platform, "alerting.rules.shop.groups") == nil {
		t.Errorf("the rules are missing: %v", platform)
	}
}

func TestUnusableFilesAreRejected(t *testing.T) {
	tests := map[string]struct{ path, content, want string }{
		"not a dashboard":           {"dashboards/a.json", "{}", "no title"},
		"name not allowed":          {"dashboards/My Shop.json", `{"title": "a"}`, "lowercase"},
		"rules without groups":      {"rules/a.yaml", "rules: []", "groups"},
		"tenant has central charts": {"tenants/red/dashboards/a.json", `{"title": "a"}`, "monitoring.dedicated"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := loadFiles(t, map[string]string{
				"cluster.yaml":     "{context: a, podCIDRs: [10.0.0.0/16]}",
				"operators.yaml":   needed,
				"platform.yaml":    "",
				"tenants/red.yaml": "namespaces: [{name: red}]",
				test.path:          test.content,
			})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got error %v, want one containing %q", err, test.want)
			}
		})
	}
}
