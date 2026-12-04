package bundle

import (
	"context"
	"errors"
	"os"
	"regexp"

	"github.com/spf13/cobra"

	"github.com/sntns/nemo/cli/command"
	"github.com/sntns/nemo/cli/version"
	"github.com/sntns/nemo/opts"
	"github.com/sntns/nemo/pkg/bundle"
)

type buildOptions struct {
	request bundle.BuildRequest
	images  []string
	output  string
}

func newBuildCommand(nemoCli command.Cli) *cobra.Command {
	var options buildOptions
	cmd := &cobra.Command{
		Use:   "build",
		Short: "Build a bundle from compose files with x-nemo-bundle",
		Example: `  nemo bundle build -f compose.yaml --image nginx:1.27-alpine=docker://nginx:1.27-alpine
  nemo bundle build -f compose.yaml --version 1.4.0 \
    --image shop-api:latest=oci:build/images/shop-api.oci \
    -o docker://registry.example.com/shop/api`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBuild(cmd.Context(), nemoCli, options)
		},
	}
	flags := cmd.Flags()
	flags.StringArrayVarP(&options.request.ComposeFiles, "file", "f", nil, "compose file, merged in order; one has x-nemo-bundle (repeatable)")
	flags.StringVar(&options.request.Version, "version", "", "version of the bundle, over x-nemo-bundle's")
	flags.StringArrayVar(&options.images, "image", nil, "where an image of the compose is built, NAME=docker://REFERENCE or NAME=oci:PATH (repeatable)")
	flags.StringVar(&options.request.Installer, "installer", defaultInstaller(), "the invocation image, gill: docker://REFERENCE or oci:PATH to carry it with the bundle, or an image name (NEMO_INSTALLER, else the gill of this nemo's version)")
	flags.StringVarP(&options.output, "output", "o", "bundle.json", "a bundle.json to write, or where to push the bundle and its images: docker://REFERENCE or oci:PATH")
	_ = cmd.MarkFlagRequired("file")
	return cmd
}

// runBuild builds a bundle.json from compose files with x-nemo-bundle.
func runBuild(ctx context.Context, _ command.Cli, options buildOptions) error {
	request := options.request
	var err error
	if request.Images, err = opts.KeyValues("--image", options.images); err != nil {
		return err
	}
	if request.Installer == "" {
		return errors.New("give the invocation image with --installer, or set NEMO_INSTALLER: a development build of nemo has no gill of its own")
	}
	built, err := bundle.Build(ctx, request)
	if err != nil {
		return err
	}
	destination, err := bundle.ParseLocation(options.output)
	if err != nil {
		return built.WriteFile(options.output, 0o644)
	}
	sources, err := request.Sources()
	if err != nil {
		return err
	}
	_, err = bundle.Push(ctx, built, sources, destination)
	return err
}

var release = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// defaultInstaller is NEMO_INSTALLER, else the gill of a released nemo's
// version: a development build has none of its own.
func defaultInstaller() string {
	if installer := os.Getenv("NEMO_INSTALLER"); installer != "" {
		return installer
	}
	if release.MatchString(version.Version()) {
		return "docker://ghcr.io/sntns/gill:" + version.Version()
	}
	return ""
}
