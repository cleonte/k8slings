package exercises_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"runtime"
	"strings"
	"testing"

	"github.com/cleonte/k8slings"
	"github.com/cleonte/k8slings/k8slings/chart"
	"github.com/cleonte/k8slings/k8slings/check"
	"github.com/cleonte/k8slings/k8slings/cluster"
	"github.com/cleonte/k8slings/k8slings/exercises"
	"github.com/cleonte/k8slings/k8slings/schema"
)

// A chart exercise is a Helm chart (Chart.yaml, values.yaml, templates/) that
// `helm template` renders without a cluster. The learner repairs any file of it;
// info.toml's `edit` names the one that carries the marker. Beside the solution,
// which is the files it changes laid out like the chart, solutions/ has
//
//	alternative-*/  other correct repairs, which must pass
//	shortcut-*/     ways to cheat, each with a rejected.txt (# rejected: "text")
//	                that the check must refuse with that text
//
// each one a folder of files put over the shipped chart.
func testChartExercise(t *testing.T, ex exercises.Exercise) {
	t.Helper()
	for _, f := range []string{"README.md", "Chart.yaml", exercises.CheckFile, ex.Edit} {
		if _, err := fs.Stat(k8slings.FS, path.Join(ex.Path, f)); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	if _, err := fs.Stat(k8slings.FS, path.Join(ex.Path, exercises.ExerciseFile)); err == nil {
		t.Errorf("a chart exercise has no %s: it has a chart", exercises.ExerciseFile)
	}
	chartYAML, _ := fs.ReadFile(k8slings.FS, path.Join(ex.Path, "Chart.yaml"))
	if strings.Contains(string(chartYAML), "dependencies:") {
		t.Errorf("%s: chart dependencies are not part of the exercises (nothing is ever downloaded)", ex.Name)
	}
	_ = fs.WalkDir(k8slings.FS, ex.Path, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, _ := fs.ReadFile(k8slings.FS, name)
		for _, bad := range []string{"lookup ", "getHostByName", ".Files.Get"} {
			if strings.Contains(string(data), bad) {
				t.Errorf("%s uses %q: a render must not depend on a cluster, the network or files outside the chart", name, bad)
			}
		}
		return nil
	})

	broken, err := fs.ReadFile(k8slings.FS, ex.Source())
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := strings.Cut(string(broken), "\n")
	if !markerRe.MatchString(first) {
		t.Errorf("the first line of %s must be the 'I AM NOT DONE' marker", ex.Source())
	}
	if !todoRe.Match(broken) {
		t.Errorf("%s needs a '# TODO:' comment at the fix site", ex.Source())
	}
	if namespaceRe.Match(broken) {
		t.Errorf("%s must not set metadata.namespace", ex.Source())
	}

	sol, err := fs.ReadFile(k8slings.Solutions, ex.SolutionPath())
	if err != nil {
		t.Fatalf("missing solution: %v", err)
	}
	if markerRe.Match(sol) || todoRe.Match(sol) {
		t.Errorf("the solution must not keep the marker or the TODO")
	}

	raw, err := fs.ReadFile(k8slings.FS, ex.CheckPath())
	if err != nil {
		t.Fatal(err)
	}
	c, err := check.Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	if c.Shipped == "" {
		t.Errorf("%s needs `shipped:` in its check.yaml: what the first problem of the unsolved exercise says", ex.Name)
	}
	if len(c.Objects) == 0 {
		t.Errorf("%s asserts nothing about what the chart renders", ex.Name)
	}
	dir := strings.TrimSuffix(ex.SolutionPath(), "/"+ex.Edit)
	if shortcuts := solutionFolders(t, dir, "shortcut-"); len(shortcuts) == 0 {
		t.Errorf("%s needs at least one shortcut-*/ folder: a way to cheat that the check must refuse", ex.Name)
	} else {
		for _, s := range shortcuts {
			data, err := fs.ReadFile(k8slings.Solutions, path.Join(dir, s, "rejected.txt"))
			if err != nil {
				t.Errorf("%s/%s needs a rejected.txt", dir, s)
				continue
			}
			first, _, _ := strings.Cut(string(data), "\n")
			if !rejectedRe.MatchString(first) {
				t.Errorf(`%s/%s/rejected.txt must start with: # rejected: "what the check says"`, dir, s)
			}
		}
	}
	if len(solutionFolders(t, dir, "alternative-")) == 0 {
		t.Errorf("%s needs at least one alternative-*/ folder: another way to repair it that must pass", ex.Name)
	}
}

// solutionFolders lists the folders of dir (in the solutions tree) whose name
// starts with prefix.
func solutionFolders(t *testing.T, dir, prefix string) []string {
	t.Helper()
	entries, err := fs.ReadDir(k8slings.Solutions, dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			out = append(out, e.Name())
		}
	}
	return out
}

// overlay reads the files below dir/sub (or dir itself, without the alternative
// and shortcut folders, when sub is empty) as chart files, named relative to
// that folder. rejected.txt is not a chart file.
func overlay(t *testing.T, dir, sub string) map[string][]byte {
	t.Helper()
	root := path.Join(dir, sub)
	files := map[string][]byte{}
	err := fs.WalkDir(k8slings.Solutions, root, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(name, root+"/")
		if d.IsDir() {
			if sub == "" && (strings.HasPrefix(rel, "alternative-") || strings.HasPrefix(rel, "shortcut-")) {
				return fs.SkipDir
			}
			return nil
		}
		if rel == "rejected.txt" {
			return nil
		}
		data, err := fs.ReadFile(k8slings.Solutions, name)
		if err != nil {
			return err
		}
		files[rel] = data
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// helmEnv is an Env that renders with the real helm, or skips the test when
// there is none. CI installs the pinned one and sets K8SLINGS_REQUIRE_HELM, so
// that a missing helm there is a failure and not a skipped proof.
func helmEnv(t *testing.T) *exercises.Env {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("chart exercises run on Linux and macOS only for now")
	}
	h := cluster.Helm{Runner: cluster.ExecRunner{}}
	if !h.Has() {
		if os.Getenv("K8SLINGS_REQUIRE_HELM") != "" {
			t.Fatal("helm is not installed, and K8SLINGS_REQUIRE_HELM says that CI must have it")
		}
		t.Skip("helm is not installed: the chart exercises are not proven")
	}
	if v, err := h.Version(context.Background()); err != nil || v != chart.HelmVersion {
		if os.Getenv("K8SLINGS_REQUIRE_HELM") != "" {
			t.Fatalf("the proofs are for helm %s, this is %q (%v)", chart.HelmVersion, v, err)
		}
		t.Logf("the proofs are for helm %s, this is %q: output may differ", chart.HelmVersion, v)
	}
	return &exercises.Env{Embedded: k8slings.FS, Validator: schema.New(k8slings.Schemas), Helm: h}
}

// TestChartSolutions proves every chart exercise with the real helm: as shipped
// it fails for the reason its `shipped:` line names, the solution and every
// alternative pass, and every shortcut is refused with the text it declares.
func TestChartSolutions(t *testing.T) {
	env := helmEnv(t)
	ctx := context.Background()
	for _, ex := range load(t) {
		if ex.Mode != exercises.ModeChart {
			continue
		}
		t.Run(ex.Name, func(t *testing.T) {
			raw, err := fs.ReadFile(k8slings.FS, ex.CheckPath())
			if err != nil {
				t.Fatal(err)
			}
			c, err := check.Load(raw)
			if err != nil {
				t.Fatal(err)
			}

			shipped, err := ex.ChartFilesWith(k8slings.FS, nil)
			if err != nil {
				t.Fatal(err)
			}
			_, err = ex.RunChart(ctx, env, shipped)
			var failed *exercises.FailedError
			if !errors.As(err, &failed) {
				t.Fatalf("the unsolved exercise must fail with a FailedError, got %v", err)
			}
			if !strings.Contains(failed.Lines[0], c.Shipped) {
				t.Fatalf("the unsolved exercise fails, but not for the reason it teaches:\n  got:  %s\n  want: ...%s...", failed.Lines[0], c.Shipped)
			}
			t.Logf("fails as intended: %s", failed.Lines[0])

			dir := strings.TrimSuffix(ex.SolutionPath(), "/"+ex.Edit)
			solved, err := ex.ChartFilesWith(k8slings.FS, overlay(t, dir, ""))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ex.RunChart(ctx, env, solved); err != nil {
				t.Fatalf("the solution must pass: %v", err)
			}

			for _, alt := range solutionFolders(t, dir, "alternative-") {
				t.Run(alt, func(t *testing.T) {
					files, err := ex.ChartFilesWith(k8slings.FS, overlay(t, dir, alt))
					if err != nil {
						t.Fatal(err)
					}
					// An alternative repairs the other file, so it is the shipped chart
					// plus its files, not plus the solution's.
					if _, err := ex.RunChart(ctx, env, files); err != nil {
						t.Fatalf("a correct alternative must pass: %v", err)
					}
				})
			}
			for _, sc := range solutionFolders(t, dir, "shortcut-") {
				t.Run(sc, func(t *testing.T) {
					data, err := fs.ReadFile(k8slings.Solutions, path.Join(dir, sc, "rejected.txt"))
					if err != nil {
						t.Fatal(err)
					}
					first, _, _ := strings.Cut(string(data), "\n")
					want := rejectedRe.FindStringSubmatch(first)[1]
					files, err := ex.ChartFilesWith(k8slings.FS, overlay(t, dir, sc))
					if err != nil {
						t.Fatal(err)
					}
					_, err = ex.RunChart(ctx, env, files)
					var refused *exercises.FailedError
					if !errors.As(err, &refused) || !strings.Contains(strings.Join(refused.Lines, "\n"), want) {
						t.Fatalf("the shortcut must be refused with %q, got %v", want, err)
					}
				})
			}
		})
	}
}

// Without helm a chart exercise is skipped, never failed, and says how to get it.
func TestChartExerciseWithoutHelmIsSkipped(t *testing.T) {
	for _, ex := range load(t) {
		if ex.Mode != exercises.ModeChart {
			continue
		}
		env := &exercises.Env{Embedded: k8slings.FS, Validator: schema.New(k8slings.Schemas)}
		_, err := ex.RunChart(context.Background(), env, nil)
		if !exercises.IsSkipped(err) || !strings.Contains(err.Error(), "helm") {
			t.Fatalf("%s: got %v", ex.Name, err)
		}
		if reason := ex.SkipReason(exercises.Availability{Cluster: true, Nodes: 3}); !strings.Contains(reason, "helm") {
			t.Fatalf("%s: SkipReason = %q", ex.Name, reason)
		}
		if reason := ex.SkipReason(exercises.Availability{Helm: true}); reason != "" {
			t.Fatalf("%s: with helm it runs, got %q", ex.Name, reason)
		}
		return
	}
}
