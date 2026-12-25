package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const root = "../.."

func TestRepositoryCatalogIsValid(t *testing.T) {
	if _, err := Load(root, ""); err != nil {
		t.Fatal(err)
	}
}

func TestOperatorsInstallAfterTheirDependencies(t *testing.T) {
	operators, err := Load(repository(t, map[string]string{
		"app":  entry("app", "requires: [base]"),
		"base": entry("base", ""),
	}), "")
	if err != nil {
		t.Fatal(err)
	}
	if operators[0].Name != "base" || operators[1].Name != "app" {
		t.Fatalf("got order %s, %s", operators[0].Name, operators[1].Name)
	}
}

func TestInvalidEntriesAreRejected(t *testing.T) {
	tests := map[string]struct {
		files map[string]string
		want  string
	}{
		"name differs from file": {map[string]string{"app": entry("other", "")}, "file name says"},
		"unknown field":          {map[string]string{"app": entry("app", "colour: red")}, "colour"},
		"version range":          {map[string]string{"app": strings.Replace(entry("app", ""), "1.2.3", "^1.2", 1)}, "/chart/version"},
		"values break schema":    {map[string]string{"app": entry("app", "values: {replicas: many}")}, "default values"},
		"unknown dependency":     {map[string]string{"app": entry("app", "requires: [ghost]")}, "ghost"},
		"dependency cycle": {map[string]string{
			"a": entry("a", "requires: [b]"),
			"b": entry("b", "requires: [a]"),
		}, "in a circle"},
		"storage after others": {map[string]string{
			"disk": strings.Replace(entry("disk", "requires: [app]"), "category: core", "category: storage", 1),
			"app":  entry("app", ""),
		}, "storage is installed first"},
		"empty catalog": {nil, "no operators found"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Load(repository(t, test.files), "")
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got error %v, want one containing %q", err, test.want)
			}
		})
	}
}

func entry(name, extra string) string {
	return `name: ` + name + `
title: App
description: An app.
category: core
homepage: https://example.com
chart: {repository: https://example.com/charts, name: app, version: 1.2.3}
namespace: app
schema:
  type: object
  properties:
    replicas: {type: integer}
` + extra + "\n"
}

func repository(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	format, err := os.ReadFile(filepath.Join(root, "schemas", "operator.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "schemas", "operator.schema.json"), string(format))
	for name, content := range files {
		write(t, filepath.Join(dir, "catalog", "operators", name+".yaml"), content)
	}
	return dir
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOwnOperatorsAreAddedAndWin(t *testing.T) {
	builtIn := repository(t, map[string]string{"app": entry("app", ""), "base": entry("base", "")})
	own := repository(t, map[string]string{
		"app":  strings.Replace(entry("app", ""), "1.2.3", "2.0.0", 1),
		"mine": entry("mine", "requires: [base]"),
	})
	operators, err := Load(builtIn, filepath.Join(own, "catalog", "operators"))
	if err != nil {
		t.Fatal(err)
	}
	versions := map[string]string{}
	for _, operator := range operators {
		versions[operator.Name] = operator.Chart.Version
	}
	if len(operators) != 3 || versions["app"] != "2.0.0" || versions["mine"] == "" {
		t.Fatalf("got %v", versions)
	}
}
