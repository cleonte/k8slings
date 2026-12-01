package chart

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestArgsBuildsOnlyHelmTemplate(t *testing.T) {
	got, err := Args("/tmp/x/chart", Options{
		Release: "web", Namespace: "apps",
		Set: []string{"replicaCount=5", "image.tag=1.27"}, SetString: []string{"label=007"}, Values: []string{"values-prod.yaml"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "template web /tmp/x/chart --namespace apps --set replicaCount=5 --set image.tag=1.27 --set-string label=007 --values /tmp/x/chart/values-prod.yaml"
	if strings.Join(got, " ") != want {
		t.Fatalf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
}

func TestArgsDefaults(t *testing.T) {
	got, err := Args("chart", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, " ") != "template release chart --namespace default" {
		t.Fatalf("got %v", got)
	}
}

func TestOptionsAreRefusedWhenTheyLeadOutOfTheChart(t *testing.T) {
	for _, o := range []Options{
		{Values: []string{"../values.yaml"}},
		{Values: []string{"/etc/passwd"}},
		{Values: []string{"https://example.com/values.yaml"}},
		{Values: []string{"-f"}},
		{Values: []string{"a//b.yaml"}},
		{Values: []string{`a\b.yaml`}},
		{Release: "Not A Name"},
		{Namespace: "ns; rm -rf /"},
		{Set: []string{"no equals sign"}},
		{Set: []string{"=value"}},
		{SetString: []string{"--set-file=x"}},
	} {
		if _, err := Args("chart", o); !errors.Is(err, ErrRefused) {
			t.Errorf("%+v: want a refusal, got %v", o, err)
		}
	}
}

func TestCheckArgsAllowsNothingElse(t *testing.T) {
	refused := [][]string{
		nil,
		{"template"},
		{"install", "web", "chart"},
		{"upgrade", "web", "chart"},
		{"repo", "add", "x", "https://example.com"},
		{"pull", "oci://example.com/chart"},
		{"dependency", "update", "chart"},
		{"plugin", "install", "https://example.com"},
		{"template", "web", "oci://registry.example.com/chart"},
		{"template", "web", "https://example.com/chart.tgz"},
		{"template", "web", "chart.tgz"},
		{"template", "web", "-n"},
		{"template", "web", "chart", "--kubeconfig", "x"},
		{"template", "web", "chart", "--kube-context", "x"},
		{"template", "web", "chart", "--validate"},
		{"template", "web", "chart", "--dry-run=server"},
		{"template", "web", "chart", "--post-renderer", "x"},
		{"template", "web", "chart", "--set-file", "a=/etc/passwd"},
		{"template", "web", "chart", "--set-json", "a={}"},
		{"template", "web", "chart", "--repo", "https://example.com"},
		{"template", "web", "chart", "--output-dir", "/tmp"},
		{"template", "web", "chart", "--debug", "x"},
		{"template", "web", "chart", "--namespace"},
		{"template", "web", "chart", "--values", "/etc/passwd"},
		{"template", "web", "chart", "--values", "chart/../../etc/passwd"},
	}
	for _, args := range refused {
		if err := CheckArgs(args); !errors.Is(err, ErrRefused) {
			t.Errorf("%v: want a refusal, got %v", args, err)
		}
	}
}

func TestShortKeepsTheLinesThatSayWhatIsWrong(t *testing.T) {
	stderr := "Error: YAML parse error on chart/templates/deployment.yaml: error converting YAML to JSON: yaml: line 25: did not find expected '-' indicator\n\nUse --debug flag to render out invalid YAML\n"
	got := Short(stderr, "/tmp/k8slings-helm-1/chart")
	if len(got) != 1 || !strings.HasPrefix(got[0], "YAML parse error on chart/templates/deployment.yaml") || strings.Contains(got[0], "Error:") {
		t.Fatalf("got %q", got)
	}
	got = Short("Error: template: web/templates/x.yaml:3:5: executing \"web/templates/x.yaml\" at <.Values.a.b>: nil pointer evaluating interface {}.b\n", "/tmp/k8slings-helm-9/chart")
	if len(got) != 1 || strings.Contains(got[0], "/tmp") {
		t.Fatalf("got %q", got)
	}
	if got := Short("/tmp/k8slings-helm-9/chart is bad", "/tmp/k8slings-helm-9/chart"); got[0] != "chart is bad" {
		t.Fatalf("the temporary folder must not show: %q", got)
	}
}

// CI installs one Helm, by version and checksum, in test.yml. This keeps that
// step equal to the constant the proofs and doctor use.
func TestWorkflowInstallsThePinnedHelm(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "test.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `HELM_VERSION: "`+HelmVersion+`"`) {
		t.Errorf("test.yml does not install helm %s (chart.HelmVersion): change both together, with the new checksum", HelmVersion)
	}
	if !regexp.MustCompile(`HELM_SHA256: [0-9a-f]{64}\r?\n`).Match(data) {
		t.Error("test.yml must verify the download against a SHA-256")
	}
	if !strings.Contains(string(data), "K8SLINGS_REQUIRE_HELM") {
		t.Error("test.yml must make a missing helm a failure (K8SLINGS_REQUIRE_HELM)")
	}
}
