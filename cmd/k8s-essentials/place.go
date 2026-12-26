package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"

	bundle "github.com/ahmz1833/k8s-essentials"
	"github.com/ahmz1833/k8s-essentials/internal/catalog"
	"github.com/ahmz1833/k8s-essentials/internal/cluster"
	"github.com/ahmz1833/k8s-essentials/internal/deploy"
	"github.com/ahmz1833/k8s-essentials/internal/run"
)

// release is set when a release is built.
var release string

// version is the released version, or dev for a build of anything else.
func version() string {
	if release != "" {
		return release
	}
	info, ok := debug.ReadBuildInfo()
	if !ok || !semver.IsValid(info.Main.Version) || semver.Build(info.Main.Version) != "" || module.IsPseudoVersion(info.Main.Version) {
		return "dev"
	}
	return info.Main.Version
}

// place is where the charts and the clusters are. They usually live in different repositories.
type place struct {
	root     string
	clusters string
	cache    string
}

func (p *place) prepare() error {
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	p.cache = filepath.Join(cache, "k8s-essentials")
	if p.root == "" {
		p.root, err = bundle.Extract(p.cache)
	}
	return err
}

// dir finds a cluster by its name in the clusters folder, or by a path such as examples/org-centralized.
func (p *place) dir(name string) string {
	if strings.ContainsRune(name, filepath.Separator) {
		return filepath.Clean(name)
	}
	return filepath.Join(p.clusters, name)
}

// catalog includes your own operators, kept in a catalog folder next to the cluster's.
func (p *place) catalog(clusterDir string) ([]catalog.Operator, error) {
	if clusterDir == "" {
		return catalog.Load(p.root, filepath.Join(p.clusters, "catalog"))
	}
	return catalog.Load(p.root, filepath.Join(filepath.Dir(clusterDir), "catalog"))
}

func (p *place) load(name string) (*cluster.Cluster, error) {
	dir := p.dir(name)
	if err := p.checkExists(dir); err != nil {
		return nil, err
	}
	operators, err := p.catalog(dir)
	if err != nil {
		return nil, err
	}
	target, err := cluster.Load(p.root, dir, operators)
	if err != nil {
		return nil, err
	}
	return target, checkPin(target.Settings.Version, version())
}

func (p *place) checkExists(dir string) error {
	if isCluster(dir) {
		return nil
	}
	if err := p.checkFolder(); err != nil {
		return err
	}
	files, err := filepath.Glob(filepath.Join(p.clusters, "*", "cluster.yaml"))
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no cluster in %s, and none in the folder %s: set --clusters to the folder that holds one folder per cluster", dir, p.clusters)
	}
	var names []string
	for _, file := range files {
		names = append(names, filepath.Base(filepath.Dir(file)))
	}
	return fmt.Errorf("no cluster in %s. The folder %s has: %s", dir, p.clusters, strings.Join(names, ", "))
}

// checkFolder catches a cluster given as the folder of clusters.
func (p *place) checkFolder() error {
	if !isCluster(p.clusters) {
		return nil
	}
	path, err := filepath.Abs(p.clusters)
	if err != nil {
		return err
	}
	return fmt.Errorf("%s is a cluster, not the folder that holds clusters: use --clusters %s, and %s as the cluster's name", p.clusters, run.Quote(filepath.Dir(path)), filepath.Base(path))
}

func isCluster(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "cluster.yaml"))
	return err == nil
}

// checkPin stops a team member with another version from changing what everyone else sees.
func checkPin(pinned, running string) error {
	if pinned == "" || running == "dev" || strings.TrimPrefix(pinned, "v") == strings.TrimPrefix(running, "v") {
		return nil
	}
	return fmt.Errorf("cluster.yaml asks for k8s-essentials %s, but this is %s: install that version, or change version in cluster.yaml", pinned, running)
}

func (p *place) deployer(name string, out io.Writer, color bool) (deploy.Deployer, error) {
	target, err := p.load(name)
	if err != nil {
		return deploy.Deployer{}, err
	}
	return deploy.Deployer{
		Cluster:    target,
		Runner:     run.Shell{Out: out},
		Out:        out,
		Color:      color,
		CacheDir:   p.cache,
		RetryDelay: 2 * time.Second,
	}, nil
}
