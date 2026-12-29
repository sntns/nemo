# Managing stacks

A stack is the set of bundles that you deploy together. A manifest describes it. This guide shows how to write one, deploy it, change it and remove it. Every key is in the [manifest reference](../reference/manifest.md).

## A first stack

```yaml
# shop.yaml
schemaVersion: 1
name: shop
target:
  orchestrator: compose
remote: docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}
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

```bash
nemo up -f shop.yaml       # install or upgrade
nemo status -f shop.yaml   # what runs
nemo down -f shop.yaml     # uninstall
```

With `-f`, nemo reads the file and never changes it. This is the simplest way when the manifest is in Git.

## Saved stacks

nemo can also keep a copy of the manifest, so that you name the stack instead of the file.

| Command | What it does |
|---|---|
| `nemo stack create` | Opens an editor in the terminal and writes a manifest with you. |
| `nemo stack import shop.yaml` | Saves a copy of a file. The editor shows it first. `--yes` saves it as it is. |
| `nemo stack edit shop` | Opens the editor on a saved manifest. |
| `nemo stack set shop --param log-level=debug` | Changes parameters, credentials or the remote of the stack. |
| `nemo stack use shop` | Makes `shop` the current stack. |
| `nemo stack ls` | Lists the stacks, with a line for each target. |
| `nemo stack inspect shop` | Prints the saved manifest. |
| `nemo stack rm shop` | Forgets the stack. It uninstalls nothing. |

`create` and `import` make the stack the current one. The other commands then need no flag: `nemo up`, `nemo status`. Use `--stack NAME` for another stack.

None of these commands deploys anything. `nemo up` does it.

The editor asks for the name, the bundles, the target, the parameters and the credentials, then shows a review. If you quit, nothing is saved. In a script, `import` saves the file without the editor.

`nemo stack rm` refuses a stack that is still installed. Run `nemo down` first. With `--force`, the services keep running and nemo forgets them. If a target no longer exists, remove its records alone: `nemo stack rm shop --target swarm:k2x9 --force`.

## Bring a stack up

`nemo up` makes the target match the manifest. It first makes a plan and checks it. If something is wrong, it reports all the problems and changes nothing. Then it applies the plan. It does not ask for a confirmation: to read the plan first, use `--dry-run`.

```bash
nemo up -f shop.yaml --dry-run
```

| In the manifest | What `nemo up` does |
|---|---|
| A new installation | Installs it, after its dependencies. |
| A new version or parameter | Upgrades the installation. Only the services that changed restart. |
| No change | Runs the installer again. It repairs what was changed by hand, and leaves the rest alone. Jobs run again. |
| An installation that you removed | Uninstalls it. Its volumes stay. |
| A changed network | Creates the network again and puts the services back on it. |
| A changed volume | Refuses, because the data would be lost. |

`--force-recreate` restarts the services even if nothing changed.

nemo runs up to 10 installers at once and, with `images: load`, sends up to 10 images at once. If this is too much for the machine of Docker, lower it with `--parallel 4`. `nemo down` has the same flag.

If an installation fails, those that depend on it do not run. The others continue. Correct the problem and run the same command again. Ctrl-C stops the installers. A second Ctrl-C kills nemo.

### One installation

```bash
nemo up api
```

This installs or upgrades `api` alone, as the manifest describes it. It uninstalls nothing. The dependencies of `api` must be installed already, or be named too.

`nemo installation` works on one bundle without editing the manifest:

```bash
nemo installation install cache --bundle docker://registry.example.com/shop/cache:1.0.0 --stack shop
nemo installation upgrade cache --version 1.1.0 --stack shop
nemo installation uninstall cache --stack shop
```

These commands change the saved manifest. They never change a file given with `-f`: the next `nemo up -f` then undoes what they did.

## Look at a stack

| Command | What it shows |
|---|---|
| `nemo status` | The installations, and the services that are not ready. `--all` shows every service. |
| `nemo logs http --follow` | The logs of the service `http`. Without a name, those of every service. |
| `nemo installation ls` | The installations in the records. |
| `nemo installation inspect api` | The bundle, the parameters, the dependencies and the outputs of `api`. |
| `nemo installation runs api` | The last runs of `api`. |
| `nemo installation outputs database` | The outputs of `database`. |
| `nemo installation invoke database backup` | Runs the action `backup` of the bundle. |

## Take a stack down

`nemo down` uninstalls the installations, each one after those that depend on it.

| | After `nemo down` | To remove it too |
|---|---|---|
| Services, networks | Removed | |
| Volumes | Stay, with their data | `nemo down -v` |
| Images | Stay | `nemo down --rmi all` |
| Records, saved manifest | Stay | `nemo stack rm shop` |

- `nemo down api` uninstalls `api` alone.
- `nemo down` needs the manifest: it says where the stack is, and gives the secrets again.
- External networks and volumes always stay.
- If a bundle needs a credential to uninstall, give it again.

## Move a stack to another target

Give the new address in the manifest, then run `nemo up`. nemo installs the stack on the new target and leaves the former one as it is. At each `up`, it says what is still there and how to remove it:

```
warning: shop: the stack is also installed on swarm k2x9 at ssh://deploy@old.example.com (api, database): only swarm p7q1 will change
  To remove it from there: nemo down -f shop.yaml --host ssh://deploy@old.example.com --target swarm:k2x9
```

It is the same if the manifest gives no address and you change your docker context. The command then has `--context`.

- **The data does not move.** The volumes stay on the former target, and the new ones are empty. Copy the data before you remove the volumes with `--volumes`.
- `--target` protects you if the address now leads to another target, such as the new one: nemo then changes nothing.
- Read the address before you run the command: it comes from the records, and nemo sends the credentials of the stack there.
- `--host` uses the `tls` of the manifest, and not `DOCKER_CERT_PATH`. If the former target needs other files, or another orchestrator, give it in the manifest again and run `nemo down`.
- If the former target no longer exists, remove its records: `nemo stack rm shop --target swarm:k2x9 --force`. If the stack is not saved and its records are in a bucket, add `--records s3://...`.
- To move the records too, change `records` first and run `nemo up`, then change the address. With both changes at once, the records of the former target stay in the home, and `nemo up` does not mention it.
- To keep the same stack on several targets, give each one its own name, such as `shop-staging`, and there is no warning.

## Parameters

A parameter in the manifest goes to every bundle that declares it. An installation can have its own value. `--param` wins over both, for one command.

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: compose
remote: docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}
parameters:
  log-level: info
installations:
  - name: database
    bundle:
      version: 2.1.0
  - name: api
    bundle:
      version: 1.4.0
    parameters:
      log-level: debug
      replicas: 2
```

`nemo bundle inspect docker://registry.example.com/shop/api:1.4.0` lists the parameters of a bundle. A parameter that no bundle declares is an error, so a typing mistake does not go unseen.

The records keep the parameters in clear. If a parameter is a secret and its bundle does not say so, list it in `sensitive`:

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: compose
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
    parameters:
      webhook-url:
        env: WEBHOOK_URL
    sensitive:
      - webhook-url
```

## Credentials

The manifest gives the place of each secret, not the secret. nemo reads it when a command needs it.

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: compose
remote: docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}
credentials:
  - name: database-password
    source:
      env: DATABASE_PASSWORD
  - name: tls-key
    source:
      path: secrets/tls.key
  - name: api-token
    source:
      command: pass show shop/api-token
installations:
  - name: database
    bundle:
      version: 2.1.0
  - name: api
    bundle:
      version: 1.4.0
```

| Source | On the command line | Value |
|---|---|---|
| `env` | `--credential token=env:TOKEN` | The variable `TOKEN`. |
| `path` | `--credential tls-key=path:secrets/tls.key` | The content of the file. |
| `command` | `--credential token=command:pass show shop/token` | What the command prints. |

About `command`:

- nemo splits it on spaces and runs it without a shell. Quotes, pipes and `$VARIABLES` do not work. For these, write a script and give its path.
- nemo keeps the final newline. If the secret must not have one, use a command that prints none.
- What the command prints on its error output is not in the value. If the command fails, nemo shows it.

An installation can have its own `credentials`. They win over those of the stack.

## Overrides

An override changes the compose document of a bundle, for this stack only. It is itself a compose document:

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
    override: |
      services:
        http:
          deploy:
            replicas: 3
            resources:
              limits:
                memory: 512M
```

To keep it in its own file, write `file: PATH`:

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
    override:
      file: api.override.yaml
```

An override:

- cannot add a service, nor change `image` or `build`;
- cannot read a file of your machine: write the content in the override;
- can use `${VARIABLE}` only for a variable of the bundle. Write `$$` for a `$`;
- works only with bundles that nemo built.

If you need the same override everywhere, make it a parameter of the bundle.

## External installations

A bundle may need a database that you already have, for example a managed one. Declare it as external. nemo deploys nothing for it, and gives its outputs to the bundles that need them.

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: compose
installations:
  - name: database
    external:
      repository: registry.example.com/shop/database
      outputs:
        url:
          env: DATABASE_URL
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
```

- `repository` is the bundle that the service replaces. nemo uses it to find which dependency it satisfies.
- nemo does not check the version of an external service.
- If you make an installed bundle external, `nemo up` uninstalls it. Its volumes stay.

<a id="records-on-the-target"></a>

## Records

The records are what nemo remembers of a stack: for each installation, the bundle, the parameters, the outputs and the last runs. nemo needs them to know what to upgrade and what to uninstall.

One file has the records of a stack, with a part for each target. If you deploy `shop` on two clusters, an `up` on one does not touch what is recorded for the other. nemo knows a target by its own ID, so another address of the same target changes nothing. The records also have the last address of each target, without its password or its TLS files, to [show it when the stack moves](#move-a-stack-to-another-target).

By default, the records are in `~/.nemo`, on your machine. Another machine does not see them. Put them in a shared place if several people, or a pipeline, deploy the stack.

### In a folder

```yaml
schemaVersion: 1
name: shop
records: ./records
target:
  orchestrator: compose
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
```

The file is `./records/shop/stack.json`. The path must start with `./`, `../` or `/`. On a network disk, use one machine at a time: some network disks do not share the lock.

### In a bucket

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

nemo finds the access keys as the AWS tools do: `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, `AWS_PROFILE`, or `~/.aws`. It needs to read, write, delete and list the objects. For a store that is not AWS, add its address: `?region=us-east-1&endpoint=https://minio.example.com&use_path_style=true`.

> [!WARNING]
> **Writing the records is like running code on the target.** `nemo down` runs the installer that the records name. Give write access only to those who may deploy.
>
> **Reading the records shows the outputs of the bundles**, even the sensitive ones.

### The lock

Two commands cannot change the same stack at once. The second one waits, for one minute by default. `--lock-timeout 10m` changes this.

In a folder, a lock ends with its nemo. In a bucket, a killed nemo leaves its lock, and the next command shows the ID of the lock. Check that no nemo runs any more, then remove it:

```bash
nemo stack unlock shop 01JG3Q5T9W
nemo stack unlock -f shop.yaml 01JG3Q5T9W
```

The lock in a bucket needs a store that respects the header `If-None-Match` on a write. AWS S3 does. **A store that ignores this header gives no lock at all**, and nemo cannot see it. Check yours before you share the records.

### Move the records

- **From the home to another place**: add `records` to the manifest. The next `nemo up` or `nemo down` moves the records of its target. `nemo up --dry-run` moves nothing.
- **From one place to another**: change `records`, then run `nemo stack import shop.yaml`. nemo copies the records to the new place, and leaves the old ones. This works for a saved stack. If you only use `-f`, copy the `shop` folder yourself before the next `nemo up`.

## Coming from nemo 0.21

nemo is a new program. It does not read the records, the bundles or the manifests of 0.21.

1. Run `nemo down` with nemo 0.21. Do not use `--purge`: the volumes stay, and the new `nemo up` finds them.
2. If the stack is saved, still with nemo 0.21, run `nemo stack inspect shop > shop.yaml`, then `nemo stack remove shop`. The new nemo cannot read the saved manifest of 0.21, and does not replace it.
3. Install the new nemo and build your bundles again. It refuses those of 0.21.
4. Change the manifest as below, then run `nemo up -f shop.yaml`, or save it with `nemo stack import shop.yaml`.

| 0.21 | Now |
|---|---|
| no version | `schemaVersion: 1` |
| `target.configuration.host`, `.context`, `.tls`, `.images`, `.volumes` | The same keys directly under `target` |
| `records: home` | Remove the line |
| `records: target` | A folder, or `s3://BUCKET/PREFIX` |
| `installer.kubernetes.kubeconfig: PATH` | `kubeconfig` with a source: `path: PATH` |
| `installer.kubernetes.namespace` left out | Required |
| A dependency that is not in `installations` | Add it: nemo no longer adds it for you |
| A parameter or a credential that no bundle declares | Remove it: it is now an error |

`images` still takes `registry` or `load`, and `bundle` still takes `version`, `repository` or `file`. `file` now also takes `oci:PATH`.

| 0.21 | Now |
|---|---|
| `nemo stack list`, `nemo stack remove` | `nemo stack ls`, `nemo stack rm`. The old names still work. |
| `nemo installation list`, `nemo installation show` | `nemo installation ls`, `nemo installation inspect` |
| `nemo installation install -f BUNDLE` | `nemo installation install NAME --bundle ADDRESS`. `-f` is now the manifest. |
| `nemo down --purge` | `nemo down -v --rmi all` |
| `nemo up --purge` | Gone. Use `nemo down -v`. |
| `--json` | `--format json`. The JSON is different. |
| `--force` on `up`, `down` and `installation` | Gone. `nemo stack rm --force` has another meaning. |
| `--debug`, `--log-level` | Gone |
| `--kubernetes-namespace` | `--namespace` |
| `--volumes FILE` on `installation install` | Gone. Write the types in the manifest, under `target.volumes`. |
| `nemo logs -f` | `nemo logs --follow`. `-f` is now the manifest. |
| `nemo logs INSTALLATION SERVICE` | `nemo logs SERVICE --installation INSTALLATION` |

nemo 0.21 made a Swarm of a Docker that was not one. The new nemo does not: run `docker swarm init` yourself.

If `nemo up` says that a volume of 0.21 has another declaration, its driver or its options are not the same as before. Give the former ones in [`volumes`](../reference/manifest.md#volumes).
