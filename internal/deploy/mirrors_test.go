package deploy

import (
	"reflect"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/ahmz1833/k8s-essentials/internal/cluster"
)

var testMirrors = longestFirst([]cluster.Mirror{
	{From: "docker.io", To: "m.example.com"},
	{From: "registry.k8s.io", To: "m.example.com/k8s"},
	{From: "registry.k8s.io/sig-storage", To: "m.example.com/flat"},
})

func TestMirroredNames(t *testing.T) {
	for image, want := range map[string]string{
		"nginx":                                "m.example.com/library/nginx",
		"grafana/grafana:1":                    "m.example.com/grafana/grafana:1",
		"docker.io/traefik:v3":                 "m.example.com/library/traefik:v3",
		"registry.k8s.io/pause@sha256:aa":      "m.example.com/k8s/pause@sha256:aa",
		"registry.k8s.io/sig-storage/nfs:1":    "m.example.com/flat/nfs:1",
		"registry.k8s.io/sig-storage-more/a:1": "m.example.com/k8s/sig-storage-more/a:1",
		"quay.io/a/b:1":                        "",
		"m.example.com/grafana/grafana:1":      "",
		"localhost/a:1":                        "",
		"registry.k8s.io.example.com/a/b:1":    "",
	} {
		if got, found := testMirrors.find(image); got != want || found != (want != "") {
			t.Errorf("%s: got %q, want %q", image, got, want)
		}
	}
}

func TestEveryWayToWriteAnImageIsMirrored(t *testing.T) {
	tests := map[string]struct{ values, want string }{
		"one text":           {"image: docker.io/grafana/grafana:1", "image: m.example.com/grafana/grafana:1"},
		"repository":         {"image: {repository: registry.k8s.io/pause, tag: 1}", "image: {repository: m.example.com/k8s/pause}"},
		"registry":           {"image: {registry: docker.io, repository: a/b}", "image: {registry: m.example.com, repository: a/b}"},
		"shared registry":    {"image: {registry: null, repository: shared/app}", "image: {registry: m.example.com, repository: shared/app}"},
		"path after a base":  {"image: {repository: /sig-storage/csi}", "image: {repository: m.example.com/flat/csi}"},
		"only a name":        {"image: {name: controller, repository: ''}", "image: {repository: m.example.com/k8s/team/controller}"},
		"in a list":          {"extra: [{name: a, image: nginx:1}, {name: b}]", "extra: [{name: a, image: 'm.example.com/library/nginx:1'}, {name: b}]"},
		"not mirrored":       {"image: {repository: quay.io/a/b}", "null"},
		"unknown base":       {"image: {repository: /other/app}", "null"},
		"a name of no image": {"service: {name: controller}", "null"},
	}
	rewriter := rewriter{mirrors: testMirrors, sources: []string{
		"docker.io/shared/app", "registry.k8s.io/sig-storage/csi", "registry.k8s.io/team/controller",
	}}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var values, want any
			if err := yaml.Unmarshal([]byte(test.values), &values); err != nil {
				t.Fatal(err)
			}
			if err := yaml.Unmarshal([]byte(test.want), &want); err != nil {
				t.Fatal(err)
			}
			if got := rewriter.rewrite(values); !reflect.DeepEqual(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

func TestWrongImagesAreRefused(t *testing.T) {
	before := []string{"docker.io/a/b:1", "quay.io/c/d:1"}
	if err := testMirrors.check("app", before, []string{"m.example.com/a/b:1", "quay.io/c/d:1"}); err != nil {
		t.Error(err)
	}
	for name, after := range map[string][]string{
		"not mirrored": {"docker.io/a/b:1", "quay.io/c/d:1"},
		"broken name":  {"m.example.com/a/b:1", "quay.io/c/d:1", "quay.io/m.example.com/a/b:1"},
	} {
		if testMirrors.check("app", before, after) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
