package deploy

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"
	"sigs.k8s.io/yaml"

	"github.com/ahmz1833/k8s-essentials/internal/cluster"
	"github.com/ahmz1833/k8s-essentials/internal/run"
)

const dockerHub = "docker.io"

var (
	imageField = regexp.MustCompile(`(?m)^\s*(?:- )?image: ["']?([^\s"']+)`)
	// Operators also get the images they start through arguments and variables.
	imageText = regexp.MustCompile(`[a-z0-9][a-z0-9.-]*(?::[0-9]+)?(?:/[a-z0-9._-]+)+(?::\w[\w.-]*|@sha256:[0-9a-f]+)`)
)

// useMirrors points the images in each chart's values at the cluster's mirrors.
func (d Deployer) useMirrors(ctx context.Context, releases []cluster.Release, kubernetesVersion string) error {
	mirrors := longestFirst(d.Cluster.Settings.Mirrors)
	if len(mirrors) == 0 {
		return nil
	}
	problems := make([]error, len(releases))
	var group errgroup.Group
	group.SetLimit(parallelDownloads)
	for i := range releases {
		group.Go(func() error {
			problems[i] = d.mirror(ctx, &releases[i], mirrors, kubernetesVersion)
			return nil
		})
	}
	_ = group.Wait()
	return errors.Join(problems...)
}

// mirror renders the chart before and after, because charts put image names together in their own ways.
func (d Deployer) mirror(ctx context.Context, release *cluster.Release, mirrors mirrors, kubernetesVersion string) error {
	before, err := d.render(ctx, *release, kubernetesVersion)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		d.note("%s can't use the mirrors, because its images are unknown: %s", release.Name, err)
		return nil
	}
	output, err := d.Runner.Read(ctx, run.Command{Name: "helm", Args: []string{"show", "values", release.ChartPath}})
	if err != nil {
		return err
	}
	var defaults map[string]any
	if err := yaml.Unmarshal(output, &defaults); err != nil {
		return err
	}
	rewriter := rewriter{mirrors: mirrors}
	for _, image := range append(imagesIn(before), imageText.FindAllString(before, -1)...) {
		name, _ := splitTag(fullName(image))
		rewriter.sources = append(rewriter.sources, name)
	}
	changes, _ := rewriter.rewrite(cluster.Merge(defaults, release.Values)).(map[string]any)
	if len(changes) > 0 {
		release.Values = cluster.Merge(release.Values, changes)
	}
	after, err := d.render(ctx, *release, kubernetesVersion)
	if err != nil {
		return err
	}
	return mirrors.check(release.Name, imagesIn(before), imagesIn(after))
}

func (d Deployer) render(ctx context.Context, release cluster.Release, kubernetesVersion string) (string, error) {
	values, err := d.cacheValues(release)
	if err != nil {
		return "", err
	}
	args := []string{"template", release.Name, release.ChartPath, "--namespace", release.Namespace, "--values", values}
	if kubernetesVersion != "" {
		args = append(args, "--kube-version", kubernetesVersion)
	}
	output, err := d.Runner.Read(ctx, run.Command{Name: "helm", Args: args})
	return string(output), err
}

func imagesIn(manifests string) []string {
	var images []string
	for _, match := range imageField.FindAllStringSubmatch(manifests, -1) {
		images = append(images, match[1])
	}
	return images
}

type mirrors []cluster.Mirror

func longestFirst(settings []cluster.Mirror) mirrors {
	sorted := slices.Clone(settings)
	slices.SortStableFunc(sorted, func(a, b cluster.Mirror) int { return len(b.From) - len(a.From) })
	return sorted
}

// check fails if the chart doesn't end up with exactly the mirrored images: a wrong name would only show as a failing pod.
func (m mirrors) check(release string, before, after []string) error {
	for i := range after {
		after[i] = fullName(after[i])
	}
	var expected []string
	for _, image := range before {
		want, mirrored := m.find(image)
		if !mirrored {
			want = fullName(image)
		}
		expected = append(expected, want)
		if !slices.Contains(after, want) {
			return fmt.Errorf("%s: the tool can't mirror the image %s; set it to %s in the values yourself", release, image, want)
		}
	}
	for _, image := range after {
		if !slices.Contains(expected, image) {
			return fmt.Errorf("%s: using the mirrors would lead to the unknown image %s; set the right one in the values yourself", release, image)
		}
	}
	return nil
}

// find returns where an image is mirrored. An image already on a mirror stays there.
func (m mirrors) find(image string) (string, bool) {
	image = fullName(image)
	if slices.ContainsFunc(m, func(mirror cluster.Mirror) bool { _, on := cutPath(image, mirror.To); return on }) {
		return "", false
	}
	for _, mirror := range m {
		if rest, found := cutPath(image, mirror.From); found {
			return mirror.To + rest, true
		}
	}
	return "", false
}

// cutPath removes a prefix that ends where a part of the image name does.
func cutPath(image, prefix string) (string, bool) {
	rest, found := strings.CutPrefix(image, prefix)
	return rest, found && (rest == "" || strings.ContainsAny(rest[:1], "/:@"))
}

// fullName spells out what container runtimes assume: nginx is docker.io/library/nginx.
func fullName(image string) string {
	host, path, hasPath := strings.Cut(image, "/")
	if !hasPath || (!strings.ContainsAny(host, ".:") && host != "localhost") {
		host, path = dockerHub, image
	}
	if host == dockerHub && !strings.Contains(path, "/") {
		path = "library/" + path
	}
	return host + "/" + path
}

func splitTag(image string) (name, tag string) {
	end := strings.LastIndex(image, "/") + 1
	if tag := strings.IndexAny(image[end:], ":@"); tag >= 0 {
		end += tag
		return image[:end], image[end:]
	}
	return image, ""
}

// rewriter changes the values that name an image.
type rewriter struct {
	mirrors mirrors
	// sources are the images the chart uses without mirrors, without their tags.
	sources []string
}

// rewrite returns only the values to change, or nil. Lists are returned whole, because Helm replaces them.
func (r rewriter) rewrite(node any) any {
	switch node := node.(type) {
	case map[string]any:
		changes := r.rewriteImage(node)
		for key, value := range node {
			if changed := r.rewrite(value); changed != nil {
				changes[key] = changed
			}
		}
		if len(changes) > 0 {
			return changes
		}
	case []any:
		list, changed := slices.Clone(node), false
		for i, item := range list {
			change := r.rewrite(item)
			if change == nil {
				continue
			}
			changed = true
			if fields, isMap := item.(map[string]any); isMap {
				change = cluster.Merge(fields, change.(map[string]any))
			}
			list[i] = change
		}
		if changed {
			return list
		}
	}
	return nil
}

// rewriteImage handles an image in one text, as a repository, or split into registry and path.
func (r rewriter) rewriteImage(fields map[string]any) map[string]any {
	changes := map[string]any{}
	_, hasRegistry := fields["registry"]
	_, hasRepository := fields["repository"]
	keys := []string{"repository", "image"}
	if hasRegistry || hasRepository {
		keys = append(keys, "name")
	}
	for _, key := range keys {
		path, _ := fields[key].(string)
		if path == "" {
			continue
		}
		name, tag := splitTag(path)
		source, known := r.source(fields, name)
		if !known {
			break
		}
		mirrored, found := r.mirrors.find(source)
		switch {
		case !found:
		case hasRegistry:
			changes["registry"], changes[key], _ = strings.Cut(mirrored+tag, "/")
		case hasRepository:
			changes["repository"] = mirrored + tag
		default:
			changes[key] = mirrored + tag
		}
		break
	}
	return changes
}

// source completes a name, because the registry is often set elsewhere in the chart.
func (r rewriter) source(fields map[string]any, name string) (source string, known bool) {
	for _, key := range []string{"registry", "defaultRegistry"} {
		if registry, _ := fields[key].(string); registry != "" {
			return registry + "/" + name, true
		}
	}
	if slices.Contains(r.sources, fullName(name)) {
		return name, true
	}
	suffix := "/" + strings.TrimPrefix(name, "/")
	for _, source := range r.sources {
		if strings.HasSuffix(source, suffix) {
			return source, true
		}
	}
	return name, !strings.HasPrefix(name, "/")
}
