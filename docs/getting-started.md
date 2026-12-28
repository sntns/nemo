# Getting started

This guide builds two bundles from their compose files, and deploys them as a stack on the Docker of your machine.

You need a running Docker, and an internet connection to read two public images.

## 1. Install nemo

```bash
brew install sntns/tap/nemo
```

The [README](../README.md#install) gives the other ways. Check it with `nemo --version`.

## 2. Get the example

```bash
git clone https://github.com/sntns/nemo
cd nemo/examples/hello
```

It has two compose files, each with an `x-nemo-bundle` block that names the bundle:

- [`nginx/compose.yaml`](../examples/hello/nginx/compose.yaml) is a web page. It uses the variable `${REGION}`, and a secret that is read from the variable `TOKEN`.
- [`whoami/compose.yaml`](../examples/hello/whoami/compose.yaml) is a service that says who it is. It needs the bundle `nginx`.

## 3. Build the bundles

```bash
nemo bundle build -f nginx/compose.yaml \
  --image nginx:1.27-alpine=docker://nginx:1.27-alpine -o oci:build/nginx.oci
nemo bundle build -f whoami/compose.yaml \
  --image traefik/whoami:v1.10=docker://traefik/whoami:v1.10 -o oci:build/whoami.oci
```

Each command writes a bundle and its images in a folder:

- `--image` says where to read each image of the compose file. The bundle keeps its digest, so it always runs this exact image.
- The variable `REGION` becomes the parameter `region` of the bundle, and the secret its credential `token`.

## 4. Save the stack

The manifest [`stack.yaml`](../examples/hello/stack.yaml) says what to deploy, and where:

```yaml
schemaVersion: 1
name: hello

target:
  orchestrator: compose   # deploy with Compose
  images: load            # nemo loads the images in Docker, without a registry
  volumes:
    data:                 # what a volume of the type "data" is here
      driver: local

remote: oci:build/{{ .Component }}.oci   # where the bundles are

parameters:
  region: eu5             # for every bundle that has this parameter

installations:
  - name: nginx
    bundle:
      version: 1.0.0
    credentials:
      - name: token
        source:
          env: HELLO_TOKEN   # read when nemo needs it, and never written
  - name: whoami
    bundle:
      version: 1.0.0
```

```bash
nemo stack import --yes stack.yaml
```

nemo saves the manifest, and makes this stack the current one: the next commands need no `-f`. Without `--yes`, nemo first opens the manifest in its editor.

## 5. Deploy it

```bash
export HELLO_TOKEN=s3cret
nemo up
```

On a terminal, nemo shows a view of the installations that changes as they progress. In a pipeline, or with `--progress plain`, it prints a line for each change:

```console
$ nemo up --progress plain
...
23:40:33 plan: network hello_default: create
23:40:33 plan: hello: load 3 images that the target does not have
23:40:33 plan: nginx: install
23:40:33 plan: whoami: install
...
23:40:34 nginx: installing
23:40:36 nginx: volume hello_cache done: created
23:40:41 nginx: service web done: 1/1 running (5s)
23:40:41 nginx: installed (7s)
23:40:41 whoami: installing
23:40:46 whoami: service whoami done: 1/1 running (5s)
23:40:46 whoami: installed (5s)
23:40:46 hello: up: 6 done (14s)
```

`nginx` is installed first, because `whoami` needs it. Now try them:

```console
$ curl localhost:8080
hello from nemo in eu5
$ curl localhost:8080/token
s3cret
```

## 6. Look at it

```console
$ nemo status
INSTALLATION  VERSION  LAST RUN           WHEN                 SERVICES  STATE
nginx         1.0.0    install succeeded  2026-12-28 23:40:41  1/1       Ready
whoami        1.0.0    install succeeded  2026-12-28 23:40:46  1/1       Ready

hello is ready: 2 installations, 2 services ready.
```

```bash
nemo status --all                    # with every service
nemo logs web --follow               # the logs of the service web
nemo installation runs nginx         # what was done to nginx, and when
```

## 7. Change it

```bash
nemo stack set --param region=eu6
nemo up --dry-run                    # what would change, and why
nemo up
curl localhost:8080                  # hello from nemo in eu6
```

Only the web page is restarted: `whoami` does not use the region. If you remove an installation from the manifest, the next `nemo up` uninstalls it.

## 8. Remove it

```bash
nemo down --volumes --rmi all
```

`nemo down` uninstalls `whoami`, then `nginx`. The volumes and the images stay, unless you ask to remove them with `--volumes` and `--rmi all`.

## Next

- [Concepts](concepts.md): the words of nemo.
- [Writing bundles](guides/bundles.md): make bundles of your own compose files.
- [Targets](guides/targets.md): deploy to another machine, or to a Swarm.
- [Continuous delivery](guides/ci.md): deploy from a pipeline.
