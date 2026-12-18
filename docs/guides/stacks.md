# Managing stacks

A stack is the set of bundles deployed together on one target, with their settings. This guide covers writing a stack's manifest, keeping it with nemo, giving it parameters and credentials, and bringing it up and down.

## The manifest

A manifest is a YAML or JSON file:

```yaml
name: shop

target:
  orchestrator: swarm
  configuration:
    host: ssh://deploy@prod-1.example.com

remote: "docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}"

parameters:
  domain: shop.example.com
  log-level: info

credentials:
  - name: tls-certificate
    source: { path: /etc/shop/tls/fullchain.pem }
  - name: tls-key
    source: { path: /etc/shop/tls/privkey.pem }

installations:
  - name: database
    bundle: { version: 2.1.0 }
    credentials:
      - name: database-password
        source: { env: SHOP_DATABASE_PASSWORD }
  - name: api
    bundle: { version: 1.4.0 }
    parameters:
      log-level: debug          # over the stack's
  - name: frontend
    bundle: { version: 1.4.0 }
```

The [manifest reference](../reference/manifest.md) lists every field. The [targets guide](targets.md) covers the `target` block.

## Where the bundles are

Each installation names its bundle in one of three ways:

| `bundle` | Means |
|---|---|
| `{ version: 1.4.0 }` | The stack's `remote` locates it, from the installation's name and this version. |
| `{ repository: registry.example.com/shop/api, version: 1.4.0 }` | A bundle in a registry, as other CNAB tools reference it. |
| `{ file: api/bundle.json }` | A bundle file, relative to the manifest. Its images must already be where the bundle says. |

The `remote` is a template of the bundle's location, with `{{ .Component }}` for the installation's name and `{{ .Version }}` for its version:

| `remote` | For |
|---|---|
| `docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}` | Bundles published to a registry. |
| `oci:/srv/bundles/{{ .Component }}.oci` | Bundles in OCI layout directories: a local build, a delivery on a disk. A relative path is relative to the manifest. |

Giving versions alone and a `remote` keeps one manifest for every environment: the CI imports it with the remote of its build, production with the registry's.

```bash
nemo stack import deploy/shop.yaml --remote "oci:$PWD/build/bundles/{{ .Component }}.oci"
```

## Parameters

A bundle declares its parameters; the stack gives them values. The stack's `parameters` go to every installation whose bundle declares a parameter of that name, and an installation's own `parameters` override them. A parameter a bundle does not declare is not passed to it.

So one `domain` parameter at the stack level reaches every bundle that needs a domain, and only those.

The manifest gives each installation all its parameters, at every `nemo up`: a parameter the manifest no longer gives goes back to the bundle's default, rather than keeping the value of the last run. `nemo installation upgrade` alone keeps the parameters it is not given.

## Credentials

Credentials are given by their **source**, never by their value. nemo reads the value when an action runs, hands it to gill for that action only, and keeps only the source.

| Source | Value | Example |
|---|---|---|
| `path` | The content of a file. `$VARIABLES` are expanded. | `{ path: $HOME/.shop/tls.key }` |
| `env` | An environment variable of the shell that runs nemo. | `{ env: SHOP_DATABASE_PASSWORD }` |
| `command` | The output of a command. It runs without a shell: write a script for pipes. | `{ command: "pass show shop/tls-key" }` |
| `value` | The value itself, written in the manifest. For values that are not secret. | `{ value: "public-key-id" }` |

The records keep a `value` source without its value, as they keep the others without theirs: `nemo up` gives it from the manifest at each install and upgrade, and an action on one installation, such as `nemo installation upgrade web`, takes it from the stack's manifest when nemo has it, else is given it again with `--credential`, or stops and says so. `nemo down` needs none: the bundles nemo builds read their credentials to install and upgrade only. The runs recorded before nemo 0.6 keep the values they were given.

As with parameters, the stack's `credentials` go to every installation whose bundle declares them, and an installation's own override them. A credential the bundle requires but the stack does not give stops the action before it starts.

On the command line, a credential is `NAME=SOURCE:VALUE`:

```bash
nemo stack set --credential tls-key=path:/etc/shop/tls/privkey.pem
nemo stack set --credential database-password=env:SHOP_DATABASE_PASSWORD
```

A relative `path` is made absolute, from the manifest's directory when imported, from the current directory with `nemo stack set`.

## Overrides

Parameters and credentials give values to what a bundle declares. What differs between environments in shape, not in value, goes in an **override**: a compose document the installation carries in the manifest, which gill fuses into the bundle's compose, last, as `docker compose -f compose.yaml -f override.yaml` does.

Say a `proxy` bundle serves TLS from a default certificate. Production obtains its certificates from an ACME server, by a DNS challenge at its DNS provider:

```yaml
credentials:
  - name: dns-provider-secret
    source: { env: DNS_PROVIDER_SECRET }

installations:
  - name: proxy
    bundle: { version: 2.0.0 }
    override: |
      services:
        proxy:
          environment:
            ACME_DNS_PROVIDER: example-dns
            ACME_DNS_PROVIDER_SECRET_FILE: /run/secrets/dns-provider-secret
          secrets: [dns-provider-secret]
      secrets:
        dns-provider-secret:
          environment: DNS_PROVIDER_SECRET
```

- **In a file**: `override: { file: overrides/proxy.yaml }` reads the document from a file, relative to the manifest, at each action given the manifest: one file per bundle keeps the manifest short, and an editor checks each file against the compose schema. The records keep the document, not the path.
- **Merging** follows compose: mappings, such as `environment` or `labels`, merge key by key; `command` and `entrypoint` are replaced whole; lists such as `secrets`, `ports` or `volumes` are merged. `!reset` removes what the bundle sets, `!override` replaces it without merging.
- **What it can't change**: the image of a service, pinned by the bundle, nor add a service, which would need one. gill refuses them, and `nemo up` validates every bundle with its override before it installs the first.
- **Secrets**: a secret or a config of the override reads its content from a variable, as the bundle's do. A variable that is neither a parameter nor a credential of the bundle comes from the stack's credential of its name in lowercase with dashes, `DNS_PROVIDER_SECRET` from `dns-provider-secret`: nemo gives the bundle that credential, and that one alone. Its value never reaches the service's specification: only its secret file does.
- **Other values** are written in the override as they are: an override is the stack's, written for its environment.
- **Records**: the override goes to gill as the `nemo-override` parameter, and is recorded with the run's parameters. Removing it from the manifest takes it off at the next `nemo up`.

An override has the trust of the stack: like the manifest, it decides what runs, ports and mounts included. A bundle built by nemo 0.10 or before can't take one: build it again.

## External installations

A bundle can be provided outside the stack: a managed database instead of the `database` bundle the `api` requires. The installation is then **external**: nemo deploys nothing for it, and the stack gives the outputs the bundles that require it read.

```yaml
installations:
  - name: api
    bundle: { version: 1.4.0 }
  - name: database
    external:
      outputs:
        uri: { env: SHOP_DATABASE_URI }
```

- **Its outputs** are read as credentials are, from `env`, `path`, `command` or `value`, once per `nemo up`: the `api` reads `database-uri` from the output `uri` of `database` ([outputs](bundles.md#outputs)), the managed one's here. An output a dependant reads that the stack does not give stops `nemo up` before it starts.
- **Its dependants** are satisfied: nemo neither checks its version, it has none, nor looks for the `database` bundle. It has no bundle, parameters, credentials or override.
- **Switching**: an installation nemo installed that becomes external is uninstalled at the next `nemo up`, once the others are done; its volumes stay, unless `--purge`. Back to a bundle, nemo installs it again.

`nemo up database` refuses an external installation, which has nothing to act on.

## Keeping stacks

nemo keeps stacks by name in its home directory, `~/.nemo` (or `$NEMO_HOME`), and one of them is the **current stack**: commands act on it unless given `--stack NAME`. With shell completion (`nemo completion --help`), Tab completes the names of the stacks, of their installations and of their services.

| Command | Does |
|---|---|
| `nemo stack create [NAME]` | Opens the editor on a new stack, and keeps it. |
| `nemo stack edit [NAME]` | Opens the editor on a stack nemo keeps, on its review. |
| `nemo stack import FILE` | Keeps a manifest written elsewhere. In a terminal, the editor opens on its review first; `--yes` keeps it as it is. `--name` renames the stack, `--remote` sets where its bundles are, `--format yaml\|json` chooses how it is kept. |
| `nemo stack list` | Lists the stacks, the current one marked with `*`. |
| `nemo stack use NAME` | Makes a stack the current one. |
| `nemo stack inspect [NAME]` | Prints a stack's manifest. |
| `nemo stack set [NAME]` | Changes a stack's remote, parameters (`--param NAME=VALUE`) or credentials (`--credential NAME=SOURCE:VALUE`). |
| `nemo stack remove NAME` | Forgets a stack, its manifest and its installations' records. Only once nothing of it is installed. A stack whose records are on its target is only forgotten here: its records stay there. |

### Records on the target

nemo keeps the records of a stack's installations, their state and every action run on them, with its manifest in its home. A stack deployed from a CI job, or by several people, keeps them on its target instead, with `records: target` in its manifest: every home that imports the manifest then sees the same installations. `nemo status` on a laptop shows what the CI deployed, and an upgrade from there upgrades the same installations.

They are in a volume of the target, `nemo-records-<stack>`, which nemo creates the first time. nemo reaches it through a container that never starts, of an empty image it makes on the target, `nemo-records:1`: Docker copies the records in and out of it over the connection nemo already has, with nothing running and no port open.

The volume is local to the Docker nemo reaches, unless the target has a [volume type](targets.md#volume-types) `records`. On a swarm of several managers, give it one on a storage they all mount, as the volumes of the bundles' data are: whichever manager nemo reaches, through `tcp://10.1.0.10:2376` or `tcp://10.1.0.11:2376`, makes the volume of the same storage and finds the same records.

```yaml
records: target
target:
  orchestrator: swarm
  configuration:
    host: tcp://10.1.0.10:2376
    volumes:
      records:                      # {{.Name}} is nemo-records
        driver: local
        options: { type: nfs, o: "addr=10.0.0.20,rw,nfsvers=4", device: ":/exports/{{.Stack}}/{{.Name}}" }
        provision:
          directory: "{{.Stack}}/{{.Name}}"
          volume:
            driver: local
            options: { type: nfs, o: "addr=10.0.0.20,rw,nfsvers=4", device: ":/exports" }
```

Whoever reaches the target can write these records, as anything on it. They hold data alone: what is installed, from which bundle, with which parameters, and what each action did. Where the target is and how to reach it, the installer, the override and where each credential comes from are the manifest's, at every action: nemo writes no credential or TLS source in these records, and reads none back. An action on an installation without its bundle, `nemo down` or `nemo installation upgrade web`, runs nemo's own copy of the bundle the manifest gives, when it is the one installed. Else it runs the bundle the records keep, to uninstall an installation the manifest no longer has for instance, from the images already on the target: it gets the credentials the command gives alone, none of `docker login`, no image is loaded for it, and the `kubernetes` driver does not run it: give it its bundle with `--file`.

Without it, reach a swarm of several managers through the same one: each keeps its own volume. A stack whose target gets the type moves its records to it at its next write, on each Docker that has the volume: nemo copies them out, recreates the volume of the type, and copies them in. When the storage has records of the stack already, which a write through another manager moved there, they are the stack's: nemo keeps the volume's in a local directory, which it names, and stops.

One nemo writes a stack at a time: on a swarm manager, the one writing creates a Swarm config named after the stack, which the whole swarm keeps unique; elsewhere, a container named after it. Another nemo writing it meanwhile stops, the stack busy. A nemo killed while writing leaves it; `docker config rm nemo-records-<stack>`, or `docker rm nemo-records-<stack>`, on the target frees the stack, as nemo says. Reading never waits.

A stack Terraform manages refuses to be written by nemo, which says so: `up`, `down` and the actions on its installations change it only with `--force`, which Terraform undoes at its next apply. Reading it works as for any stack.

### The editor

`nemo stack create`, `nemo stack edit` and `nemo stack import` share an editor that takes the terminal, one question at a time. The steps run left to right at the top, each marked complete (✓), incomplete (!) or not reached yet:

1. **Bundles**: where they are, a directory of OCI layouts or a registry, then which ones and their version. A registry and namespace is given as `REGISTRY/NAMESPACE`: `registry.example.com/shop` for bundles pushed as `registry.example.com/shop/NAME:VERSION`, from which the editor writes the stack's remote, `docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}`.
2. **Target**: which Docker it is, the environment's (`DOCKER_HOST`, the current docker context, or the local socket), an address or a docker context; the orchestrator; how images reach the target; and what each volume type the bundles use is made of: Docker's own local volumes, a directory of the host each, or a directory of an NFS export each, as [the targets guide](targets.md#volume-types) writes them. A type written otherwise in the manifest is kept as it is.
3. **Parameters**: each parameter the bundles declare, with the description and the default their authors wrote.
4. **Credentials**: each credential, where it is read from (a file, an environment variable, a command, or its value), then the file, variable, command or value itself.
5. **Review**: the whole stack, what is missing marked `!`. Each line opens the step that changes it; the last saves the stack. Each installation shows the values the manifest gives it of its own, over the stack's; they are changed in the manifest. A review taller than the terminal shows the lines around the cursor, and how many it leaves out above and below.

Enter goes on, shift+tab goes back, esc quits without saving. `edit` and `import` open on the review.

## Bringing a stack up

```bash
nemo up                           # the current stack
nemo up --stack shop              # another stack nemo keeps
nemo up -f deploy/shop.yaml       # a manifest nemo does not keep
```

`nemo up` brings the target to the manifest:

1. It locates every bundle, resolves the dependencies the stack does not list, and checks that every dependency's version satisfies the ranges its dependant accepts. Nothing is touched if one does not.
2. It plans every installation: it reads its credentials, once, and renders its compose project to know what it declares on the target. Installations that declare the same network or volume, or the same Swarm config or secret, share it. Nothing is touched if two installations declare the same service or publish the same port, if they make one volume with other options, or if a credential can't be read.
3. It runs every bundle's `validate` action, with what it would install it with: gill checks the bundle against the target, such as a service name too long for Swarm or a compose option Swarm does not support, and changes nothing. Nothing is touched if one fails. A bundle built by nemo 0.2 or before can't be checked: it is checked when its turn comes, as it installs.
4. It installs the installations that are not installed, and upgrades those that are: each starts as soon as those it depends on are done, beside the others that can. An object installations share has an installation of its own, `network.NAME`, `volume.NAME`, `config.NAME` or `secret.NAME`, whose bundle declares it alone, with no service, with gill and the nemo-* parameters of the first bundle that declares it: it comes first, and its users wait for it, the other installations don't. It runs again only when its declaration changes. An upgrade with nothing changed is quick: gill keeps every container or service whose specification did not change.
5. It uninstalls the installations of the stack that the manifest no longer lists, dependants first, and a shared object's installation after its users, or once they no longer share it. Their volumes stay, unless `--purge`; with it, a volume an installation the stack keeps still uses stays too.

For example, in a stack whose five bundles `a` to `e` have no dependencies, where `a` and `b` share the network `shop_mesh`: `network.shop_mesh`, `c`, `d` and `e` start together, `a` and `b` once the network is there. On `nemo down`, the five go together, and `network.shop_mesh` once `a` and `b` are gone.

Once an action fails, it starts no other, and lets those under way end. Fix the cause, and run `nemo up` again: it starts over from the manifest.

### One installation at a time

After rebuilding one component, bring that installation alone up to date:

```bash
nemo up api
nemo up api frontend
```

With installation names, `nemo up` acts on those alone, as the manifest describes them, plus any of their dependencies that are not installed yet. It uninstalls nothing.

### Dependencies

A bundle declares the bundles it requires, with version ranges. When the stack lists them, nemo checks their versions against the ranges and installs them first. When it does not, nemo looks for them at the stack's `remote`, at the version of the bundle that requires them, which is how bundles built or delivered together are found; else it pulls them from the repository the dependency names, at the highest version its ranges allow.

## Taking a stack down

```bash
nemo down                 # the current stack
nemo down --purge         # and its volumes and images
nemo down --stack shop
```

`nemo down` uninstalls every installation of the stack, dependants first. It reads what to remove from nemo's records, so it needs no manifest and no bundle at hand. An installation whose install failed is uninstalled too, since it may have left part of its services on the target. Volumes and images stay unless `--purge`: the next `nemo up` finds the data where it was, and the images on every machine.

## Reading what happened

| Command | Shows |
|---|---|
| `nemo status` | Each installation, its version, its last action, and how many of its services run. Installations not ready are unfolded; `-a` unfolds all. Then each network, volume, config and secret they declare, with those that use it. |
| `nemo logs [INSTALLATION [SERVICE]]` | The logs of the stack's services, one installation's, or one service's. `-f` follows them, `-n` limits the lines. |
| `nemo installation list` | The installations of the stack, their version, their last action. |
| `nemo installation show NAME` | An installation's bundle, target, parameters and credential sources. |
| `nemo installation runs NAME` | Every action run on an installation, when, with which version, and how it ended. |
| `nemo installation outputs NAME [OUTPUT]` | The outputs of an installation's bundle, or one output's raw value for scripts. |

Each of them prints JSON with `--json`, except `logs`.

## Without a manifest

`nemo installation install`, `upgrade` and `uninstall` run one action on one bundle, with flags for everything the manifest would say. They are the steps `nemo up` and `nemo down` are made of: use them for a one-off bundle, or in a script that drives each step itself.

```bash
nemo installation install -f docker://registry.example.com/tools/backup:1.0.0 \
  --stack ops --orchestrator compose --param schedule="0 3 * * *"
nemo installation upgrade backup --param schedule="0 4 * * *"   # the rest is kept from the last run
nemo installation uninstall backup
```
