package installation

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/command/completion"
	"github.com/sntns/nemo/cli/command/formatter"
	"github.com/sntns/nemo/cli/command/progress"
	"github.com/sntns/nemo/opts"
	"github.com/sntns/nemo/pkg/credentials"
	"github.com/sntns/nemo/pkg/nemo"
	"github.com/sntns/nemo/pkg/target"
)

type actionFunc func(*nemo.Nemo, context.Context, nemo.ActionRequest) (nemo.Run, error)

type actionOptions struct {
	request     nemo.ActionRequest
	parameters  []string
	credentials []string
	force       bool
	namespace   string
	kubeconfig  string
	volumes     string
}

func newInstallCommand(nemoCli command.Cli) *cobra.Command {
	return newActionCommand(nemoCli, "install", "Install a bundle", `  nemo installation install -f docker://registry.example.com/hello/nginx:1.0.0 --stack demo \
    --orchestrator compose --param region=eu5 --credential token=env:HELLO_TOKEN`, (*nemo.Nemo).Install)
}

func newUpgradeCommand(nemoCli command.Cli) *cobra.Command {
	return newActionCommand(nemoCli, "upgrade", "Upgrade an installation, to a new bundle or its own", `  nemo installation upgrade nginx --param region=eu6
  nemo installation upgrade -f nginx-1.1.0/bundle.json`, (*nemo.Nemo).Upgrade)
}

func newUninstallCommand(nemoCli command.Cli) *cobra.Command {
	return newActionCommand(nemoCli, "uninstall", "Uninstall an installation", `  nemo installation uninstall nginx`, (*nemo.Nemo).Uninstall)
}

// newActionCommand is the command of one action on one installation. What
// it leaves out comes from the installation, when nemo knows it. Its
// progress goes to stderr, and with --json, the record of the run to stdout.
func newActionCommand(nemoCli command.Cli, name, short, example string, call actionFunc) *cobra.Command {
	var options actionOptions
	cmd := &cobra.Command{
		Use:               name + " [INSTALLATION]",
		ValidArgsFunction: completion.Installations(nemoCli),
		Short:             short,
		Example:           example,
		Args:              cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				options.request.Name = args[0]
			}
			return runAction(cmd, nemoCli, call, options)
		},
	}
	flags := cmd.Flags()
	flags.Bool("json", false, "print the record of the run as JSON on stdout")
	flags.StringVarP(&options.request.BundleSource, "file", "f", "", "the bundle: a bundle.json, or where it was pushed, docker://REFERENCE or oci:PATH (default: the installation's)")
	flags.StringVar(&options.request.Target.Host, "host", "", "address of the target's Docker: unix://, tcp:// or ssh://user@host (default: the stack manifest's, else the installation's, else the environment's)")
	flags.StringVar(&options.request.Target.Context, "context", "", "docker context to reach the target with, instead of --host")
	flags.StringVar(&options.request.Target.Orchestrator, "orchestrator", "", "how the installer deploys the bundle on the target: compose or swarm (default: the stack manifest's, else the installation's)")
	flags.StringVar(&options.request.Target.Images, "images", "", "how the images reach the target: registry, which the target pulls from, or load, into its daemon with no registry (default: the stack manifest's, else the installation's, else registry)")
	flags.StringVar(&options.volumes, "volumes", "", "JSON file of the target's volume types, which make the volumes of a bundle with an x-nemo-volume type (default: the stack manifest's, else the installation's)")
	flags.StringVar(&options.request.Installer.Driver, "driver", "", "where the invocation image runs: docker, on the target; or kubernetes, as a Job in a cluster that reaches the target over tcp:// (default: the stack manifest's, else the installation's, else docker)")
	flags.StringVar(&options.namespace, "kubernetes-namespace", "", "namespace of the Job, with --driver kubernetes")
	flags.StringVar(&options.kubeconfig, "kubeconfig", "", "kubeconfig of the cluster, with --driver kubernetes (default: KUBECONFIG, ~/.kube/config, else the cluster nemo runs in)")
	flags.StringArrayVar(&options.parameters, "param", nil, "parameter value, NAME=VALUE, over the installation's (repeatable)")
	flags.BoolVar(&options.force, "force", false, "write a stack another tool manages, Terraform: its next run undoes it")
	flags.StringArrayVar(&options.credentials, "credential", nil, "credential source, NAME=KEY:VALUE with KEY a CNAB source, path, env, command or value, over the stack manifest's and the installation's (repeatable)")
	return cmd
}

func runAction(cmd *cobra.Command, nemoCli command.Cli, call actionFunc, options actionOptions) error {
	request := options.request
	var err error
	if request.Stack, err = nemoCli.StackName(""); err != nil {
		return err
	}
	if request.Parameters, err = opts.KeyValues("--param", options.parameters); err != nil {
		return err
	}
	sources, err := opts.KeyValues("--credential", options.credentials)
	if err != nil {
		return err
	}
	workingDirectory, err := os.Getwd()
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(sources)) {
		strategy, err := credentials.Parse(name, sources[name])
		if err != nil {
			return err
		}
		request.Credentials = append(request.Credentials, credentials.Absolute(strategy, workingDirectory))
	}
	if options.volumes != "" {
		data, err := os.ReadFile(options.volumes)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(data, &request.Target.Volumes); err != nil {
			return fmt.Errorf("--volumes %s: %w", options.volumes, err)
		}
	}
	if request.Installer.Driver == target.DriverKubernetes {
		request.Installer.Kubernetes = &target.Kubernetes{Namespace: options.namespace, Kubeconfig: options.kubeconfig}
	}
	api, err := nemoCli.API(nemo.Options{Force: options.force})
	if err != nil {
		return err
	}
	events, stop := progress.NewRenderer(nemoCli.Err(), request.Stack, false)
	request.Progress = events
	run, err := call(api, cmd.Context(), request)
	err = stop(err)
	if run.Revision == "" {
		return err
	}
	return formatter.Render(cmd, run, err)
}
