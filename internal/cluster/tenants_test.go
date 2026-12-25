package cluster

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func withTenants(files map[string]string) map[string]string {
	all := map[string]string{
		"cluster.yaml":  "{context: a, podCIDRs: [10.0.0.0/8]}",
		"platform.yaml": "{metrics: {enabled: false}, logging: {enabled: false}}",
	}
	for name, content := range files {
		all[name] = content
	}
	return all
}

func TestTenantValuesOverrideTheSharedOnes(t *testing.T) {
	cluster, err := loadFiles(t, withTenants(map[string]string{
		"tenant-defaults.yaml": "{quota: {pods: 10, requests.cpu: 1}, network: {blockedCIDRs: [192.0.2.0/24]}}",
		"tenants/red.yaml":     "{namespaces: [{name: red-app}], quota: {pods: 20, requests.storage: null}, monitoring: {dedicated: true}}",
		"operators.yaml":       "victoria-metrics-operator: {enabled: true}",
	}))
	if err != nil {
		t.Fatal(err)
	}
	tenant := cluster.Releases[len(cluster.Releases)-1]
	if tenant.Name != "tenant-red" || tenant.Namespace != AdminNamespace {
		t.Fatalf("got %+v", tenant)
	}
	if want := []string{"red-app", "red-ops"}; !slices.Equal(tenant.TenantNamespaces, want) {
		t.Errorf("got namespaces %v, want %v", tenant.TenantNamespaces, want)
	}
	// Helm needs the null to remove its default.
	if want := map[string]any{"pods": 20.0, "requests.cpu": 1.0, "requests.storage": nil}; !reflect.DeepEqual(tenant.Values["quota"], want) {
		t.Errorf("got quota %v, want %v", tenant.Values["quota"], want)
	}
	if want := map[string]any{"podCIDRs": []any{"10.0.0.0/8"}, "blockedCIDRs": []any{"192.0.2.0/24"}}; !reflect.DeepEqual(tenant.Values["network"], want) {
		t.Errorf("got network %v, want %v", tenant.Values["network"], want)
	}
}

func TestInvalidTenantsAreRejected(t *testing.T) {
	const red = "{namespaces: [{name: red}], domains: [red.example.com]}"
	tests := map[string]struct {
		files map[string]string
		want  string
	}{
		"no pod addresses":        {map[string]string{"cluster.yaml": "context: a", "tenants/red.yaml": red}, "podCIDRs"},
		"own pod addresses":       {map[string]string{"tenants/red.yaml": "{namespaces: [{name: red}], network: {podCIDRs: [192.0.2.0/24]}}"}, "cluster.yaml"},
		"another name":            {map[string]string{"tenants/blue.yaml": "{name: red, namespaces: [{name: red}]}"}, "named red"},
		"reserved namespace":      {map[string]string{"tenants/red.yaml": "namespaces: [{name: kube-system}]"}, "namespaces"},
		"namespace of operator":   {map[string]string{"tenants/red.yaml": "namespaces: [{name: traefik}]"}, "traefik and tenant-red"},
		"namespace used twice":    {map[string]string{"tenants/red.yaml": red, "tenants/blue.yaml": "namespaces: [{name: red}]"}, "both use the namespace red"},
		"domain within another's": {map[string]string{"tenants/red.yaml": red, "tenants/blue.yaml": "{namespaces: [{name: blue}], domains: [x.red.example.com]}"}, "overlaps"},
		"people in the defaults":  {map[string]string{"tenant-defaults.yaml": "pipelines: [ci-aaaaaa]", "tenants/red.yaml": red}, "can't hold pipelines"},
		"identity without a hash": {map[string]string{"tenants/red.yaml": "{namespaces: [{name: red}], users: [{identity: a@example.com, role: editor}]}"}, "identity"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := loadFiles(t, withTenants(test.files))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got error %v, want one containing %q", err, test.want)
			}
		})
	}
}

func TestTenantsNeedThePlatform(t *testing.T) {
	_, err := loadFiles(t, map[string]string{"cluster.yaml": "{context: a, podCIDRs: [10.0.0.0/8]}", "tenants/red.yaml": "namespaces: [{name: red}]"})
	if err == nil || !strings.Contains(err.Error(), "platform.yaml") {
		t.Fatalf("got error %v", err)
	}
}

func TestChartsShareTheWorkloadsDashboard(t *testing.T) {
	var copies [][]byte
	for _, chart := range []string{"platform", "tenant"} {
		data, err := os.ReadFile(filepath.Join(root, "charts", chart, "files", "dashboards", "workloads.json"))
		if err != nil {
			t.Fatal(err)
		}
		copies = append(copies, data)
	}
	if string(copies[0]) != string(copies[1]) {
		t.Fatal("the copies differ; edit both")
	}
}
