# Troubleshooting

## How to look

When a command fails, nemo prints what failed, why, and often what to do. Then:

| Command | What it shows |
|---|---|
| `nemo status -a` | All the services, with their state: `running`, `starting`, `unhealthy`, `exited`. |
| `nemo logs database --tail 100` | The logs of a service. `--installation api` shows those of all the services of an installation. |
| `nemo installation runs api` | The last runs of an installation, with their result. |
| `nemo installation inspect api` | What the last run was given: bundle, parameters, sources of the credentials. |
| `nemo up --dry-run` | What `nemo up` would do, and why. It changes nothing. |
| `nemo up --progress plain` | One line for each step, with the time. This is what a pipeline prints. |
| `nemo up --format json` | The result, or the error, as JSON on the standard output. |

On a Swarm, `docker service ps --no-trunc shop_http` shows why the tasks of a service do not start.

After an error, fix the problem and run the same command again. `nemo up` continues from what is there.

## Services that do not start

### `port is already allocated`

Docker prints `Bind for 0.0.0.0:8080 failed: port is already allocated`. Another container or another program uses this port on the target. Stop it, or give another port to the service, then run `nemo up` again.

### `(timeout 5m0s, set by parameter nemo-timeout)`

The services were not ready in time. The text before says which one, and its last error. If the service is only slow, give more time in the manifest:

```yaml
parameters:
  nemo-timeout: 15m
```

### `exited with code 0`

The service has ended. For nemo, a service must keep running. If it is a migration or another task, make it a [job](guides/bundles.md#jobs). On Swarm, the text is `a task ended, and the restart policy does not start it again`.

### `network shop_default has no free address left in 10.0.1.0/24: give it a larger subnet`

On a Swarm, each task and each service takes an address of its networks. A network of 256 addresses is too small for a large stack. nemo can tell this only with Docker 29 or later. Before, the tasks stay in the state `new`.

Give the network a larger subnet in the manifest. The network is recreated, and the services of the stack on it stop during this time:

```yaml
networks:
  default:
    ipam:
      config:
        - subnet: 10.20.0.0/20
```

For a new Swarm, choose larger networks from the start:

```bash
docker swarm init --default-addr-pool 10.0.0.0/8 --default-addr-pool-mask-length 20
```

## Networks and volumes

### `already exists but does not belong to stack shop`

The target has a network or a volume with this name, and this stack did not create it. It may come from another tool or another stack. nemo never takes it over. There are three solutions:

- remove it, if nobody needs it;
- give another name to yours;
- use it as it is, with `external: true` in the manifest:

  ```yaml
  volumes:
    data:
      name: shop-data
      external: true
  ```

### `the target has no volume type "data"`

A bundle has a volume with `x-nemo-volume` and `type: data`, and the target does not say how to make it. Add the type to the manifest:

```yaml
target:
  orchestrator: compose
  volumes:
    data:
      driver: local
```

See [volume types](guides/targets.md#volume-types).

### `nemo never recreates a volume, because its data would be lost`

The driver or the options of a volume changed, in the bundle, in the manifest or in the volume type. The message says what changed. The installer of a bundle says it in other words: `already exists with different options`.

Restore the previous settings. Or declare a volume with another name, and move the data to it yourself.

### `the network cannot be recreated because it is used by`

The declaration of a network changed, so nemo must create it again. A container or a service outside the stack is on it. Disconnect it, then run `nemo up` again:

```bash
docker network disconnect shop_default CONTAINER
```

### `is also declared by`

Two bundles declare the same network, volume or service. The name of a service must be unique in a stack: change it in one bundle. For a network or a volume, see [how to share it](guides/bundles.md#share-networks-and-volumes).

### Volumes without a name that accumulate

An image declares a `VOLUME`, and the compose file mounts nothing there. See [volumes of the image](guides/bundles.md#volumes-of-the-image). This command lists these paths:

```bash
docker image inspect --format '{{json .Config.Volumes}}' postgres:17
```

## Images

### `the registry does not answer`

The registry is down, or this machine does not reach it. If the stack already has this bundle, nemo uses the one that the records have, and this is a warning: a stack that did not change has an empty plan, and you can still change a parameter. But if somebody pushed another bundle under the same tag since the last run, nemo does not see it. Run the command again once the registry answers.

It is an error for a new installation, or for another version: only the registry has their bundle.

nemo cannot check a recorded bundle against the digest of the manifest. Keep records in a place where only the people who deploy can write.

### `access denied by the registry, log in with docker login`

nemo could not read the bundle. Run `docker login` with this registry, on the machine where nemo runs.

If the text has `pulling image` and `unauthorized`, the target could not pull an image. nemo sends it the logins of the machine where nemo runs. So log in there too, and not on the target.

### `load only sends images to one machine, but this target has 3`

With `images: load`, nemo sends the images to one Docker. The other nodes of the Swarm would not have them. Copy the bundles to a registry that all the nodes reach, and remove `images: load`:

```bash
nemo bundle copy oci:build/api.oci docker://registry.example.com/shop/api
```

### `the target pulls the images of the bundle, but they are only in`

The bundle is in a folder, and the target cannot read this folder. Set `images: load` under `target`, or copy the bundle to a registry.

### `the image is available for linux/amd64, but not for linux/arm64`

The image was not built for the processor of the target. Build it for both, then build the bundle again.

## Building a bundle

### `the address of image shop-api:latest is required`

nemo must know where each image is. Add `--image shop-api:latest=docker://REFERENCE` or `--image shop-api:latest=oci:PATH`.

### `not supported, because a bundle does not contain files`

The compose file names another file, for example in a config with `file`. The message says what to write instead. See [Writing bundles](guides/bundles.md#name-the-bundle).

### `the address of the installer image (gill) is required`

Only a release of nemo knows its gill. With a nemo that you built yourself, build gill too:

```bash
make gill-oci
export NEMO_INSTALLER=oci:$PWD/bin/gill.oci
```

### `the bundle must be built again with this version of nemo`

The bundle was built with nemo 0.21, or with a version whose installer speaks another language. Build it again with the nemo that deploys it.

## Parameters, credentials and dependencies

### `credential database-password is required but was not provided`

Add it to the `credentials` of the manifest, or give it to the command:

```bash
nemo up --credential database-password=env:DATABASE_PASSWORD
```

### A credential read from a command is wrong

nemo runs the command without a shell. It cuts the text at each space, and nothing else has a meaning: no quotes, no pipes, no variables. The value is what the command prints on stdout, with its last line break. What it prints on stderr is only shown if it fails.

If you need more, write a script, and give its path:

```yaml
credentials:
  - name: database-password
    source:
      command: ./read-password.sh
```

### `is not provided by any installation of the stack`

A bundle requires another one, and the manifest has no installation for it. Add the installation, declare an [external](guides/stacks.md#external-installations) one, or say which one to use under `dependencies`. See [dependencies](guides/bundles.md#dependencies).

### `is not in the allowed ranges`

The version of a dependency is not one that the bundle accepts. Change the version of one of the two in the manifest.

## Stacks and runs

### `no current stack`

The command does not know which stack to use. Give the manifest with `-f shop.yaml`, or a saved stack with `--stack shop`. `nemo stack import shop.yaml` saves a manifest and makes its stack the current one.

### `stack shop is still installed`

`nemo stack rm` removes the manifest and the records of a stack, not its services. Run `nemo down --stack shop` first. If the target no longer exists, add `--force`.

### `stack shop is locked by`

Another command works on this stack. The message says which one, who runs it and since when. nemo waits for one minute. `--lock-timeout 10m` changes that.

If the records are in a folder, the lock ends with its command, even if the command is killed. If they are in a bucket, a killed command leaves its lock. Check that the command no longer runs, then remove the lock. The message gives the command to copy:

```bash
nemo stack unlock shop 01JG3Q5T9W
```

If the message is `the lock is damaged`, no ID can remove the lock. Check that no nemo runs on this stack, then remove the object that the message gives from the bucket.

### A run that was killed

If nemo is killed, the installer continues on the target. Run `nemo up` again. It waits for this installer, records how the run ended, then continues. Until then, `nemo status` says that the last run has no result yet.

If the installer still runs after the wait, the error is `the installer is still running`. The message gives the command that stops it.

### `but this version of nemo did not install them`

The services of the stack were installed by nemo 0.21 or earlier. This version cannot take them over. Run `nemo down` with the former version, without `--purge` so that the volumes stay. Then follow [Coming from nemo 0.21](guides/stacks.md#coming-from-nemo-021).

If the services come from somewhere else, remove them.

### `no installation is recorded here, but services of api are running on`

The stack was installed from another machine, by another user, or with other records. Run the command where the records are. Or run `nemo up` here: it records the installations.

## Report a problem

[Open an issue](https://github.com/sntns/nemo/issues/new/choose) with the command, its output with `--progress plain`, the output of `nemo --version`, and the target: Compose or Swarm, local or remote, and the version of Docker. Remove your secrets and your private addresses first.
