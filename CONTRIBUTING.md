# Contributing to nemo

Thanks for considering a contribution. This page is for people working on nemo itself: how the code is laid out, how to build and test it, and how releases are made. To use nemo, read the [documentation](docs/README.md).

## Before you start

For anything beyond a small fix (a new command, a new compose setting gill should honour, a change to the bundle format or to the manifest), please open an issue first to discuss the approach. It avoids spending effort on a pull request that goes a direction the maintainers wouldn't take.

## Layout

nemo is one Go module with two programs: `nemo`, the command line, and `gill`, the installer in the image of every bundle that nemo builds.

| Path | What it is |
|---|---|
| `cmd/nemo` | The entry point of the command line, and its tests, which run whole commands. |
| `cmd/gill` | The entry point of the installer, and its tests, which run it on a Docker. |
| `cli/command` | The commands, one file each: they read the flags, call `pkg/engine`, and print the result. |
| `pkg/engine` | nemo as a library: `Up`, `Down`, `GetStatus`... The command line and the Terraform provider call it. |
| `pkg/manifest`, `pkg/plan`, `pkg/records` | The documents of nemo: what a stack must be, what a command will do, and what each run did. |
| `pkg/cnab`, `pkg/bundle` | The `bundle.json` of any CNAB bundle, and where bundles are read and written: a registry, an OCI layout, a file. |
| `pkg/target`, `pkg/orchestrator` | The target, and what nemo does there itself: its networks, its volumes, its images, with Compose, Swarm or Kubernetes. |
| `pkg/driver` | How an installer runs: as a container, or as a job of a cluster. |
| `pkg/source` | Where the values of a manifest come from: a variable, a file, a command. |
| `pkg/plugin`, `pkg/builtins` | How these parts are opened by their names, and the list of those of nemo. |
| `pkg/contract`, `pkg/labels` | What nemo and gill must agree on. |
| `pkg/installer` | gill: it loads the compose project, checks it, and deploys it with `pkg/installer/compose` or `pkg/installer/swarm`. |
| `pkg/docker`, `pkg/errdefs`, `pkg/event`, `pkg/status` | The Docker client, the kinds of error, the events of the progress, and the status of a bundle. |
| `internal/` | The phases of a command: `load`, `planinput`, `planner`, `apply`, `recovery`, `statuses`, and what they share. |
| `build/gill` | The Dockerfile of gill. |
| `test/smoke`, `test/e2e` | The tests of the program as it is built: without a Docker on each system, and with gill on a Docker. |
| `docs/` | The user documentation. `docs/reference/cli` is generated. |
| `examples/` | Stacks and bundles to try nemo with. |

A few rules that the code follows. The linter checks the first two, with the rules `depguard` of `.golangci.yml`:

- The packages of the documents call neither Docker nor Kubernetes, and `internal/planner` makes a plan without any access to a target.
- The command line only calls `pkg/engine`. An orchestrator, a driver or a source is known by its name, in `pkg/builtins`.
- The code that works emits events and never prints. The command line shows them.
- gill keeps nothing, and knows neither the stack's other installations nor the records.
- Nothing secret is written to disk or printed: a credential is recorded by its source.

## Building and testing

You need Go (the version in `go.mod`), Docker for gill's image, and [golangci-lint](https://golangci-lint.run) v2.

```bash
make lint          # golangci-lint
make test          # the tests that need no Docker
make integration   # those that start their own Dockers, on the Docker of this machine
make e2e           # nemo and gill as a person runs them, on such a Docker
make build         # bin/nemo
make gill          # gill's image in the local Docker, as gill:dev
make gill-oci      # gill as an OCI layout, bin/gill.oci
make reference     # regenerate docs/reference/cli after changing a command or a flag
```

A nemo built from a checkout has no released gill to put in the bundles it builds. Point it to the one you built:

```bash
make gill-oci
export NEMO_INSTALLER=oci:$PWD/bin/gill.oci
```

To try a change end to end, build and deploy the [examples](examples/README.md) on your local Docker.

`main` takes changes through pull requests only. CI runs on every pull request, on `main` and once a week, in three stages, each once the previous one passed:

1. the static checks, side by side: Lint, Reference (`docs/reference/cli` up to date), Vulnerabilities (`govulncheck`) and Workflows (`zizmor`);
2. the tests, side by side: Unit tests, on Linux, macOS and Windows, Integration tests and End-to-end tests, on real Dockers;
3. what a release publishes, side by side: Binaries, a GoReleaser snapshot of every platform and package; and Image, gill's, built by Docker's reusable workflow, [docker/github-builder](https://github.com/docker/github-builder), one platform per runner, then assembled.

The `CI` check sums them up, and a pull request can't be merged until it passes. The label `ci/validate-only` keeps a pull request to the static checks, for a change to the docs or the workflows alone. CodeQL analyses every pull request too. The workflows pin each action by its commit, and Dependabot proposes their updates.

## Commit messages

Commits follow [Conventional Commits](https://www.conventionalcommits.org): `feat(...)`, `fix(...)`, `docs(...)`, `refactor(...)`, `test(...)`, `ci(...)`, `chore(...)`, with a summary line in the imperative and a body that explains why. `feat` and `fix` appear in the changelog and decide the next version, so use them for changes users see.

## Releases

Releases are made by [release-please](https://github.com/googleapis/release-please): it keeps a release pull request up to date with the changes merged on `main`. Merging it tags the version, creates the GitHub release with its changelog, and then:

- [GoReleaser](https://goreleaser.com) builds `nemo` for Linux, macOS and Windows on amd64 and arm64, and attaches to the release the archives, the `deb`, `rpm` and `apk` packages, an SPDX SBOM of each archive, and the checksums signed by Sigstore, keyless. It updates the formula in [sntns/homebrew-tap](https://github.com/sntns/homebrew-tap);
- gill's image is built by docker/github-builder, as in CI, for linux/amd64 and linux/arm64, and pushed to `ghcr.io/sntns/gill` with the same version, its SBOM and its provenance signed by Sigstore;
- every artifact gets a provenance attestation from GitHub.

A released `nemo` builds bundles with the gill of its own version, so both are always published together.

The release workflow needs two secrets:

- `RELEASE_TOKEN`, a token that can push to this repository and open pull requests in it. release-please opens the release pull request with it, so that the pull request runs the CI and can be merged: GitHub runs no workflow for what the Actions' own token creates.
- `HOMEBREW_TAP_TOKEN`, a token that can push to `sntns/homebrew-tap`.

## Submitting a pull request

1. Fork the repository and create a branch off `main`.
2. Keep the change focused: unrelated cleanup belongs in its own pull request.
3. Make sure `make lint test` passes, and run `make reference` if a command changed.
4. Update the documentation in `docs/` when users see the change.
5. Open the pull request against `main` and fill in the template.

By submitting a contribution, you agree it is licensed under the [Apache License 2.0](LICENSE), the license of this project.
