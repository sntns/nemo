# Writing bundles

A bundle is one or several compose files, built into a versioned package with an installer. This guide starts from a compose file and ends with a bundle that you can publish and deploy. The complete list of the keys is in the [bundle format](../reference/bundle-format.md).

## Name the bundle

Add an `x-nemo-bundle` block at the top level of the compose file:

```yaml
x-nemo-bundle:
  name: api
  version: 1.4.0
  description: The HTTP API of the shop
  license: Apache-2.0
  keywords:
    - shop
    - api
  maintainers:
    - name: Shop team
      email: shop@example.com

services:
  http:
    image: shop-api:latest
    ports:
      - "8000:8000"
  worker:
    image: shop-api:latest
    command: ["worker"]
```

- `name` is required.
- `version` is required too, unless you give it with `--version`. A pipeline usually does. Use a semantic version, such as `1.4.0`, because the [dependencies](#dependencies) compare versions. `latest` is refused.
- The other keys above only describe the bundle.

You can split a bundle across several compose files. Give each one with `-f`: they are merged in this order, as `docker compose -f` does. Only one of them can have `x-nemo-bundle`.

A bundle does not contain files. nemo refuses `env_file`, `label_file`, `include`, `extends` from another file, and a config or a secret with `file`. Write the content in the compose file, or read it from a variable.

## Variables become parameters

Each `${VARIABLE}` of the compose files becomes a parameter of the bundle. Its name is in lowercase, with dashes:

```yaml
services:
  http:
    image: shop-api:latest
    environment:
      PUBLIC_URL: https://${DOMAIN}
      LOG_LEVEL: ${LOG_LEVEL:-info}
      WORKERS: ${WORKERS:?the number of workers is required}
```

| In the compose file | Parameter | Required | Default |
|---|---|---|---|
| `${DOMAIN}` | `domain` | no | none: the variable is empty |
| `${LOG_LEVEL:-info}` | `log-level` | no | `info` |
| `${WORKERS:?...}` | `workers` | yes | none |

- A variable can be used in several places, but with one default only.
- A variable can be used for a port or a number of replicas: `"${PORT:-8000}:8000"`.
- A variable in `image` is refused. The bundle has the digest of each image, so the image cannot change after the build.
- To write a `$` that does not start a variable, write `$$`.
- Names that start with `NEMO_` are reserved. No variable tells a bundle which orchestrator or which stack it is deployed on: use a parameter, or an [override](#what-a-stack-can-change).

The stack gives the values, in its [parameters](stacks.md#parameters).

The content of a config can use variables, or be a variable:

```yaml
configs:
  banner:
    content: |
      Welcome to ${SHOP_NAME}
  settings:
    environment: SETTINGS_JSON     # the parameter settings-json
```

## Secrets become credentials

A secret that is read from a variable becomes a credential of the bundle. It is required to install and to upgrade:

```yaml
services:
  database:
    image: postgres:17
    environment:
      POSTGRES_PASSWORD_FILE: /run/secrets/database-password
    secrets:
      - database-password

secrets:
  database-password:
    environment: DATABASE_PASSWORD   # the credential database-password
```

The stack says where to read the value: a file, an environment variable or a command. See [credentials](stacks.md#credentials). nemo reads it when it runs the installer, and does not record it.

A container gets a credential through a secret only, as a file. nemo refuses a compose file that also has `${DATABASE_PASSWORD}`: read the file of the secret instead.

## Volumes

A volume belongs to the installation, and its name on the target starts with the stack: `shop_data`. An uninstall keeps the volumes. `nemo down --volumes` removes them.

### Types

A laptop keeps data in a local folder, and a cluster on an NFS server or a storage service. A bundle should not choose. Give the volume a type, and each target says how it makes this type:

```yaml
services:
  database:
    image: postgres:17
    volumes:
      - data:/var/lib/postgresql/data

volumes:
  data:
    x-nemo-volume:
      type: data
      options:
        - uid=999
```

- `type` is a name that you agree on with the people who write the stacks: `data`, `cache`. If the target does not have it, `nemo up` stops before it changes anything.
- `options` are given to the target, which may add them to the options of its driver.
- A volume with a type cannot have `driver` or `driver_opts`, and cannot be `external`.
- A volume without a type is created as the compose file says.

See [volume types](targets.md#volume-types) for the other side.

### Volumes of the image

If an image declares `VOLUME /data` and the compose file mounts nothing on `/data`, Docker creates a volume without a name for each container. Mount a named volume there, or a `tmpfs` for data that can be lost.

## Share networks and volumes

All the services of a stack are in one compose project, whatever their bundle. So:

- The name of a service must be unique in the stack.
- The bundles that declare no network are on the same default network. The service `http` of one bundle reaches the service `database` of another one at `database:5432`.

Two bundles may also need another network, or the same volume. If both declare the key `back`, nemo refuses the stack, because they may mean two different things. There are two ways to say that it is the same one:

1. The stack lists it under `networks` or `volumes` in its [manifest](../reference/manifest.md). This is the better way, because the bundles do not have to know the stack.
2. Both bundles give it the same `name`:

   ```yaml
   networks:
     back:
       name: shop_back
   ```

A `name` is used as it is, without the name of the stack in front. Two stacks on the same Docker cannot both have it.

Bundles that share a network or a volume must declare it with the same settings. nemo itself creates it, before it runs the installers. A network whose declaration changed is recreated. A volume whose declaration changed is refused, because its data would be lost.

With `external: true`, nemo creates nothing: the network or the volume must exist.

## Dependencies

A bundle can require other bundles:

```yaml
x-nemo-bundle:
  name: api
  version: 1.4.0
  dependencies:
    requires:
      database:
        bundle: registry.example.com/shop/database
        version:
          ranges:
            - ">=2.0.0 <3.0.0"
```

- The key, `database`, is the name of the dependency in this bundle.
- `bundle` is the repository of the required bundle.
- `ranges` are the accepted versions. The version must be in one of them. Without `version`, any version is accepted.
- A prerelease such as `2.1.0-rc.1` is refused, unless you add `prereleases: true` next to `ranges`.

nemo installs a dependency before the bundles that need it, and uninstalls it after them. It does not add a missing dependency to the stack. The manifest must have an installation for it, or say that it is [external](stacks.md#external-installations).

nemo looks for the installation whose bundle comes from this repository, then for one named like the last part of the repository. If the manifest must choose, it says so in the installation:

```yaml
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
    dependencies:
      database: main-database
```

## Outputs

An output is a value that a bundle gives to the bundles that require it:

```yaml
x-nemo-bundle:
  name: database
  version: 2.1.0
  outputs:
    uri:
      description: The address of the database
      value: postgres://${DATABASE_USER:-shop}@database:5432/shop
```

- The name has lowercase letters, digits and dashes. `status` is reserved.
- `value` is required, but it can be `""`. It can use variables, which are parameters of the bundle. It cannot use a credential.
- With `sensitive: true`, nemo hides the value in what it prints. The records keep it, because the other bundles need it.

The installer writes the outputs at the end of an install and of an upgrade. `nemo installation outputs database` lists them, and `nemo installation outputs database uri` prints one.

Another bundle says which of its parameters takes the output:

```yaml
x-nemo-bundle:
  name: api
  version: 1.4.0
  dependencies:
    requires:
      database:
        bundle: registry.example.com/shop/database
  parameters:
    database-uri:
      source:
        dependency: database
        output: uri

services:
  http:
    image: shop-api:latest
    environment:
      DATABASE_URI: ${DATABASE_URI}
```

- `database-uri` is the parameter of the variable `DATABASE_URI`.
- `dependency` is a key of `requires`.
- A value in the manifest wins over the output.
- nemo always treats a value that comes from an output as a secret.

## Startup order

`depends_on` works the same way with Compose and with Swarm. The installer starts first the services that depend on nothing. It waits until they are all ready, then starts the next ones. It also waits for the last ones: an install succeeds only if every service is ready.

| Service | Ready when |
|---|---|
| With a healthcheck, in the compose file or in the image | It is healthy. |
| Without a healthcheck | It has run for 5 seconds without ending. On Swarm, `deploy.update_config.monitor` changes this time. |
| Job | It has ended with the code 0. |

So give a healthcheck to a service that others need:

```yaml
services:
  database:
    image: postgres:17
    healthcheck:
      test: ["CMD", "pg_isready", "-U", "shop"]
      interval: 5s
  http:
    image: shop-api:latest
    depends_on:
      database:
        condition: service_healthy
```

`service_healthy` needs a healthcheck in the compose file, and `service_completed_successfully` needs a job.

An action can take 5 minutes. The parameter `nemo-timeout`, which every bundle has, changes that. Set it in the stack: `nemo-timeout: 15m`.

### Jobs

A job is a service that does its work and ends, such as a migration:

```yaml
services:
  migrate:
    image: shop-api:latest
    command: ["migrate"]
    deploy:
      mode: replicated-job
      restart_policy:
        condition: on-failure
        max_attempts: 3
  http:
    image: shop-api:latest
    depends_on:
      migrate:
        condition: service_completed_successfully
```

A job runs again at each install and each upgrade, and `nemo up` upgrades every installation, even if nothing changed. So a job must be able to run twice. Without `mode: replicated-job`, a service that ends is a failure.

## Compose and Swarm

The same bundle can run on both. Before it installs anything, `nemo up` checks each bundle with the orchestrator of the target, and refuses what this one does not support. `nemo bundle build` does not make this check, because it does not know the target.

To write a bundle for both:

| Instead of | Write |
|---|---|
| `restart` | `deploy.restart_policy` |
| `cpus`, `mem_limit`, `pids_limit` | `deploy.resources.limits` |
| `container_name` | Nothing: the orchestrator names the containers. |
| `links` | Nothing: the services of a network reach each other by name. |
| `build` | `image`. nemo does not build images. |

**Compose ignores**, with a warning: `deploy.labels`, `deploy.placement`, `deploy.update_config`, `deploy.rollback_config`, `deploy.endpoint_mode`, and `delay` and `window` in `deploy.restart_policy`.

**Compose refuses**, among others:

- `deploy.mode: global` and `global-job`;
- external configs and secrets;
- a config or a secret in a container with `read_only: true`, unless its target is in a writable volume;
- `gpus`, `blkio_config`, `devices` in `deploy.resources`.

**Swarm refuses**, among others:

- `privileged`, `devices`, `security_opt`, `network_mode`, `ipc`, `pid`, `shm_size`, `volumes_from`, `runtime`;
- `host_ip` in a port;
- a fixed address of a service in a network;
- `enable_ipv4`, `enable_ipv6` and `aux_addresses` in a network;
- a name of a service that has more than 63 characters with the name of the stack.

Both refuse a bind mount without an absolute path, `healthcheck.start_interval`, `develop`, `models`, and the hooks `pre_start`, `post_start` and `pre_stop`.

## Build

`--image` says where to read each image of the compose files. The name before `=` is written exactly as in the compose file:

```bash
nemo bundle build -f compose.yaml --version 1.4.0 \
  --image shop-api:latest=oci:build/images/shop-api.oci \
  --image postgres:17=docker://postgres:17 \
  -o docker://registry.example.com/shop/api
```

| Address of an image | Where it is |
|---|---|
| `docker://REFERENCE` | In a registry. nemo uses the logins of `docker login`. |
| `oci:PATH` | In an OCI layout, which is a folder. `docker buildx build --output type=oci,dest=PATH,tar=false` writes one. |

The bundle has the digest of each image. If somebody pushes another image with the same tag, the bundle still deploys the one that it was built with. nemo refuses an image without an address, and an address that no service uses. Two images with the same last part, such as `shop/api` and `tools/api`, cannot be in one bundle.

`-o` says where to write the bundle:

| `-o` | Result |
|---|---|
| `docker://REPOSITORY[:TAG]` | The bundle and its images, in a registry. |
| `oci:PATH[:TAG]` | The bundle and its images, in a folder. To carry it on a disk, or to deploy it with `images: load`. |
| `bundle.json` (default), or another path | The bundle alone, without its images. The target pulls each image by the name that it has in the compose file, so this name must be its address in a registry. |

Without `TAG`, the tag is the version of the bundle.

### The installer

Each bundle has the image of its installer, gill. A release of nemo takes the gill of its own version, `ghcr.io/sntns/gill:VERSION`. To use another one, such as a copy in your registry, give `--installer` or set `NEMO_INSTALLER`:

```bash
export NEMO_INSTALLER=docker://registry.example.com/mirror/gill:0.22.0
```

gill is copied with the bundle. A target that reaches your registry does not need ghcr.io.

### Look at a bundle

`nemo bundle inspect` shows what a bundle needs. It takes a registry address, an OCI layout or a `bundle.json`:

```console
$ nemo bundle inspect registry.example.com/shop/database:2.1.0
Name:          database
Version:       2.1.0
...
Volume types:  data

PARAMETER      TYPE    REQUIRED  DEFAULT  ALLOWED  ACTIONS  DESCRIPTION
database-user  string  no        shop              all
nemo-timeout   string  no        5m                all      The maximum duration of an action, such as 5m or 90s

CREDENTIAL         REQUIRED  ACTIONS           DESCRIPTION
database-password  yes       install, upgrade
...
```

The outputs, the actions, the dependencies and the images come next. `--format json` prints everything for a program.

### Copy a bundle

`nemo bundle copy` copies a bundle with its images, from a folder to a registry or the other way. The digest does not change:

```bash
nemo bundle copy oci:build/api.oci docker://registry.example.com/shop/api:1.4.0
nemo bundle copy registry.example.com/shop/api:1.4.0 oci:/media/usb/api.oci
```

A `bundle.json` cannot be copied, because it does not have the images.

## What a stack can change

An installation can have an `override`: a compose document that is merged after those of the bundle, with the rules of compose.

```yaml
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
    override: |
      services:
        http:
          environment:
            LOG_FORMAT: json
          deploy:
            replicas: 3
          ports: !reset []
      secrets:
        tls-key:
          environment: TLS_KEY
```

- A mapping such as `environment` is merged, and a value of the override wins. Most lists, such as `ports`, are added to that of the bundle, but `command` is replaced. `!reset` removes a value, and `!override` replaces it.
- It can add configs, secrets, networks and volumes.
- `${VARIABLE}` is allowed only for a variable that is a parameter of the bundle.
- If a secret or a config of the override reads a new variable, this variable becomes a required credential. Here, the stack must give `tls-key`.

An override cannot:

- add a service;
- change `image` or `build`;
- name a file, as in a bundle;
- change a bundle that nemo did not build.

To change the driver of a volume that has a type, list the volume under `volumes` in the manifest: its `driver` replaces the type.

See [overrides](stacks.md#overrides).

## Other CNAB tools

A nemo bundle is a CNAB bundle. Other tools can run it, and nemo can run the bundles of other tools: see [standards](../reference/standards.md).
