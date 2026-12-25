package cluster

import (
	"strings"
	"testing"
)

func TestMissingRequirementsAreReportedTogether(t *testing.T) {
	_, err := loadFiles(t, map[string]string{
		"cluster.yaml":     "{context: a, podCIDRs: [10.0.0.0/8]}",
		"operators.yaml":   "cert-manager-webhook-cdnir: {enabled: true}",
		"platform.yaml":    "certificates: {enabled: true}",
		"tenants/red.yaml": "{namespaces: [{name: red}], postgres: {enabled: true}}",
	})
	if err == nil {
		t.Fatal("got no error")
	}
	for _, want := range []string{
		"cert-manager-webhook-cdnir needs cert-manager",
		"platform needs cert-manager",
		"platform needs victoria-metrics-operator",
		"platform needs logging-operator",
		"platform needs victoria-logs",
		"tenant-red needs cloudnative-pg",
		"tenant-red needs longhornLocal.enabled: true in platform.yaml",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q is missing from:\n%v", want, err)
		}
	}
}

func TestRequirementsAreMetInOtherWays(t *testing.T) {
	tests := map[string]string{
		"installed by other means": "{logging: {enabled: false}}",
		"feature switched off":     "{metrics: {enabled: false}, logging: {enabled: false}}",
	}
	for name, platform := range tests {
		t.Run(name, func(t *testing.T) {
			operators := ""
			if name == "installed by other means" {
				operators = "victoria-metrics-operator: {enabled: false, external: true}"
			}
			if _, err := loadFiles(t, map[string]string{"cluster.yaml": "context: a", "operators.yaml": operators, "platform.yaml": platform}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLogsSentElsewhereNeedNoVictoriaLogs(t *testing.T) {
	cluster, err := loadFiles(t, map[string]string{
		"cluster.yaml":   "context: a",
		"operators.yaml": "logging-operator: {enabled: true}",
		"platform.yaml":  "{metrics: {enabled: false}, logging: {output: {loki: {url: x}}}}",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := cluster.Releases[len(cluster.Releases)-1].Requires; strings.Join(got, " ") != "logging-operator" {
		t.Fatalf("got %v", got)
	}
}
