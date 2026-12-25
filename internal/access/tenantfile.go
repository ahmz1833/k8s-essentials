package access

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

type Person struct {
	Identity string `yaml:"identity" json:"identity"`
	Role     string `yaml:"role" json:"role"`
	Expires  string `yaml:"expires,omitempty" json:"expires,omitempty"`
}

// TenantFile edits one tenant's YAML in place, keeping its comments.
type TenantFile struct {
	path     string
	original []byte
	// onDisk is what the file should hold now, unless someone else edits it.
	onDisk   []byte
	document yaml.Node
}

func OpenTenant(clusterDir, tenant string) (*TenantFile, error) {
	// A file shared through a link stays shared.
	path, err := filepath.EvalSymlinks(filepath.Join(clusterDir, "tenants", tenant+".yaml"))
	if err != nil {
		return nil, err
	}
	file := &TenantFile{path: path}
	if file.original, err = os.ReadFile(path); err != nil {
		return nil, err
	}
	file.onDisk = file.original
	if err := yaml.Unmarshal(file.original, &file.document); err != nil {
		return nil, fmt.Errorf("%s: %w", file.path, err)
	}
	if len(file.document.Content) == 0 || file.document.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s holds no settings", file.path)
	}
	return file, nil
}

func (f *TenantFile) AddPerson(person Person) error {
	return f.add("users", person)
}

func (f *TenantFile) AddPipeline(name string) error {
	return f.add("pipelines", name)
}

// Remove takes a person or pipeline out by its full identity, and reports whether it was there.
func (f *TenantFile) Remove(identity string) bool {
	removed := false
	for _, key := range []string{"users", "pipelines"} {
		list := f.list(key)
		if list == nil {
			continue
		}
		var kept []*yaml.Node
		for _, item := range list.Content {
			if identityOf(item) == identity {
				removed = true
			} else {
				kept = append(kept, item)
			}
		}
		list.Content = kept
	}
	return removed
}

// SetExpiry records the date the cluster really granted, which can be earlier than the one requested.
func (f *TenantFile) SetExpiry(identity, date string) {
	list := f.list("users")
	if list == nil {
		return
	}
	for _, item := range list.Content {
		if identityOf(item) == identity {
			if expires := child(item, "expires"); expires != nil {
				expires.Value = date
			}
		}
	}
}

// Save fails if someone else edited the file in the meantime.
func (f *TenantFile) Save() error {
	var content bytes.Buffer
	encoder := yaml.NewEncoder(&content)
	encoder.SetIndent(2)
	if err := encoder.Encode(&f.document); err != nil {
		return err
	}
	return f.replace(content.Bytes())
}

// Restore undoes Save, unless someone else edited the file in the meantime.
func (f *TenantFile) Restore() error {
	if err := f.replace(f.original); err != nil {
		return fmt.Errorf("the access change was not undone: %w", err)
	}
	return nil
}

func (f *TenantFile) replace(content []byte) error {
	current, err := os.ReadFile(f.path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, f.onDisk) {
		return fmt.Errorf("%s was edited in the meantime", f.path)
	}
	if err := replaceFile(f.path, content); err != nil {
		return err
	}
	f.onDisk = content
	return nil
}

func (f *TenantFile) add(key string, value any) error {
	list := f.list(key)
	if list == nil {
		root := f.document.Content[0]
		list = &yaml.Node{Kind: yaml.SequenceNode}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, list)
	}
	if list.Kind != yaml.SequenceNode {
		return fmt.Errorf("%s: %s is not a list", f.path, key)
	}
	item := &yaml.Node{}
	if err := item.Encode(value); err != nil {
		return err
	}
	if len(list.Content) == 0 {
		list.Style = 0
	}
	list.Content = append(list.Content, item)
	return nil
}

func (f *TenantFile) list(key string) *yaml.Node {
	list := child(f.document.Content[0], key)
	if list != nil && list.Tag == "!!null" {
		*list = yaml.Node{Kind: yaml.SequenceNode}
	}
	return list
}

func identityOf(item *yaml.Node) string {
	if item.Kind == yaml.ScalarNode {
		return item.Value
	}
	if identity := child(item, "identity"); identity != nil {
		return identity.Value
	}
	return ""
}

func child(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

// replaceFile never leaves a half-written file behind.
func replaceFile(path string, content []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".tenant-*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name()) //nolint:errcheck // Already renamed when all went well.
	_, err = temporary.Write(content)
	if closeErr := temporary.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(temporary.Name(), info.Mode())
	}
	if err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}
