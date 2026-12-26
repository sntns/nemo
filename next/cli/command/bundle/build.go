package bundle

import (
	"context"
	"os"
	"regexp"
	"strings"

	"github.com/moby/sys/atomicwriter"
	"github.com/spf13/cobra"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

var releaseVersion = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

type buildOptions struct {
	files       []string
	version     string
	images      []string
	installer   string
	destination string
	printing    command.OutputOptions
}

func newBuildCommand(nemoCli *command.NemoCli) *cobra.Command {
	var opts buildOptions

	// A development build has no gill of its own.
	installer := os.Getenv("NEMO_INSTALLER")
	if installer == "" && releaseVersion.MatchString(nemoCli.Version()) {
		installer = "docker://ghcr.io/sntns/gill:" + nemoCli.Version()
	}

	cmd := &cobra.Command{
		Use:   "build",
		Short: "Build a bundle from compose files",
		Long: `Build a bundle from compose files, and print its address. One of the files must have x-nemo-bundle:

  x-nemo-bundle:
    name: api
    version: 1.4.0

The bundle has the digests of its images: --image says where nemo reads the image of each name
that the services use, docker://REFERENCE in a registry or oci:PATH in an OCI layout (a folder).`,
		Example: `  nemo bundle build -f compose.yaml --image nginx:1.27-alpine=docker://nginx:1.27-alpine
  nemo bundle build -f compose.yaml --version 1.4.0 \
    --image shop-api:latest=oci:build/images/shop-api.oci \
    -o docker://registry.example.com/shop/api`,
		Args: command.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			err := runBuild(cmd.Context(), nemoCli, opts)
			return opts.printing.HandleError(nemoCli, err)
		},
	}

	flags := cmd.Flags()
	flags.StringArrayVarP(&opts.files, "file", "f", nil, "a compose `FILE`; several files are merged in this order, and one must have x-nemo-bundle (repeatable)")
	flags.StringVar(&opts.version, "version", "", "the `VERSION` of the bundle; it overrides version in x-nemo-bundle")
	flags.StringArrayVar(&opts.images, "image", nil, "an image of the compose files, `NAME=ADDRESS`, where ADDRESS is docker://REFERENCE or oci:PATH (repeatable)")
	flags.StringVar(&opts.installer, "installer", installer, "the `ADDRESS` of the installer image (gill), which deploys the bundle on a target (default: NEMO_INSTALLER, or the gill of the same version as nemo)")
	flags.StringVarP(&opts.destination, "output", "o", "bundle.json", "the bundle.json to write, or the `DESTINATION` to push the bundle and its images to: docker://REPOSITORY[:TAG] or oci:PATH[:TAG]; the default TAG is the version of the bundle")
	opts.printing.AddFlags(flags)
	return cmd
}

// buildResult is the result of the command. Its address is the path of the bundle.json for a
// bundle that is not pushed.
type buildResult struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Address string `json:"address"`
}

func runBuild(ctx context.Context, nemoCli *command.NemoCli, opts buildOptions) error {
	if len(opts.files) == 0 {
		return errdefs.Errorf(errdefs.ErrInvalid, "a compose file is required: give each one with -f FILE")
	}
	if opts.installer == "" {
		return errdefs.Errorf(errdefs.ErrInvalid, "the address of the installer image (gill) is required: give it with --installer or NEMO_INSTALLER (only a release of nemo has a default)")
	}
	images := map[string]string{}
	for _, image := range opts.images {
		name, address, ok := strings.Cut(image, "=")
		if !ok || name == "" || address == "" {
			return errdefs.Errorf(errdefs.ErrInvalid, "invalid --image %s: expected NAME=docker://REFERENCE or NAME=oci:PATH", image)
		}
		images[name] = address
	}

	nemoEngine, err := nemoCli.NewEngine()
	if err != nil {
		return err
	}
	engineOptions := engine.BuildOptions{
		Events:         opts.printing.NewProgressPrinter(nemoCli),
		Files:          opts.files,
		Version:        opts.version,
		Images:         images,
		InstallerImage: opts.installer,
	}
	mustPush := command.IsRegistryReference(opts.destination) || command.IsOCILayout(opts.destination)
	if mustPush {
		engineOptions.Destination = opts.destination
	}

	bundle, err := nemoEngine.BuildBundle(ctx, engineOptions)
	if err != nil {
		return err
	}
	result := buildResult{
		Name:    bundle.Name,
		Version: bundle.Version,
		Address: bundle.Address,
	}
	if !mustPush {
		if err := atomicwriter.WriteFile(opts.destination, bundle.JSON, 0o644); err != nil {
			return err
		}
		result.Address = opts.destination
	}
	return opts.printing.PrintResult(nemoCli, result, result.Address+"\n")
}
