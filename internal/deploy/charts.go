package deploy

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/ahmz1833/k8s-essentials/internal/cluster"
	"github.com/ahmz1833/k8s-essentials/internal/run"
)

const (
	parallelDownloads = 6
	downloadAttempts  = 3
)

// fetchCharts downloads each chart once. Versions are pinned, so a cached chart stays valid.
func (d Deployer) fetchCharts(ctx context.Context, releases []cluster.Release) error {
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(parallelDownloads)
	for i := range releases {
		release := &releases[i]
		if release.ChartPath != "" {
			continue
		}
		group.Go(func() error {
			path, err := d.fetchChart(ctx, *release)
			release.ChartPath = path
			return err
		})
	}
	return group.Wait()
}

func (d Deployer) fetchChart(ctx context.Context, release cluster.Release) (string, error) {
	chart := release.Chart
	source := sha256.Sum256([]byte(chart.Repository))
	dir := filepath.Join(d.CacheDir, "charts", fmt.Sprintf("%x", source[:6]))
	path := filepath.Join(dir, chart.Name+"-"+chart.Version+".tgz")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	// An interrupted download must never look like a finished one.
	partial, err := os.MkdirTemp(dir, "partial-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(partial)

	args := []string{"pull", chart.Name, "--repo", chart.Repository}
	if strings.HasPrefix(chart.Repository, "oci://") {
		args = []string{"pull", chart.Repository + "/" + chart.Name}
	}
	args = append(args, "--version", chart.Version, "--destination", partial)
	for attempt := 1; ; attempt++ {
		_, err = d.Runner.Read(ctx, run.Command{Name: "helm", Args: args})
		if err == nil {
			break
		}
		if attempt == downloadAttempts {
			return "", err
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(d.RetryDelay * time.Duration(attempt)):
		}
	}
	files, err := filepath.Glob(filepath.Join(partial, "*.tgz"))
	if err != nil {
		return "", err
	}
	if len(files) != 1 {
		return "", fmt.Errorf("helm pull %s: expected one chart, got %d", chart.Name, len(files))
	}
	return path, os.Rename(files[0], path)
}
