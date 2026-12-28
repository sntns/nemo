# Stack manifest

A manifest describes one stack: its target, and the bundles to deploy there. It is a YAML or JSON file. [Managing stacks](../guides/stacks.md) shows how to use it.

```yaml
schemaVersion: 1
name: shop

target:
  orchestrator: compose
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
    parameters:
      replicas: 2
```

Rules for the whole file:

- A key that nemo does not know is an error. So is a key written twice.
- nemo reports all the mistakes of the file together.
- A relative path starts from the folder of the manifest.
- nemo never changes a file given with `-f`.

## Top level

| Key | Type | Default | Meaning |
|---|---|---|---|
| `schemaVersion` | number | required | The version of this format. The only value is `1`. |
| `name` | text | required | The name of the stack. Lowercase letters, digits, `-` and `_`. It starts with a letter or a digit. |
| `target` | [target](#target) | | Where the stack runs. |
| `remote` | text | | The address of the bundles that only have a version. See [remote](#remote). |
| `installations` | list of [installations](#installations) | | The bundles to deploy. |
| `parameters` | map | | Parameters for every bundle that declares them. See [parameters](#parameters). |
| `credentials` | list | | Credentials for every bundle that declares them. See [credentials](#credentials). |
| `networks` | map of [networks](#networks) | | Changes to the networks of the bundles. |
| `volumes` | map of [volumes](#volumes) | | Changes to the volumes of the bundles. |
| `records` | text | `<home>/<stack>/records` | Where nemo keeps the records. See [records](#records). |
| `history` | number | `10` | How many runs the records keep for each installation. |
| `installer` | [installer](#installer) | | Where the installers run, and for how long. |

## target

| Key | Type | Default | Meaning |
|---|---|---|---|
| `orchestrator` | text | | `compose`, `swarm` or `kubernetes`. Required, unless no bundle needs a Docker. |
| `host` | text | the Docker of your environment | The address of the Docker engine: `unix://`, `tcp://` or `ssh://`. |
| `context` | text | | A docker context to use instead of `host`. |
| `tls.ca` | [source](#sources) | the authorities of the system | The certificate authority of a `tcp://` host, in PEM. |
| `tls.cert`, `tls.key` | [source](#sources) | | The client certificate and its key, in PEM. |
| `socket` | text | `/var/run/docker.sock` | The path of the Docker socket on the target. Change it for a rootless Docker. |
| `images` | text | `registry` | `registry`: the target pulls the images. `load`: nemo loads them into the target. |
| `volumes` | map | | The types of volumes that the target offers. See [volume types](#volume-types). |
| `kubernetes.kubeconfig` | [source](#sources) | `KUBECONFIG`, then `~/.kube/config` | The kubeconfig, with `orchestrator: kubernetes` only. |
| `kubernetes.context` | text | the current context | The context of the kubeconfig, with `orchestrator: kubernetes` only. |

`host` and `context` cannot be used with `orchestrator: kubernetes`. See [Targets](../guides/targets.md).

### Volume types

A bundle can ask for a volume by type, such as `data`. The target says what this type is.

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
  volumes:
    data:
      driver: local
      options:
        type: none
        o: bind
        device: /mnt/shared/{{ .Stack }}/{{ .Name }}
      provision:
        directory: "{{ .Stack }}/{{ .Name }}"
        volume:
          driver: local
          options:
            type: none
            o: bind
            device: /mnt/shared
installations:
  - name: database
    bundle:
      repository: registry.example.com/shop/database
      version: 2.1.0
```

| Key | Type | Meaning |
|---|---|---|
| `driver` | text | The volume driver. Default: the default driver of Docker. |
| `options` | map | The options of the driver. |
| `provision.directory` | text | A folder to create before the volume. Required in `provision`. |
| `provision.volume.driver`, `provision.volume.options` | text, map | The volume in which this folder is created. |

`driver`, `options` and `provision.directory` are templates. They can use:

| Template | Value |
|---|---|
| `{{ .Stack }}` | The name of the stack. |
| `{{ .Name }}` | The key of the volume in the bundle. |
| `{{ .Options }}` | The options that the bundle gives to the volume. |
| `{{ AppendJoin .Options "," }}` | These options, each after a comma. |

`provision.volume` is not a template: nemo uses it as it is written.

## remote

`remote` is the address of every bundle that only has a version. It is a template:

| Template | Value |
|---|---|
| `{{ .Component }}` | The name of the installation. |
| `{{ .Version }}` | The version of the installation. |

| Form | Where the bundles are |
|---|---|
| `docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}` | In a registry. |
| `oci:build/{{ .Component }}.oci` | In OCI layouts, which are folders. |
| `build/{{ .Component }}/bundle.json` | In `bundle.json` files. |

## installations

| Key | Type | Meaning |
|---|---|---|
| `name` | text | Required. The name of the installation, unique in the stack. Lowercase letters, digits, `.`, `-` and `_`. |
| `bundle.version` | text | The version of the bundle. Alone, the bundle is at the address of `remote`. |
| `bundle.repository` | text | The repository of the bundle, with `version`: `registry.example.com/shop/api`. |
| `bundle.file` | text | The path of a `bundle.json`, or `oci:PATH[:TAG]`. Without `version` or `repository`. |
| `bundle.digest` | text | The digest of the bundle. nemo refuses a bundle with another digest. |
| `parameters` | map | Parameters of this installation. They win over those of the stack. |
| `credentials` | list | Credentials of this installation. They win over those of the stack. |
| `sensitive` | list of text | Parameters to treat as secrets, even if the bundle does not. |
| `override` | text, or `file: PATH` | A compose document merged into that of the bundle. See [overrides](../guides/stacks.md#overrides). |
| `dependencies` | map | For each dependency of the bundle, the installation that provides it. |
| `external.repository` | text | The repository of the bundle that this service replaces. |
| `external.outputs` | map of [sources](#sources) | The outputs of this service. |

An installation with `external` is a service that nemo does not deploy. It has no other key than `name`. See [external installations](../guides/stacks.md#external-installations).

### dependencies

Every dependency of a bundle must be an installation of the stack. nemo finds it by itself when it can. It uses, in this order:

1. what `dependencies` says;
2. the only installation that has the repository that the bundle asks for;
3. the installation named as the last part of this repository: `database` for `registry.example.com/shop/database`.

Give `dependencies` when this is not enough:

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: compose
remote: docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}
installations:
  - name: orders-db
    bundle:
      repository: registry.example.com/shop/database
      version: 2.1.0
  - name: users-db
    bundle:
      repository: registry.example.com/shop/database
      version: 2.1.0
  - name: api
    bundle:
      version: 1.4.0
    dependencies:
      database: orders-db
```

`database` is the name of the dependency in the bundle. `nemo bundle inspect` shows it.

## parameters

A parameter is a text, a number, a boolean, or a [source](#sources).

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: compose
remote: docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}
parameters:
  log-level: info
  region:
    env: SHOP_REGION
installations:
  - name: api
    bundle:
      version: 1.4.0
    parameters:
      nemo-timeout: 10m
```

- The value is, in this order: `--param`, the installation, the stack, the default of the bundle.
- A parameter that no bundle declares is an error.
- nemo does not change how a value is written: `1.40` stays `1.40`.
- `nemo-timeout` is in every bundle that nemo builds. It is the time that an action may take, by default `5m`. The other names that start with `nemo-` are reserved.

## credentials

Each credential has a `name` and a `source`.

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: compose
credentials:
  - name: database-password
    source:
      env: DATABASE_PASSWORD
  - name: tls-key
    source:
      path: secrets/tls.key
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
```

A credential that no bundle declares is an error.

## Sources

A source says where to read a value. It has exactly one of these keys:

| Key | Value read |
|---|---|
| `env` | The variable of this name. |
| `path` | The content of this file. `$VARIABLES` in the path are replaced. |
| `command` | What this command prints. |
| `value` | This text itself. Do not use it for a secret. |

`command` is split on spaces and runs without a shell: quotes, pipes and variables do not work. nemo keeps the final newline.

## networks

Each key is the key of a network in the bundles. What you write is merged over what the bundle declares. The names of the fields are those of a compose file. `default` is the network of the services that name no network.

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
networks:
  default:
    ipam:
      config:
        - subnet: 10.20.0.0/20
  proxy:
    external: true
    name: shared-proxy
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
```

| Key | Type | Meaning |
|---|---|---|
| `name` | text | The name on the target. Default: `<stack>_<key>`. |
| `external` | boolean | `true`: the network exists already, and nemo never creates or removes it. Only `name` can be given with it. The default name is then the key. |
| `driver` | text | The network driver. It also replaces the options of the bundle. |
| `driver_opts` | map | The options of the driver. |
| `internal` | boolean | `true`: no access to the outside. |
| `attachable` | boolean | `true`: containers that are not services can join it (Swarm). |
| `enable_ipv4`, `enable_ipv6` | boolean | Turn IPv4 or IPv6 on or off. |
| `ipam.driver`, `ipam.options` | text, map | What gives the addresses, and its options. |
| `ipam.config[].subnet` | text | A subnet, such as `10.20.0.0/20`. |
| `ipam.config[].ip_range` | text | The part of the subnet for the containers. |
| `ipam.config[].gateway` | text | The address of the gateway. |
| `ipam.config[].aux_addresses` | map | Addresses that Docker must not give, by name. |
| `labels` | map | Labels to add. |

A key that no bundle declares gives a warning. See [the size of a Swarm network](../guides/targets.md#the-size-of-a-swarm-network).

## volumes

Each key is the key of a volume in the bundles, as for the networks.

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: compose
volumes:
  data:
    driver: local
    driver_opts:
      type: none
      o: bind
      device: /srv/shop/data
installations:
  - name: database
    bundle:
      repository: registry.example.com/shop/database
      version: 2.1.0
```

| Key | Type | Meaning |
|---|---|---|
| `name` | text | The name on the target. |
| `external` | boolean | `true`: the volume exists already, and nemo never creates or removes it. Only `name` can be given with it. |
| `driver` | text | The volume driver. It replaces the type that the bundle asks for. |
| `driver_opts` | map | The options of the driver. |
| `labels` | map | Labels to add. |

## records

| Value | Where the records are |
|---|---|
| nothing | In the home of nemo, on this machine. |
| `./records`, `../records`, `/srv/records` | In this folder. The path must start with `./`, `../` or `/`. |
| `s3://BUCKET/PREFIX` | In a bucket. |

nemo adds the name of the stack: `s3://shop-deployments/records` gives `s3://shop-deployments/records/shop/stack.json`.

The address of a bucket can have settings:

| Setting | Meaning |
|---|---|
| `region` | The region. Default: that of your AWS configuration. |
| `endpoint` | The address of a store that is not AWS: `https://minio.example.com`. |
| `profile` | A profile of your AWS configuration. |
| `use_path_style` | `true` for a store that has the bucket in the path. |

Example: `s3://shop-deployments/records?region=eu-west-1`. See [records](../guides/stacks.md#records).

## installer

| Key | Type | Default | Meaning |
|---|---|---|---|
| `driver` | text | `docker` | `docker`: a container on the target. `kubernetes`: a job in a cluster. |
| `deadline` | duration | `1h` | How long one installer may run. |
| `kubernetes.namespace` | text | required | The namespace of the jobs. |
| `kubernetes.kubeconfig` | [source](#sources) | `KUBECONFIG`, then `~/.kube/config` | The kubeconfig of the cluster. |
| `kubernetes.context` | text | the current context | The context of the kubeconfig. |
| `kubernetes.ttl` | duration | the deadline | How long the cluster keeps a job after its end. |
| `kubernetes.gracePeriod` | duration | `30s` | How long an installer has to stop. |
| `kubernetes.gillImage` | text | the gill of this nemo | The image of gill, for bundles that nemo did not build. |

The keys under `kubernetes` are only for `driver: kubernetes`. See [where the installer runs](../guides/targets.md#where-the-installer-runs).

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: compose
  host: tcp://server.example.com:2376
  tls:
    ca:
      path: certs/ca.pem
    cert:
      path: certs/cert.pem
    key:
      path: certs/key.pem
installer:
  driver: kubernetes
  deadline: 30m
  kubernetes:
    namespace: deployments
    kubeconfig:
      path: ./kubeconfig
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
```
