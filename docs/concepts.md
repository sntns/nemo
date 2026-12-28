# Concepts

| Word | Meaning |
|---|---|
| **bundle** | A package in the CNAB format: the images of an application, and what installs them. |
| **gill** | The installer inside the bundles that nemo builds. |
| **target** | Where a stack is deployed: a Docker engine or a cluster. |
| **stack** | The bundles that are deployed together on a target. |
| **manifest** | The YAML file that describes a stack: its target, and its bundles with their parameters. |
| **installation** | One bundle of a stack, under the name that the manifest gives it. |
| **plan** | What a command will do, in which order and why. |
| **records** | The file where nemo writes what it installed on each target, and how each run ended. |

```mermaid
flowchart LR
    b1[("bundle<br/>database 2.1.0")] --> i1
    b2[("bundle<br/>api 1.4.0")] --> i2
    subgraph stack["stack shop"]
        i1["installation<br/>database"]
        i2["installation<br/>api"]
    end
    manifest["manifest<br/>shop.yaml"] -- describes --> stack
    stack -- "deployed on" --> target["target<br/>a Docker engine or a cluster"]
    stack -- "what was done" --> records[("records")]
```

## Bundle

A bundle is one part of your application, with a version: a database, an API with its worker, a web site. nemo builds it from a compose file that has an `x-nemo-bundle` block:

```yaml
x-nemo-bundle:
  name: api
  version: 1.4.0

services:
  http:
    image: shop-api:latest
    environment:
      LOG_LEVEL: ${LOG_LEVEL:-info}
    secrets:
      - database-password
  worker:
    image: shop-api:latest
    command: ["worker"]

secrets:
  database-password:
    environment: DATABASE_PASSWORD
```

The bundle contains:

- **The compose files**, as you wrote them.
- **The digest of each image**. The target runs exactly the images that you built the bundle with.
- **Parameters**: one for each variable. Here, `LOG_LEVEL` becomes the parameter `log-level`.
- **Credentials**: one for each secret that is read from a variable. Here, `database-password`.
- **Dependencies**: the bundles that this one needs, and the versions that it accepts.
- **The installer**, gill.

A bundle is stored with its images in a registry, such as `docker://registry.example.com/shop/api:1.4.0`, or in a folder in the OCI format, such as `oci:build/api.oci`.

The format is [CNAB](https://cnab.io), a standard. nemo can also deploy bundles that other tools built, such as [Porter](comparison.md#porter). These have their own installer.

## gill

gill is the installer in every bundle that nemo builds. It is a container image. To install, upgrade or uninstall a bundle, nemo runs gill, and gill creates, changes or removes the services. Then gill ends: nothing of nemo keeps running on the target.

gill is in the bundle, so the target only needs Docker.

## Target

The target says where the stack goes and what runs its services.

| `orchestrator` | The services run as | Bundles |
|---|---|---|
| `compose` | Containers on one Docker engine, as with `docker compose up` | Those of nemo, and those of other tools |
| `swarm` | Services of a Docker Swarm, as with `docker stack deploy` | Those of nemo, and those of other tools |
| `kubernetes` | What the installer of the bundle creates in the cluster | Those of other tools only |

A target also says how to reach the Docker (`host` or `context`), how the images arrive (`images`), and what the volumes are made of (`volumes`). A bundle says none of this, so the same bundle runs on your laptop with Compose and in production with Swarm. See [Targets](guides/targets.md).

## Stack and manifest

A manifest describes one stack:

```yaml
schemaVersion: 1
name: shop

target:
  orchestrator: swarm
  host: ssh://deploy@server.example.com

remote: docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}

parameters:
  log-level: info

credentials:
  - name: database-password
    source:
      env: DATABASE_PASSWORD

installations:
  - name: database
    bundle:
      version: 2.1.0
  - name: api
    bundle:
      version: 1.4.0
```

- `remote` is the address of the bundles. `{{ .Component }}` is the name of the installation, and `{{ .Version }}` its version. Here, `api` comes from `registry.example.com/shop/api:1.4.0`.
- `parameters` and `credentials` go to every bundle that declares them. An installation can have its own.
- `credentials` gives the place of each secret, not the secret.
- `installations` lists the bundles. Their order does not matter: nemo follows their dependencies.

You can use a manifest in two ways:

- **From its file**, with `nemo up -f shop.yaml`. nemo never changes this file.
- **By the name of the stack**. `nemo stack import shop.yaml` saves a copy, and `nemo stack create` writes a manifest with you. The stack then becomes the current one, and `nemo up` needs no flag.

See [Managing stacks](guides/stacks.md).

## Installation

An installation is one bundle of a stack, under a name. `api` in the stack `shop` is an installation.

Most commands accept names of installations: `nemo up api` installs or upgrades `api` alone.

## Plan

Before it changes anything, nemo makes a plan: what to install, upgrade, uninstall, create and remove, in which order and why. If something is wrong, such as a missing credential, nemo reports all the problems at once and changes nothing.

`nemo up --dry-run` and `nemo down --dry-run` print the plan and stop there.

## Records

The records are what nemo remembers of a stack. They contain, for each installation: the bundle, its parameters, its outputs, and how its last runs ended.

The manifest says what must be. The records say what each run did. nemo needs both: for example, it uninstalls an installation that is in the records and not in the manifest any more.

The records of a stack are one file. By default, it is in the home of nemo, `~/.nemo`, on your machine. If several people or a pipeline deploy the same stack, put the records in a bucket that they share:

```yaml
schemaVersion: 1
name: shop
records: s3://shop-deployments/records?region=eu-west-1
target:
  orchestrator: swarm
  host: ssh://deploy@server.example.com
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
```

`records` can also be a folder, such as `./records`.

If you deploy the same stack on two targets, the file keeps them apart: an `up` on one target does not touch what is recorded for the other.

`nemo installation ls`, `inspect`, `runs` and `outputs` read the records. `nemo status` and `nemo logs` read the target.
