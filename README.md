<p align="center">
  <img src="docs/assets/nemo.svg" alt="nemo" width="140">
</p>

<h1 align="center">nemo</h1>

<p align="center">
  <strong>Ship applications made of containers to any Docker host, as versioned packages.</strong><br>
  Compose on one machine, Swarm on many: from a laptop, a CI pipeline, or a site without a network.
</p>

<p align="center">
  <a href="https://github.com/sntns/nemo/actions/workflows/release.yml"><img src="https://github.com/sntns/nemo/actions/workflows/release.yml/badge.svg" alt="Release"></a>
  <a href="https://github.com/sntns/nemo/releases/latest"><img src="https://img.shields.io/github/v/release/sntns/nemo?sort=semver" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-blue" alt="License: Apache-2.0"></a>
  <a href="https://cnab.io"><img src="https://img.shields.io/badge/CNAB-1.2-ff7a1a" alt="CNAB 1.2"></a>
</p>

<p align="center">
  <a href="docs/getting-started.md">Getting started</a> ·
  <a href="docs/concepts.md">Concepts</a> ·
  <a href="docs/use-cases.md">Use cases</a> ·
  <a href="docs/README.md">Documentation</a> ·
  <a href="docs/reference/cli/nemo.md">CLI reference</a>
</p>

---

An application is often a dozen services, in several compose files. To deploy it, you build images, push them, copy files to servers, run `docker compose up` or `docker stack deploy` in the right order with the right secrets, and remember what runs where.

nemo does this for you. It makes a **bundle** of each compose file: a package with a version, the digests of its images, and the program that installs it. A **manifest** lists the bundles to deploy together, where, and with which settings. `nemo up` then installs what is missing, upgrades what changed, and uninstalls what you removed.

```console
$ nemo up --progress plain
...
23:40:47 plan: nginx: upgrade, parameter region: eu5 → eu6
23:40:47 plan: whoami: upgrade
23:40:47 nginx: upgrading
23:40:53 nginx: service web done: 1/1 running (5s)
23:40:53 nginx: upgraded (6s)
23:40:53 whoami: upgrading
23:40:53 whoami: unchanged
23:40:53 hello: up: 1 done, 1 unchanged (6s)
```

## Why nemo

- **You keep your compose files.** A bundle is a compose file with a few lines of metadata.
- **What you tested is what runs.** A bundle has a version, and the digest of each image.
- **You see the plan first.** `nemo up --dry-run` says what will change, and why. A service that did not change keeps running.
- **It runs where Docker runs.** Compose on one machine, or Swarm on many, through a local socket, `ssh://`, `tcp://` or a docker context.
- **You can do without a registry.** nemo can read the bundles from a disk, and load their images in the Docker of the target.
- **Secrets stay where they are.** nemo reads them from a file, a variable or a command when it needs them, and never writes them.
- **A team can share a stack.** The records of what is installed are a file, on your machine or in an S3 bucket, with a lock.
- **It follows a standard.** Bundles are [CNAB](https://cnab.io) bundles, stored in any OCI registry. nemo also deploys those of other tools, such as Porter.

## Install

**Homebrew** (macOS and Linux):

```bash
brew install sntns/tap/nemo
```

**Linux packages**, `deb`, `rpm` and `apk`, for amd64 and arm64:

```bash
gh release download -R sntns/nemo -p 'nemo_*_amd64.deb'
sudo apt install ./nemo_*_amd64.deb
```

**Binaries** for Linux, macOS and Windows, amd64 and arm64, are attached to every [release](https://github.com/sntns/nemo/releases/latest).

**Verify** what you downloaded, against its provenance or the signed checksums:

```bash
gh attestation verify nemo_*_linux_amd64.tar.gz -R sntns/nemo
cosign verify-blob checksums.txt --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github.com/sntns/nemo/.github/workflows/release.yml@' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

**From source**, with Go 1.27 or later:

```bash
go install github.com/sntns/nemo/cmd/nemo@latest
```

nemo talks to Docker through its API: the machine you run it on needs no Docker of its own when the target is remote, only the target runs Docker Engine. For shell completion, see `nemo completion --help`.

## A first deployment

The example [`hello`](examples/hello) has two bundles: `nginx`, a web page, and `whoami`, which needs it.

```bash
git clone https://github.com/sntns/nemo
cd nemo/examples/hello

nemo bundle build -f nginx/compose.yaml \
  --image nginx:1.27-alpine=docker://nginx:1.27-alpine -o oci:build/nginx.oci
nemo bundle build -f whoami/compose.yaml \
  --image traefik/whoami:v1.10=docker://traefik/whoami:v1.10 -o oci:build/whoami.oci

nemo stack import --yes stack.yaml
export HELLO_TOKEN=s3cret
nemo up
curl localhost:8080          # hello from nemo in eu5
```

Change a setting, look at the result, then remove everything:

```bash
nemo stack set --param region=eu6
nemo up
nemo status
nemo down --volumes --rmi all
```

[Getting started](docs/getting-started.md) explains each step.

## How it works

```mermaid
flowchart LR
    compose["compose file<br/>with x-nemo-bundle"] -- "nemo bundle build" --> bundle[("bundle<br/>in a registry or a folder")]
    bundle --> nemo["nemo up"]
    manifest["manifest<br/>target, parameters, credentials"] --> nemo
    nemo -- "runs on the target" --> gill["gill<br/>the installer in the bundle"]
    gill -- "Compose or Swarm" --> app["services, networks, volumes"]
    nemo -- "writes" --> records[("records")]
```

nemo has no server and no agent. The target only needs Docker: the installer is in the bundle, and its container is removed when it has finished. [How it works](docs/how-it-works.md) has the details.

## Terraform and OpenTofu

The [nemo provider](https://github.com/sntns/terraform-provider-nemo) deploys a stack from Terraform or OpenTofu. Its versions up to 0.7 have the engine and the manifest of nemo 0.21, and use bundles built with it.

## Coming from nemo 0.21

nemo 0.22 is a rewrite, and it does not read what 0.21 wrote. Take the stacks down with 0.21, install 0.22, build the bundles again, and change the manifests. The volumes stay, and the new installations use them. [Managing stacks](docs/guides/stacks.md#coming-from-nemo-021) lists the changes.

## Documentation

| Page | What it is for |
|---|---|
| [Getting started](docs/getting-started.md) | Deploy a first stack on your machine |
| [Concepts](docs/concepts.md) | The words: bundle, target, stack, installation, records |
| [How it works](docs/how-it-works.md) | What happens in a build, an `up` and a `down` |
| [Writing bundles](docs/guides/bundles.md) | From a compose file to a bundle |
| [Managing stacks](docs/guides/stacks.md) | Manifests, parameters, credentials, `up` and `down` |
| [Targets](docs/guides/targets.md) | Compose, Swarm or Kubernetes, near or far, with or without a registry |
| [Continuous delivery](docs/guides/ci.md) | Build and deploy from a pipeline |
| [Offline sites](docs/guides/offline.md) | Deploy without a network |
| [Troubleshooting](docs/troubleshooting.md) | The common errors, and what to do |
| [Reference](docs/README.md#reference) | Every command, field, variable and file |
| [Use cases](docs/use-cases.md) and [comparison](docs/comparison.md) | When to use nemo, and when not to |

## Contributing

Bug reports, ideas and pull requests are welcome: read [CONTRIBUTING.md](CONTRIBUTING.md). Please report security issues privately, as described in [SECURITY.md](SECURITY.md). Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md).

## License

nemo is licensed under the [Apache License 2.0](LICENSE). Copyright 2026 Sentiens SAS.

nemo is made and maintained by [Sentiens](https://www.sentiens.fr) ([LinkedIn](https://www.linkedin.com/company/sntns)), by [@ttnlmn](https://github.com/ttnlmn).

The nemo logo is derived from the Go gopher, designed by [Renée French](https://reneefrench.blogspot.com/) and licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). See [docs/assets](docs/assets/README.md).
