package status

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ahmz1833/k8s-essentials/internal/catalog"
	"github.com/ahmz1833/k8s-essentials/internal/cluster"
	"github.com/ahmz1833/k8s-essentials/internal/run"
)

type fake map[string]string

func (f fake) Read(_ context.Context, command run.Command) ([]byte, error) {
	for part, answer := range f {
		if strings.Contains(command.String(), part) {
			if answer == "fail" {
				return nil, errors.New("forbidden")
			}
			return []byte(answer), nil
		}
	}
	if strings.Contains(command.String(), "customresourcedefinition") {
		return nil, nil
	}
	return []byte(`{"items":[]}`), nil
}

func (fake) Stream(context.Context, run.Command) error {
	return errors.New("status must never change a cluster")
}

func TestOneUnreadablePartDoesNotHideTheOthers(t *testing.T) {
	report, err := Read(t.Context(), fake{
		"version -o json": `{"serverVersion":{"gitVersion":"v1.33.2"}}`,
		"resourcequotas":  "fail",
		"helm list":       `[{"name":"traefik","namespace":"traefik","status":"deployed","chart":"traefik-43.3.0","updated":"2026-01-02T03:04:05Z"}]`,
		"nodes":           `{"items":[{"metadata":{"name":"a"},"spec":{"unschedulable":true},"status":{"conditions":[{"type":"Ready","status":"True"},{"type":"DiskPressure","status":"True"}]}}]}`,
	}, &cluster.Cluster{Releases: []cluster.Release{
		{Enabled: true, Operator: catalog.Operator{Name: "traefik", Namespace: "traefik", Chart: catalog.Chart{Version: "43.4.0"}}},
		{Operator: catalog.Operator{Name: "off", Namespace: "off"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Problems) != 1 || report.KubernetesVersion != "v1.33.2" {
		t.Errorf("got %+v", report)
	}
	if len(report.Releases) != 1 || report.Releases[0].Version != "43.3.0" || report.Releases[0].Wanted != "43.4.0" {
		t.Errorf("got releases %+v", report.Releases)
	}
	if node := report.Nodes[0]; !node.Ready || strings.Join(node.Warnings, " ") != "Cordoned DiskPressure" {
		t.Errorf("got node %+v", node)
	}
}

func TestOnlyBrokenPodsAreFailing(t *testing.T) {
	tests := []struct {
		status string
		age    time.Duration
		want   string
	}{
		{`{"phase":"Running","containerStatuses":[{"ready":true}]}`, time.Hour, ""},
		{`{"phase":"Pending"}`, time.Minute, ""},
		{`{"phase":"Pending"}`, time.Hour, "Pending"},
		{`{"phase":"Pending","conditions":[{"type":"PodScheduled","status":"False"}]}`, time.Hour, "Unschedulable"},
		{`{"phase":"Running","containerStatuses":[{"state":{"waiting":{"reason":"CrashLoopBackOff"}}}]}`, time.Minute, "CrashLoopBackOff"},
		{`{"phase":"Failed","reason":"Evicted"}`, time.Hour, "Evicted"},
		{`{"phase":"Running","containerStatuses":[{"ready":false}]}`, time.Hour, "NotReady"},
	}
	for _, test := range tests {
		var status podStatus
		if err := json.Unmarshal([]byte(test.status), &status); err != nil {
			t.Fatal(err)
		}
		if got := failure(status, test.age); got != test.want {
			t.Errorf("%s: got %q, want %q", test.status, got, test.want)
		}
	}
}

func TestChartVersion(t *testing.T) {
	for chart, want := range map[string]string{
		"traefik-43.4.0": "43.4.0", "cert-manager-v1.22.0": "v1.22.0", "platform-0.1.0": "0.1.0", "k8s-2-app-1.0.0-rc.1": "1.0.0-rc.1",
	} {
		if got := chartVersion(chart); got != want {
			t.Errorf("%s: got %q, want %q", chart, got, want)
		}
	}
}

func TestSuspendedBackupsDoNotCount(t *testing.T) {
	report, err := Read(t.Context(), fake{
		"version -o json":              `{"serverVersion":{"gitVersion":"v1.33.2"}}`,
		"helm list":                    `[]`,
		"get customresourcedefinition": "found",
		"-o json --request-timeout=20s clusters.postgresql.cnpg.io":         `{"items":[{"metadata":{"namespace":"a","name":"on"}},{"metadata":{"namespace":"a","name":"off"},"status":{"conditions":[{"type":"LastBackupSucceeded","status":"False"}]}},{"metadata":{"namespace":"a","name":"copy"},"spec":{"replica":{"enabled":true}}}]}`,
		"-o json --request-timeout=20s scheduledbackups.postgresql.cnpg.io": `{"items":[{"metadata":{"namespace":"a"},"spec":{"cluster":{"name":"on"}}},{"metadata":{"namespace":"a"},"spec":{"suspend":true,"cluster":{"name":"off"}}}]}`,
	}, &cluster.Cluster{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Databases) != 3 || !report.Databases[0].Backup || report.Databases[1].Backup || report.Databases[1].Replica || report.Databases[0].BackupFailed || !report.Databases[1].BackupFailed || !report.Databases[2].Replica {
		t.Errorf("got %+v", report.Databases)
	}
}
