# Use cases

Each section describes a situation, what nemo does for it, and the commands. If your application is one compose file on one machine, Docker Compose is enough: see [Comparison](comparison.md).

## The whole application on a developer's machine

Your application is ten compose files: databases, APIs, workers, a gateway. To run all of it, a developer follows a page of instructions.

With nemo, each part is a bundle and the application is one manifest in your repository. `nemo up` starts everything in the right order. After a change in `api`, the developer builds this bundle again and upgrades it alone.

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: compose
  images: load
remote: oci:build/{{ .Component }}.oci
installations:
  - name: database
    bundle:
      version: 2.1.0
  - name: api
    bundle:
      version: 1.4.0
```

```bash
nemo up -f dev.yaml                          # everything, dependencies first
nemo up api -f dev.yaml                      # api alone
nemo status -f dev.yaml                      # what is ready, and what is not
nemo logs -f dev.yaml --installation api --follow
nemo down -f dev.yaml                        # stop everything, keep the data
```

`images: load` sends the images from the folder to the Docker of the target. You need no registry.

## A test environment for each change

You want to test each pull request against the real application, then remove everything.

The pipeline saves the manifest under a name of its own, brings the stack up, runs the tests and removes the stack with its data. `nemo up` ends when the services are ready, so the tests can start at once.

```bash
nemo stack import deploy/test.yaml --name "pr-$PR_NUMBER" --yes
nemo up --format json > result.json
./run-tests.sh
nemo down -v
```

On one Docker, two stacks cannot publish the same port. Make the port a parameter, or give each stack its own machine. See [Continuous delivery](guides/ci.md).

## The same application at many sites

You run the application on one machine in each shop or each factory. Each site has its own settings and maybe its own version.

Each site is a stack with its own manifest. nemo reaches the machine over SSH, and the machine only needs Docker. To upgrade a site, change the version in its manifest and run `nemo up`.

```yaml
schemaVersion: 1
name: shop-lyon
target:
  orchestrator: compose
  host: ssh://deploy@lyon.example.com
records: s3://shop-deployments/records
remote: docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}
parameters:
  site: lyon
installations:
  - name: database
    bundle:
      version: 2.1.0
  - name: api
    bundle:
      version: 1.4.0
```

```bash
nemo up -f sites/lyon.yaml
nemo installation ls -f sites/lyon.yaml          # the versions of this site
nemo installation runs api -f sites/lyon.yaml    # its last runs
```

nemo works on one stack at a time: for all the sites, write a loop.

## Production on a Docker Swarm

You deploy with `docker stack deploy`. You write the order of the stacks yourself, and you check yourself that each deployment worked.

nemo deploys the bundles that you use with Compose on a Swarm too. It follows the dependencies, waits until the tasks run and stay up, and fails if they do not. A changed config or secret restarts the services that use it.

The target gives the storage. This one makes the volumes of type `data` on an NFS server, where a folder must exist for each volume:

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
  host: ssh://deploy@manager.example.com
  volumes:
    data:
      driver: local
      options:
        type: nfs
        o: addr=nfs.example.com,rw
        device: ":/exports/{{.Stack}}/{{.Name}}"
remote: docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}
installations:
  - name: database
    bundle:
      version: 2.1.0
```

If the Swarm has several nodes, they must pull the images from a registry: `images: load` is refused. See [Targets](guides/targets.md).

## A site with no network

The site has no internet access and no registry.

Copy the bundles to a disk. Each one has all its images, and gill. On the site, `target.images: load` in the manifest sends the images to Docker.

```bash
# where there is a network
nemo bundle copy docker://registry.example.com/shop/api:1.4.0 oci:/media/usb/api.oci

# on the site
nemo stack import /media/usb/shop.yaml --yes --remote "oci:/media/usb/{{ .Component }}.oci"
nemo up
```

See [Offline sites](guides/offline.md).

## Software that your customers install

Your customers install your application on their own machines, with their own domain, certificates and passwords.

You publish the bundles. The customer runs `nemo stack create`: an editor asks where the bundles are, which ones to install and on which target. Then it asks for the parameters and the credentials that the bundles declare. You can also send a manifest, and the customer completes it with `nemo stack import`.

```bash
nemo stack create shop
nemo up
nemo installation ls    # the versions, for your support
```

## Bundles of other tools, on Kubernetes

Some parts of your system run on Kubernetes, and are packaged with another CNAB tool such as [Porter](https://porter.sh).

nemo can deploy these bundles as a stack: one manifest, one order, one place for the records. The installer of each bundle does the work in the cluster. Here, it runs as a job of the same cluster:

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: kubernetes
  kubernetes:
    context: production
installer:
  driver: kubernetes
  kubernetes:
    context: production
    namespace: deployments
credentials:
  - name: kubeconfig
    source:
      path: secrets/installer.kubeconfig
installations:
  - name: ingress
    bundle:
      repository: registry.example.com/shop/ingress
      version: 1.0.0
```

The credential `kubeconfig` is one that this bundle declares: a bundle of another tool says itself how it reaches the cluster.

The limits are:

- The bundles that nemo builds go to Compose and Swarm only. On a Kubernetes target, nemo refuses them.
- nemo does not see the services in the cluster. `nemo status` shows what the bundle answers, if it has a status action, and `nemo logs` does not work.
