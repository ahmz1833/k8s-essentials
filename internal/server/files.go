package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

var (
	clusterName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	// Only plain settings are served. Secrets stay encrypted on disk and are edited with sops.
	configFile = regexp.MustCompile(`^(cluster|operators|platform|tenant-defaults|tenants/[a-z0-9]([a-z0-9-]*[a-z0-9])?)\.yaml$`)
	tenantFile = regexp.MustCompile(`^tenants/`)
)

type file struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	// Version identifies the content, so that a save can't overwrite someone else's edit.
	Version string `json:"version"`
}

func versionOf(content []byte) string {
	hash := sha256.Sum256(content)
	return hex.EncodeToString(hash[:8])
}

func readConfig(dir string) ([]file, error) {
	paths := []string{"cluster.yaml", "operators.yaml", "platform.yaml", "tenant-defaults.yaml"}
	tenants, err := filepath.Glob(filepath.Join(dir, "tenants", "*.yaml"))
	if err != nil {
		return nil, err
	}
	for _, tenant := range tenants {
		paths = append(paths, path.Join("tenants", filepath.Base(tenant)))
	}
	files := []file{}
	for _, name := range paths {
		content, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		files = append(files, file{Path: name, Content: string(content), Version: versionOf(content)})
	}
	return files, nil
}

// writeConfig saves one file. An empty version means the file must not exist yet.
func writeConfig(dir, name, content, version string) (string, error) {
	if !configFile.MatchString(name) {
		return "", badRequest("%s is not a settings file", name)
	}
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(content), &document); err != nil {
		return "", badRequest("%s: %s", name, strings.TrimPrefix(err.Error(), "yaml: "))
	}
	target := filepath.Join(dir, filepath.FromSlash(name))
	if err := checkVersion(target, name, version); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return "", err
	}
	// A file shared through a link stays shared.
	if real, err := filepath.EvalSymlinks(target); err == nil {
		target = real
	}
	temporary, err := os.CreateTemp(filepath.Dir(target), ".save-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(temporary.Name()) //nolint:errcheck // Already renamed when all went well.
	_, err = temporary.WriteString(content)
	if err := errors.Join(err, temporary.Close()); err != nil {
		return "", err
	}
	return versionOf([]byte(content)), os.Rename(temporary.Name(), target)
}

func deleteTenant(dir, name, version string) error {
	if !configFile.MatchString(name) || !tenantFile.MatchString(name) {
		return badRequest("only tenant files can be deleted here")
	}
	target := filepath.Join(dir, filepath.FromSlash(name))
	if err := checkVersion(target, name, version); err != nil {
		return err
	}
	return os.Remove(target)
}

func checkVersion(target, name, version string) error {
	current, err := os.ReadFile(target)
	if errors.Is(err, fs.ErrNotExist) {
		if version != "" {
			return conflict("%s was deleted on disk", name)
		}
		return nil
	}
	if err != nil {
		return err
	}
	if versionOf(current) != version {
		return conflict("%s changed on disk since you opened it", name)
	}
	return nil
}

// createCluster starts from an example, or from a file that only names the kubeconfig context.
func createCluster(examples, clusters, name, example, kubeContext string) error {
	if !clusterName.MatchString(name) {
		return badRequest("use letters, digits, dots and dashes in the name")
	}
	dir := filepath.Join(clusters, name)
	files := []file{{Path: "cluster.yaml", Content: "{}\n"}}
	if example != "" {
		if !clusterName.MatchString(example) {
			return badRequest("unknown example %s", example)
		}
		var err error
		if files, err = readConfig(filepath.Join(examples, example)); err != nil {
			return err
		}
		if len(files) == 0 {
			return badRequest("unknown example %s", example)
		}
	}
	if err := os.MkdirAll(clusters, 0o750); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o750); errors.Is(err, fs.ErrExist) {
		return conflict("a cluster named %s already exists", name)
	} else if err != nil {
		return err
	}
	if err := fillCluster(dir, files, kubeContext); err != nil {
		return errors.Join(err, os.RemoveAll(dir))
	}
	return nil
}

func fillCluster(dir string, files []file, kubeContext string) error {
	for _, file := range files {
		if file.Path == "cluster.yaml" {
			content, err := setContext(file.Content, kubeContext)
			if err != nil {
				return err
			}
			file.Content = content
		}
		if _, err := writeConfig(dir, file.Path, file.Content, ""); err != nil {
			return err
		}
	}
	return nil
}

func setContext(content, kubeContext string) (string, error) {
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(content), &document); err != nil {
		return "", err
	}
	settings := document.Content[0]
	settings.Style = 0
	value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: kubeContext}
	for i := 0; i+1 < len(settings.Content); i += 2 {
		if settings.Content[i].Value == "context" {
			settings.Content[i+1] = value
			value = nil
			break
		}
	}
	if value != nil {
		settings.Content = append(settings.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "context"}, value)
	}
	output, err := yaml.Marshal(&document)
	return string(output), err
}

// extraFiles lists the dashboards and rules that are installed along with the settings.
func extraFiles(dir string) ([]string, error) {
	found := []string{}
	for _, pattern := range []string{"dashboards/*.json", "rules/*.yaml", "tenants/*/dashboards/*.json", "tenants/*/rules/*.yaml"} {
		paths, err := fs.Glob(os.DirFS(dir), pattern)
		if err != nil {
			return nil, err
		}
		found = append(found, paths...)
	}
	return found, nil
}

// folders lists the clusters or examples, which are the folders that hold a cluster.yaml.
func folders(parent string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(parent, "*", "cluster.yaml"))
	names := []string{}
	for _, file := range files {
		names = append(names, filepath.Base(filepath.Dir(file)))
	}
	return names, err
}

// secretNames reads the names in the encrypted file. sops leaves them readable.
func secretNames(path string) ([]string, error) {
	content, err := os.Open(path)
	names := []string{}
	if errors.Is(err, fs.ErrNotExist) {
		return names, nil
	}
	if err != nil {
		return names, err
	}
	defer content.Close()
	documents := yaml.NewDecoder(content)
	for {
		var secret struct {
			Metadata struct {
				Name string `yaml:"name"`
			} `yaml:"metadata"`
		}
		if err := documents.Decode(&secret); err != nil {
			break
		}
		if secret.Metadata.Name != "" && !strings.HasPrefix(secret.Metadata.Name, "ENC[") {
			names = append(names, secret.Metadata.Name)
		}
	}
	return names, nil
}

type httpError struct {
	status  int
	message string
}

func (e httpError) Error() string { return e.message }

func badRequest(format string, args ...any) error {
	return httpError{status: 400, message: fmt.Sprintf(format, args...)}
}

func conflict(format string, args ...any) error {
	return httpError{status: 409, message: fmt.Sprintf(format, args...)}
}
