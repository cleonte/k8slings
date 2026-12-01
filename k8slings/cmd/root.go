// Package cmd holds the cobra commands of k8slings.
package cmd

import (
	"context"
	"os"
	"os/signal"

	"github.com/cleonte/k8slings"
	"github.com/cleonte/k8slings/k8slings/cluster"
	"github.com/cleonte/k8slings/k8slings/exercises"
	"github.com/cleonte/k8slings/k8slings/schema"
	"github.com/spf13/cobra"
)

const infoFile = "info.toml"

// newEnv is what running exercises needs. The cluster is there for cluster
// exercises; without a cluster they are skipped, never failed.
func newEnv() *exercises.Env {
	env := &exercises.Env{Embedded: k8slings.FS, Solutions: k8slings.Solutions, Validator: schema.New(k8slings.Schemas), Helm: cluster.Helm{Runner: cluster.ExecRunner{}}}
	if cl, err := defaultCluster(); err == nil {
		env.Kube = cl
	}
	return env
}

// NewRootCmd builds the k8slings command with all its subcommands.
func NewRootCmd(version string) *cobra.Command {
	rootCmd := &cobra.Command{
		Use:           "k8slings",
		Short:         "Learn Kubernetes through small broken exercises",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       version,
	}

	rootCmd.AddCommand(ClusterCmd())
	rootCmd.AddCommand(DoctorCmd(infoFile, k8slings.Schemas))
	rootCmd.AddCommand(HintCmd(infoFile))
	rootCmd.AddCommand(InitCmd(k8slings.FS))
	rootCmd.AddCommand(KubectlCmd())
	rootCmd.AddCommand(ListCmd(infoFile))
	rootCmd.AddCommand(ResetCmd(k8slings.FS, "."))
	rootCmd.AddCommand(RunCmd(infoFile))
	rootCmd.AddCommand(SolutionCmd(infoFile, k8slings.Solutions))
	rootCmd.AddCommand(UpdateCmd(k8slings.FS, "."))
	rootCmd.AddCommand(VerifyCmd(infoFile))
	rootCmd.AddCommand(WatchCmd(infoFile))

	return rootCmd
}

// Execute runs the root command and exits with a non-zero status on error.
func Execute(version string) {
	// Ctrl-C stops a cluster exercise that is still waiting for the cluster.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := NewRootCmd(version).ExecuteContext(ctx)
	stop()
	if err != nil {
		os.Exit(1)
	}
}
