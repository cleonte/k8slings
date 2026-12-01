package cluster

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/cleonte/k8slings/k8slings/chart"
)

// Limits of a render, the same ones a query has.
const (
	// HelmTimeout is how long `helm template` may run.
	HelmTimeout = QueryTimeout
	// HelmMaxOutput is how much of its output is kept.
	HelmMaxOutput = QueryMaxOutput
)

// ErrNoHelm is returned when helm is not installed.
var ErrNoHelm = errors.New("helm is not installed")

// Helm renders charts with the helm binary. It is here, next to kubectl, because
// this package is where programs run (exec.go): a unit test fails if any other
// file names the program. Nothing it runs needs a cluster, and nothing it runs can
// reach one: the environment has no KUBECONFIG, the arguments are only ever
// what chart.CheckArgs accepts (`helm template`, never install or upgrade), and
// Helm's own folders and plugins are empty and private to the run.
type Helm struct {
	Runner Runner
}

// Has reports whether helm is on the PATH.
func (h Helm) Has() bool { return h.Runner != nil && h.Runner.Has("helm") }

// HelmResult is what a render printed.
type HelmResult struct {
	Stdout, Stderr string
	// Dir is the temporary folder the chart was rendered from, which error
	// messages mention, so that they can be shortened.
	Dir       string
	Truncated bool
	TimedOut  bool
}

// Template renders the chart made of files (names relative to the chart folder,
// with forward slashes) and returns what `helm template` printed. The files are
// copied to a temporary folder, so that neither the learner's folder nor the
// chart in the binary is ever the working folder of the program.
func (h Helm) Template(ctx context.Context, files map[string][]byte, o chart.Options) (HelmResult, error) {
	if !h.Has() {
		return HelmResult{}, ErrNoHelm
	}
	root, err := os.MkdirTemp("", "k8slings-helm-")
	if err != nil {
		return HelmResult{}, err
	}
	defer func() { _ = os.RemoveAll(root) }()
	dir := filepath.Join(root, "chart")

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := chart.CheckInside(name); err != nil {
			return HelmResult{}, fmt.Errorf("chart file: %w", err)
		}
		target := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return HelmResult{}, err
		}
		if err := os.WriteFile(target, files[name], 0o644); err != nil {
			return HelmResult{}, err
		}
	}
	args, err := chart.Args(dir, o)
	if err != nil {
		return HelmResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, HelmTimeout)
	defer cancel()
	stdout, stderr := &capWriter{max: HelmMaxOutput}, &capWriter{max: HelmMaxOutput}
	err = h.Runner.Run(ctx, Cmd{Name: "helm", Args: args, Env: helmEnv(root), Stdout: stdout, Stderr: stderr})
	res := HelmResult{Stdout: stdout.buf.String(), Stderr: stderr.buf.String(), Dir: dir, Truncated: stdout.truncated}
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		res.TimedOut = true
	}
	return res, err
}

// Version is the version of the installed helm, such as "4.3.2": the same
// question for every run, so its arguments are fixed here.
func (h Helm) Version(ctx context.Context) (string, error) {
	if !h.Has() {
		return "", ErrNoHelm
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := output(ctx, h.Runner, helmEnv(os.TempDir()), "helm", "version", "--template", "{{.Version}}")
	if err != nil {
		return "", fmt.Errorf("helm version: %w", err)
	}
	return strings.TrimPrefix(strings.TrimSpace(out), "v"), nil
}

// helmEnv is the whole environment of a helm run: no KUBECONFIG, no proxy
// settings, no HELM_* of the user, and Helm's cache, configuration, data and
// plugins in the private folder of the run. PATH is empty, so that nothing
// Helm starts can be found.
func helmEnv(root string) []string {
	home := filepath.Join(root, "home")
	return []string{
		"HOME=" + home,
		"TMPDIR=" + root,
		"PATH=",
		"HELM_CACHE_HOME=" + filepath.Join(home, "cache"),
		"HELM_CONFIG_HOME=" + filepath.Join(home, "config"),
		"HELM_DATA_HOME=" + filepath.Join(home, "data"),
		"HELM_PLUGINS=" + filepath.Join(home, "plugins"),
		"HELM_NO_PLUGINS=1",
		"HELM_DEBUG=false",
	}
}
