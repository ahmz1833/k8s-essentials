package access

import (
	"os"
	"path/filepath"
	"testing"
)

const tenantYAML = `# Owned by the payments team.
namespaces:
  - name: pay # production
users:
  # On call
  - {identity: ann@example.com-aaaaaa, role: editor, expires: "2030-01-01"}
`

func open(t *testing.T, content string) (*TenantFile, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "tenants", "pay.yaml")
	if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := OpenTenant(dir, "pay")
	if err != nil {
		t.Fatal(err)
	}
	return file, path
}

func expect(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestEditingKeepsCommentsAndLayout(t *testing.T) {
	file, path := open(t, tenantYAML)
	if err := file.AddPerson(Person{Identity: "bob@example.com-bbbbbb", Role: "viewer", Expires: "2031-01-01"}); err != nil {
		t.Fatal(err)
	}
	if err := file.AddPipeline("gitlab-cccccc"); err != nil {
		t.Fatal(err)
	}
	file.SetExpiry("bob@example.com-bbbbbb", "2030-06-01")
	if err := file.Save(); err != nil {
		t.Fatal(err)
	}
	expect(t, path, tenantYAML+`  - identity: bob@example.com-bbbbbb
    role: viewer
    expires: "2030-06-01"
pipelines:
  - gitlab-cccccc
`)
	if err := file.Restore(); err != nil {
		t.Fatal(err)
	}
	expect(t, path, tenantYAML)
}

func TestAddingToAnEmptyList(t *testing.T) {
	for _, empty := range []string{"pipelines: []\n", "pipelines:\n"} {
		file, path := open(t, "namespaces: [{name: pay}]\n"+empty)
		if err := file.AddPipeline("gitlab-cccccc"); err != nil {
			t.Fatal(err)
		}
		if err := file.Save(); err != nil {
			t.Fatal(err)
		}
		expect(t, path, "namespaces: [{name: pay}]\npipelines:\n  - gitlab-cccccc\n")
	}
}

func TestRemoveMatchesOnlyTheExactIdentity(t *testing.T) {
	file, path := open(t, "users:\n  - identity: ann@example.com-aaaaaa\n    role: editor\n  - identity: ann@example.com-bbbbbb\n    role: editor\n")
	if file.Remove("ann@example.com") {
		t.Fatal("removed by email alone")
	}
	if !file.Remove("ann@example.com-aaaaaa") {
		t.Fatal("did not find the identity")
	}
	if err := file.Save(); err != nil {
		t.Fatal(err)
	}
	expect(t, path, "users:\n  - identity: ann@example.com-bbbbbb\n    role: editor\n")
}

func TestAnotherEditIsNeverOverwritten(t *testing.T) {
	file, path := open(t, tenantYAML)
	if err := file.AddPipeline("gitlab-cccccc"); err != nil {
		t.Fatal(err)
	}
	if err := file.Save(); err != nil {
		t.Fatal(err)
	}
	const other = "namespaces: []\n"
	if err := os.WriteFile(path, []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	if file.Save() == nil || file.Restore() == nil {
		t.Error("the other edit was overwritten")
	}
	expect(t, path, other)
}
