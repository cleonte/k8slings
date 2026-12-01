package cluster

import (
	"context"
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cleonte/k8slings/k8slings/chart"
)

func TestTemplateRunsHelmTemplateInAPrivateCopyWithACleanEnvironment(t *testing.T) {
	t.Setenv("KUBECONFIG", "/home/me/.kube/config")
	t.Setenv("HELM_KUBECONTEXT", "prod")
	var dir string
	r := &fakeRunner{handle: func(c Cmd) (string, error) {
		dir = c.Args[2]
		got, err := os.ReadFile(filepath.Join(dir, "templates", "a.yaml"))
		if err != nil || string(got) != "kind: A" {
			t.Errorf("the chart is not in the folder helm runs on: %q, %v", got, err)
		}
		return "---\nkind: A\n", nil
	}}
	h := Helm{Runner: r}
	res, err := h.Template(context.Background(), map[string][]byte{"Chart.yaml": []byte("name: x"), "templates/a.yaml": []byte("kind: A")}, chart.Options{Release: "web"})
	if err != nil || res.Stdout != "---\nkind: A\n" {
		t.Fatalf("%v %q", err, res.Stdout)
	}
	c := r.calls[0]
	if c.Name != "helm" || c.Args[0] != "template" || c.Args[1] != "web" {
		t.Fatalf("ran %s %v", c.Name, c.Args)
	}
	if err := chart.CheckArgs(c.Args); err != nil {
		t.Fatalf("what ran was not what CheckArgs allows: %v", err)
	}
	for _, e := range c.Env {
		if strings.HasPrefix(e, "KUBECONFIG=") || strings.HasPrefix(e, "HELM_KUBECONTEXT=") || strings.Contains(e, "/home/me") {
			t.Errorf("the environment leaks %q", e)
		}
	}
	if _, err := os.Stat(dir); err == nil {
		t.Errorf("the private copy %s was not removed", dir)
	}
	if res.Dir != dir {
		t.Errorf("the result names %s, helm ran on %s", res.Dir, dir)
	}
}

func TestTemplateRefusesFilesOutsideTheChart(t *testing.T) {
	r := &fakeRunner{handle: func(Cmd) (string, error) { return "", nil }}
	for _, name := range []string{"../x", "/etc/x", "a/../../x", `a\x`} {
		_, err := Helm{Runner: r}.Template(context.Background(), map[string][]byte{name: []byte("x")}, chart.Options{})
		if err == nil {
			t.Errorf("%q was written", name)
		}
	}
	if len(r.calls) != 0 {
		t.Fatalf("helm ran: %v", r.calls)
	}
}

func TestTemplateWithoutHelm(t *testing.T) {
	r := &fakeRunner{missing: map[string]bool{"helm": true}, handle: func(Cmd) (string, error) { return "", nil }}
	if _, err := (Helm{Runner: r}).Template(context.Background(), nil, chart.Options{}); !errors.Is(err, ErrNoHelm) {
		t.Fatalf("got %v", err)
	}
	if (Helm{Runner: r}).Has() || (Helm{}).Has() {
		t.Fatal("Has")
	}
}

func TestTemplateReportsWhatHelmSaidOnStderr(t *testing.T) {
	r := &fakeRunner{handle: func(c Cmd) (string, error) {
		_, _ = c.Stderr.Write([]byte("Error: bad template\n"))
		return "", errFake
	}}
	res, err := Helm{Runner: r}.Template(context.Background(), map[string][]byte{"Chart.yaml": []byte("x")}, chart.Options{})
	if err == nil || res.Stderr != "Error: bad template\n" {
		t.Fatalf("%v %q", err, res.Stderr)
	}
}

func TestVersionAsksHelmForItsVersionOnly(t *testing.T) {
	r := &fakeRunner{handle: func(Cmd) (string, error) { return "v4.3.2\n", nil }}
	v, err := Helm{Runner: r}.Version(context.Background())
	if err != nil || v != "4.3.2" {
		t.Fatalf("%q %v", v, err)
	}
	if got := strings.Join(r.calls[0].Args, " "); got != "version --template {{.Version}}" {
		t.Fatalf("ran helm %s", got)
	}
}

// helm may only be run from helm.go, the way kubectl is run from kubectl.go:
// that is where its arguments are checked and its environment is made clean.
// This test fails if another non-test file names the program or builds a Cmd
// for it.
func TestOnlyHelmGoRunsHelm(t *testing.T) {
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); name == ".git" || name == "bin" {
				return filepath.SkipDir
			}
			return nil
		}
		slash := filepath.ToSlash(path)
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || slash == "../../k8slings/cluster/helm.go" {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if _, err := parser.ParseFile(fset, path, src, parser.ImportsOnly); err != nil {
			return err
		}
		for _, bad := range []string{`Name: "helm"`, `"helm", "template"`, `exec.Command("helm"`, `exec.CommandContext(ctx, "helm"`} {
			if strings.Contains(string(src), bad) {
				t.Errorf("%s runs helm: only cluster/helm.go may", slash)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
