# Bundle format

This page lists what nemo reads in the compose files of a bundle, and what it writes in the bundle. To learn how to write a bundle, read [Writing bundles](../guides/bundles.md).

## `x-nemo-bundle`

A block at the top level of one of the compose files. An unknown key is an error.

| Key | Type | |
|---|---|---|
| `name` | string | **Required.** The name of the bundle. |
| `version` | string | The version of the bundle. **Required**, unless `--version` is given. `--version` wins. |
| `description` | string | A short description. |
| `license` | string | The license, such as `Apache-2.0`. |
| `keywords` | list of strings | |
| `maintainers` | list | Each one has `name`, `email` and `url`. |
| `dependencies.requires.<name>.bundle` | string | **Required.** The repository of a bundle that this one requires. |
| `dependencies.requires.<name>.version.ranges` | list of strings | The accepted versions. The version must be in one of the ranges. |
| `dependencies.requires.<name>.version.prereleases` | boolean | Accept a prerelease. Default: `false`. |
| `dependencies.sequence` | list of strings | An order of the dependencies, for other CNAB tools. nemo does not use it. |
| `outputs.<name>.value` | string | **Required**, but it can be `""`. It can use the variables of the compose files. |
| `outputs.<name>.description` | string | |
| `outputs.<name>.sensitive` | boolean | Hide the value in what nemo prints. |
| `parameters.<name>.source.dependency` | string | **Required.** The key in `dependencies.requires` of the bundle that gives the value. |
| `parameters.<name>.source.output` | string | **Required.** The output of this bundle. |

The name of an output has lowercase letters, digits and dashes. `status` is reserved.

## `x-nemo-volume`

A block in a volume of the compose files.

```yaml
volumes:
  data:
    x-nemo-volume:
      type: data
      options:
        - uid=999
```

| Key | Type | |
|---|---|---|
| `type` | string | **Required.** A volume type of the target. |
| `options` | list of strings | The target finds them in `{{.Options}}`. |

A volume with this block cannot have `driver`, `driver_opts` or `external`. nemo reads the block when it deploys the bundle, not when it builds it.

## From compose to CNAB

| In the compose files | In the bundle |
|---|---|
| `${VARIABLE}` | The parameter `variable`: a string, in lowercase, with `-` in place of `_`. |
| `${VARIABLE:-default}` | The same, with a default. A default that contains another variable is not in the parameter: the installer computes it. |
| `${VARIABLE:?message}` | The same, required. |
| `configs.<name>.environment` | A parameter. |
| `secrets.<name>.environment` | A credential, required to install and to upgrade. |
| `services.<name>.image` | An image, with its digest. |
| `file`, `env_file`, `label_file`, `include`, `extends.file` | Refused. |

A variable that starts with `NEMO_` is refused.

## What nemo adds to each bundle

A bundle is a CNAB 1.2 bundle. Its `bundle.json` also has what follows. You need it only to run the bundle with [another CNAB tool](standards.md#nemo-bundles-in-other-tools).

### Parameters

| Parameter | Environment variable | |
|---|---|---|
| `nemo-orchestrator` | `NEMO_ORCHESTRATOR` | **Required.** `compose` or `swarm`. |
| `nemo-networks` | `NEMO_NETWORKS` | The networks whose `name` or `external` is in the manifest, as a JSON object. |
| `nemo-volumes` | `NEMO_VOLUMES` | The volumes of the manifest, as a JSON object. |
| `nemo-volume-types` | `NEMO_VOLUME_TYPES` | The volume types of the target, as a JSON object. |
| `nemo-registry-auth` | `NEMO_REGISTRY_AUTH` | The logins to pull the images, as a JSON object by registry. Sensitive. Only to install and to upgrade. |
| `nemo-override` | `NEMO_OVERRIDE` | The override of the installation, a compose document in YAML. |
| `nemo-timeout` | `NEMO_TIMEOUT` | The maximum duration of an action, such as `90s`. Default: `5m`. |

nemo sets them itself, and refuses a manifest that gives one. Only `nemo-timeout` can be in a manifest.

### Credential

| Credential | Environment variable | |
|---|---|---|
| `nemo-credentials` | `NEMO_CREDENTIALS` | The secrets that only the override uses, as a JSON object by variable. nemo sets it. |

### Actions

| Action | |
|---|---|
| `io.cnab.status` | Writes the state of the services in the output `status`, in the format of CNAB. |
| `validate` | Checks that the orchestrator supports the bundle with these parameters. It does not need an installation, and changes nothing. |

`install`, `upgrade` and `uninstall` are the actions of CNAB. An uninstall keeps the volumes.

### Extensions

They are in the `custom` section of `bundle.json`.

| Extension | Required | Content |
|---|---|---|
| `io.cnab.docker` | yes | The installer needs the Docker of the target. |
| `io.cnab.parameter-sources` | yes, if it is there | The parameters that take an output of a dependency. |
| `io.cnab.dependencies` | no | The content of `dependencies`. |
| `io.nemo.compose` | no | The compose files, without `x-nemo-bundle`. |
| `io.nemo.outputs` | no | The value of each output, before the variables are replaced. |
| `io.nemo.contract` | no | The version of the contract between nemo and gill, now `2`. |

"Required" means that a CNAB tool that does not know the extension must refuse the bundle.

nemo refuses a bundle with another contract version, and a bundle built by nemo 0.21, which has none. Build the bundle again with your version of nemo.

## Where a bundle is stored

| Form | Content |
|---|---|
| `docker://REPOSITORY:TAG` | An OCI index in a registry, with the bundle, its images and gill. |
| `oci:PATH:TAG` | The same index, in an OCI layout (a folder). |
| A path, such as `bundle.json` | The bundle alone, without its images. |

A folder can have several bundles, each with its tag. The tag is then required to read one.

## Labels

These labels are on what is created on the target.

| Label | On | Value |
|---|---|---|
| `io.nemo.stack` | everything | The name of the stack. |
| `io.nemo.installation` | what an installer creates | The name of the installation. A network or a volume that nemo creates for the whole stack does not have it. |
| `io.nemo.bundle` | what an installer creates | The name of the bundle. |
| `io.nemo.orchestrator` | everything | `compose` or `swarm`. |
| `io.nemo.service` | containers and services | The name of the service in the compose file. |
| `io.nemo.version`, `io.nemo.revision` | containers and services | The version of the bundle, and the ID of the run, at the last change. |
| `io.nemo.config`, `io.nemo.secret` | configs and secrets of Swarm | Their key in the compose file. |
| `io.nemo.hash` | networks, containers and services, volumes of the stack | A hash of the declaration. nemo compares it to find what changed. |

nemo and gill change or remove an object only if it has the label `io.nemo.stack` of the stack. Do not remove or change these labels.

The labels of docker compose (`com.docker.compose.*`) or of docker stack (`com.docker.stack.namespace`) are there too. So `docker compose ls` and `docker stack ps` show the stack.

The container of an installer has the labels `io.nemo.run*`. With them, nemo finds a run whose nemo was killed.
