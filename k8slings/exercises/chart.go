package exercises

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/cleonte/lingscore/watcher"

	"github.com/cleonte/k8slings/k8slings/chart"
	"github.com/cleonte/k8slings/k8slings/check"
	"github.com/cleonte/k8slings/k8slings/cluster"
)

// Renderer renders a chart. It is implemented by cluster.Helm, the one place
// that runs the helm binary; tests may use a fake.
type Renderer interface {
	// Has says whether helm can be run.
	Has() bool
	// Template renders the chart made of files (names relative to the chart
	// folder, forward slashes) the way `helm template` does.
	Template(ctx context.Context, files map[string][]byte, o chart.Options) (cluster.HelmResult, error)
}

// chartFilesEmbedded reads the chart of the exercise from fsys (the embedded
// exercises tree, or a solutions tree laid out the same way), without the files
// that stay in the binary.
func (e Exercise) chartFilesEmbedded(fsys fs.FS) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := fs.WalkDir(fsys, e.Path, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || EmbeddedOnly(name) {
			return nil
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		files[strings.TrimPrefix(name, e.Path+"/")] = data
		return nil
	})
	return files, err
}

// chartFilesOnDisk reads the chart of the exercise from the learner's folder.
// Only regular files are read: a link could lead out of the folder.
func (e Exercise) chartFilesOnDisk() (map[string][]byte, error) {
	root := filepath.FromSlash(e.Path)
	files := map[string][]byte{}
	err := filepath.WalkDir(root, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Regular files only (a link could lead out of the folder), and not the
		// backups and swap files of an editor: a stray templates/.x.swp would be
		// rendered like a template.
		if !d.Type().IsRegular() || !watcher.SkipEditorFiles(name) || d.Name() == ".DS_Store" {
			return nil
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = data
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("cannot read the chart in %s: %w", e.Path, err)
	}
	return files, nil
}

// ChartFilesWith is the shipped chart of the exercise with the files of overlay
// (names relative to the chart folder) put over it. The proofs build the
// solution, the alternatives and the shortcuts this way.
func (e Exercise) ChartFilesWith(embedded fs.FS, overlay map[string][]byte) (map[string][]byte, error) {
	files, err := e.chartFilesEmbedded(embedded)
	if err != nil {
		return nil, err
	}
	for name, data := range overlay {
		files[name] = data
	}
	return files, nil
}

// RunChart renders the chart made of files and checks the objects it renders
// like a manifest: the strict schema, then the assertions of check.yaml. A
// chart that does not render is the failure, shortened for the learner.
func (e Exercise) RunChart(ctx context.Context, env *Env, files map[string][]byte) (Result, error) {
	if env.Helm == nil || !env.Helm.Has() {
		return Result{}, &SkippedError{fmt.Sprintf("%s %s", e.Name, HelmSkipReason())}
	}
	if reason := e.SkipReason(env.Availability(ctx)); reason != "" {
		return Result{}, &SkippedError{fmt.Sprintf("%s %s", e.Name, reason)}
	}
	raw, err := fs.ReadFile(env.Embedded, e.CheckPath())
	if err != nil {
		return Result{}, fmt.Errorf("%s has no check.yaml: %w", e.Name, err)
	}
	c, err := check.Load(raw)
	if err != nil {
		return Result{}, fmt.Errorf("%s: %w", e.Name, err)
	}
	var opts chart.Options
	if c.Chart != nil {
		opts = *c.Chart
	}
	res, err := env.Helm.Template(ctx, files, opts)
	switch {
	case errors.Is(err, cluster.ErrNoHelm):
		return Result{}, &SkippedError{fmt.Sprintf("%s %s", e.Name, HelmSkipReason())}
	case res.TimedOut:
		return Result{}, &FailedError{Lines: []string{"Rendering the chart took too long."}}
	case res.Truncated:
		return Result{}, &FailedError{Lines: []string{"The chart renders far more than an exercise should."}}
	case err != nil:
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		lines := chart.Short(res.Stderr, res.Dir)
		if len(lines) == 0 {
			lines = []string{err.Error()}
		}
		lines[0] = "The chart does not render: " + lines[0]
		return Result{}, &FailedError{Lines: lines}
	}
	objs, err := ParseObjects([]byte(res.Stdout))
	if err != nil {
		return Result{}, &FailedError{Lines: []string{"The chart renders YAML that cannot be read: " + err.Error()}}
	}
	if len(objs) == 0 {
		return Result{}, &FailedError{Lines: []string{"The chart renders no Kubernetes objects."}}
	}
	if err := e.checkObjects(env, c, objs); err != nil {
		return Result{}, err
	}
	return Result{Exercise: e, Objects: len(objs)}, nil
}
