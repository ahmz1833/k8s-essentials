// Package bundle carries the catalog, charts, schemas and examples inside the tool, so that it runs from any repository.
package bundle

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed all:catalog all:charts all:schemas all:examples
var files embed.FS

// Extract writes the bundle under dir, once per content, and returns where. Helm can only read charts from disk.
func Extract(dir string) (string, error) {
	hash := sha256.New()
	err := fs.WalkDir(files, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := files.ReadFile(path)
		fmt.Fprintf(hash, "%s %d\n%s", path, len(content), content)
		return err
	})
	if err != nil {
		return "", err
	}
	target := filepath.Join(dir, fmt.Sprintf("bundle-%x", hash.Sum(nil)[:8]))
	if intact(target) {
		return target, nil
	}
	// A cache cleaner may have removed some of the files.
	if err := os.RemoveAll(target); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	// An interrupted extraction must never look like a finished one.
	partial, err := os.MkdirTemp(dir, "partial-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(partial)
	if err := os.CopyFS(partial, files); err != nil {
		return "", err
	}
	err = os.Rename(partial, target)
	if err != nil && intact(target) {
		// Another run was faster.
		return target, nil
	}
	return target, err
}

func intact(target string) bool {
	return fs.WalkDir(files, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		want, err := files.ReadFile(path)
		if err != nil {
			return err
		}
		got, err := os.ReadFile(filepath.Join(target, path))
		if err == nil && !bytes.Equal(got, want) {
			err = fs.ErrInvalid
		}
		return err
	}) == nil
}
