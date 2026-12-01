package exercises_test

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/cleonte/k8slings"
	"github.com/cleonte/k8slings/k8slings/chart"
	"github.com/cleonte/k8slings/k8slings/cluster"
	"github.com/cleonte/k8slings/k8slings/exercises"
	"github.com/cleonte/k8slings/k8slings/schema"
)

// fakeRenderer answers a render with a fixed result.
type fakeRenderer struct {
	res  cluster.HelmResult
	err  error
	seen chart.Options
}

func (f *fakeRenderer) Has() bool { return true }

func (f *fakeRenderer) Template(_ context.Context, _ map[string][]byte, o chart.Options) (cluster.HelmResult, error) {
	f.seen = o
	return f.res, f.err
}

func chartExercise(t *testing.T) exercises.Exercise {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("chart exercises run on Linux and macOS only for now: Env.Availability says there is no helm there, whatever the renderer is")
	}
	for _, ex := range load(t) {
		if ex.Mode == exercises.ModeChart {
			return ex
		}
	}
	t.Skip("no chart exercise yet")
	return exercises.Exercise{}
}

func TestChartRenderFailuresAreTheFailureAndKeepTheTemporaryFolderOut(t *testing.T) {
	ex := chartExercise(t)
	f := &fakeRenderer{
		res: cluster.HelmResult{Dir: "/tmp/k8slings-helm-42/chart", Stderr: "Error: template: web/templates/x.yaml:3:5: bad /tmp/k8slings-helm-42/chart/templates\n"},
		err: errors.New("exit status 1"),
	}
	env := &exercises.Env{Embedded: k8slings.FS, Validator: schema.New(k8slings.Schemas), Helm: f}
	_, err := ex.RunChart(context.Background(), env, nil)
	var failed *exercises.FailedError
	if !errors.As(err, &failed) || len(failed.Lines) != 1 {
		t.Fatalf("got %v", err)
	}
	if !strings.HasPrefix(failed.Lines[0], "The chart does not render: template: web/templates/x.yaml:3:5") || strings.Contains(failed.Lines[0], "/tmp") {
		t.Fatalf("got %q", failed.Lines[0])
	}
}

func TestChartRenderLimitsAreFailures(t *testing.T) {
	ex := chartExercise(t)
	for _, tc := range []struct {
		res  cluster.HelmResult
		want string
	}{
		{cluster.HelmResult{TimedOut: true}, "took too long"},
		{cluster.HelmResult{Truncated: true, Stdout: "kind: A"}, "far more"},
		{cluster.HelmResult{Stdout: "# Source: x\n"}, "renders no Kubernetes objects"},
	} {
		env := &exercises.Env{Embedded: k8slings.FS, Validator: schema.New(k8slings.Schemas), Helm: &fakeRenderer{res: tc.res}}
		_, err := ex.RunChart(context.Background(), env, nil)
		var failed *exercises.FailedError
		if !errors.As(err, &failed) || !strings.Contains(failed.Lines[0], tc.want) {
			t.Errorf("%+v: got %v", tc.res, err)
		}
	}
}

func TestChartRunAsksForTheOptionsOfItsCheck(t *testing.T) {
	ex := chartExercise(t)
	f := &fakeRenderer{res: cluster.HelmResult{Stdout: "kind: ConfigMap\n"}}
	env := &exercises.Env{Embedded: k8slings.FS, Validator: schema.New(k8slings.Schemas), Helm: f}
	_, _ = ex.RunChart(context.Background(), env, nil)
	if f.seen.Release != "web" {
		t.Fatalf("rendered with %+v", f.seen)
	}
}

func TestParseInfoChartNeedsAnEditFileInsideItsFolder(t *testing.T) {
	entry := func(mode, extra string) string {
		return "[[exercises]]\nname = \"c1\"\npath = \"exercises/helm/c1\"\ntopic = \"helm\"\nmode = \"" + mode + "\"\nhint = \"h\"\n" + extra
	}
	for _, tc := range []struct {
		info string
		ok   bool
	}{
		{entry("chart", "edit = \"values.yaml\"\n"), true},
		{entry("chart", "edit = \"templates/deployment.yaml\"\n"), true},
		{entry("chart", ""), false},
		{entry("chart", "edit = \"../values.yaml\"\n"), false},
		{entry("chart", "edit = \"/etc/passwd\"\n"), false},
		{entry("manifest", "edit = \"values.yaml\"\n"), false},
	} {
		_, err := exercises.ParseInfo([]byte(tc.info))
		if (err == nil) != tc.ok {
			t.Errorf("%q: err = %v, want ok = %v", tc.info, err, tc.ok)
		}
	}
}

func TestChartExerciseAvailabilityAndSource(t *testing.T) {
	ex := exercises.Exercise{Name: "c1", Path: "exercises/helm/c1", Mode: exercises.ModeChart, Edit: "templates/a.yaml"}
	if ex.Source() != "exercises/helm/c1/templates/a.yaml" || ex.SolutionPath() != "solutions/helm/c1/templates/a.yaml" {
		t.Fatalf("%s %s", ex.Source(), ex.SolutionPath())
	}
	if !strings.Contains(ex.SkipReason(exercises.Availability{Cluster: true, Nodes: 3}), "helm") {
		t.Fatal("a chart exercise needs helm, not a cluster")
	}
	if ex.SkipReason(exercises.Availability{Helm: true}) != "" {
		t.Fatal("a chart exercise needs no cluster")
	}
}
