# How it works

nemo is one command, which runs on your machine or in a pipeline. There is no server. For each bundle to install, nemo runs the installer of the bundle, and the installer creates the services. In the bundles that nemo builds, this installer is **gill**.

## Building a bundle

```mermaid
flowchart LR
    compose["compose.yaml<br/>with x-nemo-bundle"] --> build{{"nemo bundle build"}}
    images["images<br/>in a registry or a folder"] --> build
    gill["gill"] --> build
    build --> bundle[("bundle with its images<br/>in a registry or a folder")]
```

```bash
nemo bundle build -f compose.yaml \
  --image shop-api:latest=docker://registry.example.com/build/shop-api:1.4.0 \
  -o docker://registry.example.com/shop/api
```

nemo reads the compose files and:

1. makes a parameter of each variable, and a credential of each secret that is read from a variable;
2. finds each image at the address that `--image` gives, and notes its digest;
3. adds gill;
4. writes the bundle and copies all its images to the same place.

nemo does not build images. It also refuses a compose file that reads other files, such as `env_file`, because a bundle does not contain files. Without `-o`, nemo only writes `bundle.json`, which does not have the images.

See [Writing bundles](guides/bundles.md).

## Bringing a stack up

```mermaid
sequenceDiagram
    autonumber
    participant You
    participant nemo
    participant Records
    participant Target
    You->>nemo: nemo up
    nemo->>nemo: read the manifest
    nemo->>Records: lock and read
    nemo->>nemo: read the bundles
    nemo->>Target: finish the runs that were killed
    nemo->>Target: read the networks, the volumes and the images
    nemo->>nemo: make the plan and check it
    nemo->>Target: load the images, create the networks and the volumes
    par each installation, after its dependencies
        nemo->>Records: the run starts
        nemo->>Target: run the installer
        Target-->>nemo: progress, outputs, result
        nemo->>Records: how the run ended
    end
    nemo->>Target: uninstall what left the manifest
    nemo->>Records: unlock
```

### Prepare

nemo locks the records, so that two commands cannot change the same stack at once. The second one waits, for one minute by default (`--lock-timeout`).

nemo then reads the bundles that the manifest lists. A dependency must be in the manifest too: nemo does not add it for you. If `api` needs `database` and the stack has no `database`, nemo says so and stops.

### Finish the runs that were killed

An installer does not need nemo to continue. If nemo is killed, or loses the network, the installer ends its work on the target. The next `up` or `down` waits for it if it still runs, then reads its result and records it.

Ctrl-C is different: nemo stops the installers, records it, and exits. A second Ctrl-C kills nemo.

### Plan and check

nemo compares the manifest, the records and the target, and makes the plan. It checks among others that:

- each credential and each required parameter has a value;
- each dependency has a version that the bundle accepts;
- two installations do not have a service of the same name;
- the target can run what the bundles ask for.

All the problems are reported together, and nothing has changed yet. `nemo up --dry-run` stops here and prints the plan.

### Apply

The plan is a list of actions, each with those that it waits for:

1. The networks, the volumes and the images come first.
2. An installation starts when its dependencies are installed. Installations that do not depend on each other run at the same time, up to 10 actions at once. `--parallel` changes this number.
3. What left the manifest is uninstalled after the rest. If a new installation takes over the name of one of its services, it is uninstalled before.
4. Networks that nothing uses any more are removed.

For each installation, gill:

1. pulls the images that are missing. On a Swarm, the nodes pull them;
2. removes the services that the bundle does not have any more;
3. creates or updates the services, in the order of `depends_on`;
4. waits until they are ready, and reports an error if they are not.

A service with a health check is ready when it is healthy. A service without one must stay up for 5 seconds. A job, such as a migration, must end with success.

nemo writes each run in the records when it starts and when it ends. The records keep the last 10 runs of each installation. `history` in the manifest changes this number.

If an installation fails, those that depend on it do not run. The others continue. nemo shows the error and exits with a status that is not zero. Correct the problem and run `nemo up` again.

### An installation that did not change

`nemo up` runs the installer of every installation, even if nothing changed. gill compares each service with what the bundle asks for, and leaves alone those that are the same. They are not restarted, and nemo shows them as unchanged.

- **It costs** the time to start one container for each installation, and to compare.
- **It repairs** what somebody changed by hand. If you removed a container of `api`, `nemo up` creates it again.
- **Jobs run again** at every `nemo up`. Write them so that a second run does no harm.

To restart services that did not change, use `nemo up --force-recreate`. To go faster while you work on one bundle, name it: `nemo up api`.

### Images after an upgrade

nemo does not remove the images of the previous version. Use the tools of Docker, such as `docker image prune`, when you need the space.

## Networks and volumes of the stack

Bundles often have to share a network: `api` must reach `database`. There are three cases.

**The default network.** Services that name no network are all on the default network of the stack, `shop_default`, whatever their bundle. For many stacks, this is enough.

**A named network or volume.** If two bundles give the same `name` to a network or to a volume, it is one object, which belongs to the stack:

```yaml
networks:
  backend:
    name: shop-backend
```

**A network or a volume in the manifest.** The manifest can also list it, by the key that the bundles use, and change its settings:

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: compose
networks:
  backend:
    internal: true
remote: docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}
installations:
  - name: database
    bundle:
      version: 2.1.0
  - name: api
    bundle:
      version: 1.4.0
```

If two bundles have the same key, but no name, and the manifest does not list it, nemo refuses: they may mean two different things. It also refuses two declarations that do not agree.

nemo itself creates the networks, and the volumes that are named or listed in the manifest. It does so before the installations that use them. gill creates the volumes that belong to one bundle.

If the declaration of a network changes, nemo creates the network again and puts the services of the stack back on it. nemo never does this with a volume, because the data would be lost: it refuses the change and tells you what to do.

## Taking a stack down

`nemo down` uninstalls the installations of the stack, each one after those that depend on it. It uses the bundles that are recorded, not those of the manifest: they know what they installed. It still needs the manifest, which says where the stack is and gives the secrets again.

| After `nemo down` | To remove it too |
|---|---|
| The services and the networks are removed | |
| The volumes stay, with their data | `nemo down --volumes`, or `-v` |
| The images stay | `nemo down --rmi all`. An image that is still in use stays |
| The records and the saved manifest stay | `nemo stack rm shop` |

External networks and volumes always stay: nemo did not create them.

`nemo down api -v` uninstalls `api` alone and removes its own volumes. The volumes of the stack stay as long as the stack has another installation.

## What nemo writes, and secrets

```
~/.nemo/current                    the name of the current stack
~/.nemo/shop/manifest.yaml         the manifest, if you saved it
~/.nemo/shop/records/stack.json    the records
```

If the manifest gives another place in `records`, `stack.json` is in the folder `shop` of that place.

nemo reads the secrets when a command needs them, and does not write them:

- For a credential or a sensitive parameter, the records have a salted digest. It tells nemo that the secret changed, not what it is.
- In what the installers print, nemo replaces the secrets of the run.
- For each target, the records have the last address, without its password. nemo shows it, and never connects to it by itself.
- `nemo up` uses the logins of `docker login` to pull images, and does not record them.

While an installer runs, its container or its job has the secrets that it needs. nemo removes it at the end of the run.

Two things are written as they are:

- **The outputs of the bundles**, even the sensitive ones, because other bundles and `nemo installation outputs` read them. nemo hides the sensitive ones when it lists them.
- **What you write in the manifest itself**. For a secret, use `env`, `path` or `command` as the source, not `value`.

So protect the records as you protect a secret. In a folder, only your user can read the file. In a bucket, limit who can read it.

## Labels

Everything that nemo and gill create has labels. The main ones are:

| Label | Value |
|---|---|
| `io.nemo.stack` | The stack: `shop` |
| `io.nemo.installation` | The installation: `api`. The networks and the volumes of the stack do not have it |
| `io.nemo.service` | The service in the compose file: `http` |
| `io.nemo.version` | The version of the bundle |
| `io.nemo.hash` | A hash of the declaration, to see what changed |

nemo finds its objects with these labels. It refuses to take a network or a volume that exists and does not belong to the stack.

The labels of Docker are there too, so `docker compose ls`, `docker compose -p shop ps` and `docker stack ps shop` show the stack.

## Where the installers run

By default, an installer runs as a container on the Docker of the target. gill uses the Docker socket of the target. nemo removes the container once it has recorded the result.

```mermaid
flowchart LR
    subgraph default["driver: docker (default)"]
        n1["nemo"] --> d1
        subgraph d1["Docker of the target"]
            g1["gill"] --> s1["services"]
        end
    end
    subgraph job["driver: kubernetes"]
        n2["nemo"] --> k2
        subgraph k2["Kubernetes cluster"]
            g2["gill, in a job"]
        end
        g2 -- "tcp:// with TLS" --> s2["Docker of the target"]
    end
```

An installer can also run as a job of a Kubernetes cluster. The services do not move: gill reaches the Docker of the target from the cluster. Use it when the installers must not run on the target. nemo itself must still reach the target and the cluster.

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
  kubernetes:
    namespace: deployments
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
```

An action of gill may last 5 minutes. The parameter `nemo-timeout` changes this. Any installer, gill or another, is stopped after one hour. `installer.deadline` in the manifest changes this.
