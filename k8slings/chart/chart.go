// Package chart decides what `helm template` may be asked to do for a chart
// exercise. Nothing here runs a program: the arguments are built from the
// options of an exercise's check.yaml (never from anything a learner types),
// and CheckArgs is the last look at the finished list before cluster.Helm runs
// it, the way cluster.CheckArgs is for kubectl.
//
// The rule is an allowlist. `helm template <name> <dir>` with --set,
// --set-string, --values and --namespace is all there is: no install, upgrade,
// repo, pull or dependency command, no kubeconfig, no server-side dry run, no
// remote or OCI chart, no post-renderer, no flag that reads a file (--set-file)
// or a plugin. A flag that nobody thought about is refused by default.
package chart

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
)

// HelmVersion is the Helm that the chart exercises are proven with. CI installs
// exactly this one (a checksum-verified download, see test.yml), the proofs
// assert on its output, and `k8slings doctor` warns when the installed Helm
// differs in major or minor version. Helm 3 renders the same charts the same
// way for everything the exercises use, but it is not what they are proven with.
const HelmVersion = "4.3.2"

// Options is what a check.yaml asks a render for.
type Options struct {
	// Release is the release name (.Release.Name); default "release".
	Release string `json:"release"`
	// Namespace is .Release.Namespace; default "default".
	Namespace string `json:"namespace"`
	// Set and SetString are key=value pairs, as --set and --set-string.
	Set       []string `json:"set"`
	SetString []string `json:"set_string"`
	// Values are files of the chart folder, as --values (later wins, as Helm does).
	Values []string `json:"values"`
}

var (
	nameRe = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,52}[a-z0-9])?$`)
	// keyRe is a --set key: dotted names, with list indexes, escaped dots and
	// the characters Helm allows in a key.
	keyRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.\[\]\\-]*=`)
)

// ErrRefused is wrapped by every refusal.
var ErrRefused = errors.New("helm arguments refused")

func refuse(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, a...))
}

// Args builds the arguments of `helm template` for the chart in dir.
func Args(dir string, o Options) ([]string, error) {
	if o.Release == "" {
		o.Release = "release"
	}
	if o.Namespace == "" {
		o.Namespace = "default"
	}
	args := []string{"template", o.Release, dir, "--namespace", o.Namespace}
	for _, s := range o.Set {
		args = append(args, "--set", s)
	}
	for _, s := range o.SetString {
		args = append(args, "--set-string", s)
	}
	for _, v := range o.Values {
		if err := CheckInside(v); err != nil {
			return nil, refuse("--values: %v", err)
		}
		args = append(args, "--values", dir+"/"+v)
	}
	if err := CheckArgs(args); err != nil {
		return nil, err
	}
	return args, nil
}

// CheckArgs is the last check of the arguments of every helm run. It accepts
// exactly what Args builds.
func CheckArgs(args []string) error {
	if len(args) < 3 || args[0] != "template" {
		return refuse("only `helm template <release> <chart folder>` is run, never %q", firstOr(args, ""))
	}
	if !nameRe.MatchString(args[1]) {
		return refuse("%q is not a release name", args[1])
	}
	if err := checkDir(args[2]); err != nil {
		return err
	}
	for i := 3; i < len(args); i += 2 {
		flag := args[i]
		if i+1 >= len(args) {
			return refuse("%s needs a value", flag)
		}
		value := args[i+1]
		switch flag {
		case "--namespace":
			if !nameRe.MatchString(value) {
				return refuse("%q is not a namespace name", value)
			}
		case "--set", "--set-string":
			if !keyRe.MatchString(value) {
				return refuse("%s takes key=value, not %q", flag, value)
			}
		case "--values":
			rest, inside := strings.CutPrefix(value, args[2]+"/")
			if !inside {
				return refuse("--values must name a file inside the chart folder, not %q", value)
			}
			if err := CheckInside(rest); err != nil {
				return refuse("--values: %v", err)
			}
		default:
			return refuse("the flag %q is not allowed (only --namespace, --set, --set-string and --values are)", flag)
		}
	}
	return nil
}

// checkDir refuses a chart that is not a plain folder: a URL, an OCI reference,
// a repository chart (repo/name), an archive, or anything that looks like a flag.
func checkDir(dir string) error {
	switch {
	case dir == "" || strings.HasPrefix(dir, "-"):
		return refuse("%q is not a chart folder", dir)
	case strings.Contains(dir, "://") || strings.HasPrefix(dir, "oci:"):
		return refuse("a remote or OCI chart (%q) is never rendered", dir)
	case strings.HasSuffix(dir, ".tgz"):
		return refuse("an archive (%q) is never rendered", dir)
	}
	return nil
}

// CheckInside says whether name is a relative path that stays inside the chart
// folder: no absolute path, no "..", no URL, no flag.
func CheckInside(name string) error {
	switch {
	case name == "" || strings.HasPrefix(name, "-"):
		return fmt.Errorf("%q is not a file of the chart", name)
	case strings.Contains(name, "://"):
		return fmt.Errorf("%q is a URL", name)
	case strings.Contains(name, `\`) || path.IsAbs(name) || len(name) > 1 && name[1] == ':':
		return fmt.Errorf("%q is not a relative path with forward slashes", name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." || part == "" || part == "." {
			return fmt.Errorf("%q leaves the chart folder", name)
		}
	}
	return nil
}

// Short turns what `helm template` said on stderr into what a learner needs: no
// "Error:" prefix and no path of the temporary folder the chart was copied to.
// It keeps the lines that say what is wrong, which are the same for Helm 3 and 4.
func Short(stderr, dir string) []string {
	var out []string
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(strings.ReplaceAll(line, dir, "chart"))
		line = strings.TrimPrefix(line, "Error: ")
		if line == "" || strings.HasPrefix(line, "Use --debug") || strings.HasPrefix(line, "helm.go:") {
			continue
		}
		out = append(out, line)
		if len(out) == 3 {
			break
		}
	}
	return out
}

func firstOr(args []string, def string) string {
	if len(args) == 0 {
		return def
	}
	return args[0]
}
