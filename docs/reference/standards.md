# Standards

A bundle is a [CNAB](https://cnab.io) bundle, and it is stored as OCI artifacts. So other tools can run the bundles that nemo builds, and nemo can run the bundles of other tools.

## CNAB

CNAB, the Cloud Native Application Bundle, describes a package with the installer of an application, and how a tool runs this installer.

| Specification | In nemo |
|---|---|
| [Bundle](https://github.com/cnabio/cnab-spec/blob/main/101-bundle-json.md) | nemo writes version 1.2 of `bundle.json`, and reads 1.0, 1.1 and 1.2. |
| [Invocation images](https://github.com/cnabio/cnab-spec/blob/main/102-invocation-image.md) | gill is the invocation image of the bundles that nemo builds. |
| [Bundle runtime](https://github.com/cnabio/cnab-spec/blob/main/103-bundle-runtime.md) | nemo runs the invocation image of any bundle, in a container or in a Job of Kubernetes. |
| [CNAB in OCI](https://github.com/cnabio/cnab-spec/blob/main/201-representing-CNAB-in-OCI.md) | How a bundle and its images are stored in a registry or in an OCI layout. |
| [Dependencies](https://github.com/cnabio/cnab-spec/blob/main/500-CNAB-dependencies.md) | A bundle requires others, with ranges of versions. |
| [Credential sets](https://github.com/cnabio/cnab-spec/blob/main/802-credential-sets.md) | The sources of a credential in a manifest: `env`, `path`, `command` and `value`. |
| [Status](https://github.com/cnabio/cnab-spec/blob/main/804-well-known-custom-actions.md) | The action `io.cnab.status`. The bundles that nemo builds have it, and `nemo status` runs that of the other bundles. |
| [Known extensions](https://github.com/cnabio/cnab-spec/blob/main/810-well-known-custom-extensions.md) | `io.cnab.docker` and `io.cnab.parameter-sources`. |

A parameter can also take an output of a dependency, with the source `dependencies.output`. CNAB does not define this source: it comes from Porter.

nemo does not write CNAB [claims](https://github.com/cnabio/cnab-spec/blob/main/400-claims.md). Its records have their own format.

nemo checks the extensions of a bundle against JSON schemas. Two come from the CNAB specification and one from Porter: see [their sources](../../pkg/cnab/schemas/README.md).

## OCI

`nemo bundle build -o docker://...` writes an OCI index, with the bundle, its images and its installer. A registry must accept OCI indexes to store it. `-o oci:...` writes the same index in an [OCI layout](https://github.com/opencontainers/image-spec/blob/main/image-layout.md), which is a folder.

## Bundles of other tools in nemo

nemo runs any CNAB bundle, such as those of [Porter](https://porter.sh). It is an installation like the others in the manifest:

```yaml
schemaVersion: 1
name: shop
installations:
  - name: search
    bundle:
      repository: registry.example.com/vendor/search
      version: v2.3.0
    parameters:
      region: eu-west
      settings:
        path: search-settings.toml
    credentials:
      - name: kubeconfig
        source:
          path: /home/shop/.kube/config
```

- Porter puts a `v` in front of the version in the tag. Write the version as the tag is.
- If the bundle wants a file as a parameter, such as `settings` here, the source `path` gives the content of the file.
- The bundle knows how to reach the place where it deploys: give it what it asks for, here a kubeconfig. `nemo bundle inspect` lists its parameters and its credentials.
- `target.orchestrator` is needed only if the bundle requires a Docker (`io.cnab.docker`), or if the stack also has bundles that nemo built. nemo then gives the installer access to this Docker.
- The state that a Porter bundle keeps between two runs is an output. nemo records it, and gives it back to the next run.
- nemo refuses a bundle that requires an extension that it does not know: `unsupported required extension`.

Dependencies and outputs work between all the bundles, whatever the tool that built them. An `override` works only with a bundle that nemo built.

### Status

nemo does not see the services of a bundle that it did not build. So `nemo status` runs the action `io.cnab.status` of the bundle, or else `status`, the one of Porter. It does not run an action that the bundle declares as modifying the installation.

- If the bundle writes its status in the format of CNAB, nemo shows its state: `Ready`, `Pending`, `Failed` or another word.
- If the bundle prints a text, nemo shows the text, and says that it cannot tell whether the stack is ready.

`nemo logs` does not show these services either.

### Custom actions

A bundle can have other actions, such as a backup. `nemo bundle inspect` lists them, and `nemo installation invoke` runs one:

```bash
nemo installation invoke search backup --param target=nightly
```

The action runs with the bundle and the parameters that are installed. `--param` changes a parameter for this run only. What the action prints goes to the standard output, then its outputs.

If the bundle says that the action modifies the installation, the run is recorded, and `nemo installation runs search` lists it. An action needs an installed bundle, unless the bundle says that it is stateless.

### Kubernetes

The installer of nemo, gill, deploys only with Compose and Swarm. To deploy on a Kubernetes cluster, use a bundle that has its own installer for it.

What runs the installers is another question. By default, they are containers on Docker. They can also be Jobs of a cluster, for every bundle:

```yaml
installer:
  driver: kubernetes
  kubernetes:
    namespace: nemo
```

- The cluster pulls the image of the installer, so the bundle must be in a registry.
- A bundle that needs a Docker reaches it from the cluster. This Docker must have a `tcp://` address with TLS.
- For a bundle that nemo did not build, the Job also needs the image of gill, which gives the installer its files. It is `ghcr.io/sntns/gill` with the version of nemo. Set `installer.kubernetes.gillImage` for a copy in your registry.

See [where the installer runs](../guides/targets.md#where-the-installer-runs).

## nemo bundles in other tools

A tool that runs a nemo bundle must:

- support the extension `io.cnab.docker`, which mounts the Docker socket in the installer;
- give the parameter `nemo-orchestrator`: `compose` or `swarm`.

With Porter:

```bash
nemo bundle copy oci:build/api.oci docker://registry.example.com/shop/api:v1.4.0
porter install api --namespace shop \
  --reference registry.example.com/shop/api:v1.4.0 \
  --param nemo-orchestrator=compose --allow-docker-host-access
```

- `--namespace` is the name of the stack, and `api` is the name of the installation.
- An override is the parameter `nemo-override`, and the volume types are the parameter `nemo-volume-types`: see [all the parameters](bundle-format.md#parameters).
- An uninstall keeps the volumes.

gill then does the same work, and prints text. What nemo does around it is missing: the stack and its order, the networks and the volumes that nemo creates for the stack, the images without a registry, `nemo status` and `nemo logs`.

## Running gill without nemo

gill is an ordinary container. You can run an action with a `bundle.json`, the Docker socket and some variables:

```bash
docker run --rm \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -v "$PWD/bundle.json:/cnab/bundle.json:ro" \
  -e CNAB_ACTION=install \
  -e CNAB_INSTALLATION_NAME=shop/api \
  -e NEMO_ORCHESTRATOR=compose \
  -e LOG_LEVEL=debug \
  ghcr.io/sntns/gill:VERSION
```

- `VERSION` is the version of the nemo that built the bundle.
- `CNAB_INSTALLATION_NAME` is the stack, then the installation.
- A parameter or a credential goes in the variable that the bundle declares: `LOG_LEVEL` for `log-level`.
- `CNAB_ACTION` is `install`, `upgrade`, `uninstall`, `validate` or `io.cnab.status`.
