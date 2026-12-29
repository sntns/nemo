# Targets

The target is where a stack runs. The bundles do not know it: the same bundle goes to a laptop with Compose and to production with Swarm. Only the manifest changes.

## Choose the orchestrator

| `orchestrator` | Runs the services as | Bundles it takes |
|---|---|---|
| `compose` | Containers of one Docker engine | Those that nemo built, and others |
| `swarm` | Services of a Docker Swarm | Those that nemo built, and others |
| `kubernetes` | What the installer of the bundle creates | Only bundles of other tools |

### Compose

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
```

Compose runs on one machine. It ignores a few settings that are only for a cluster, such as `deploy.placement` and `deploy.update_config`. nemo shows a warning for each.

### Swarm

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
  host: ssh://deploy@manager.example.com
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
```

- Give the address of a manager. nemo refuses a worker.
- The Docker must already be in a Swarm. nemo never runs `docker swarm init`: run it yourself, once.
- Swarm does not have every option of Compose, such as `privileged` or `container_name`. nemo refuses them before it changes anything, and says what to use instead when there is something.

#### The size of a Swarm network

Swarm gives each network a `/24` by default. That is 254 addresses, for all the containers of the network on all the nodes. Each replica takes one, and so does each service. When none is left, new containers do not start.

If a stack may go over this, give its network a larger subnet. A `/20` has 4094 addresses.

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
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
```

`default` is the network of the services that name no network. The subnet must be free in your cluster.

You can also change the size for every network, when you create the Swarm:

```bash
docker swarm init --default-addr-pool 10.0.0.0/8 --default-addr-pool-mask-length 20
```

### Kubernetes

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: kubernetes
  kubernetes:
    kubeconfig:
      path: ./kubeconfig
    context: production
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api-porter
      version: 1.4.0
```

On Kubernetes, nemo only deploys bundles that have their own installer, such as those of [Porter](https://porter.sh). **It cannot deploy a bundle that nemo built**, because gill only knows Compose and Swarm.

- Without `kubeconfig`, nemo reads the same file as kubectl: `KUBECONFIG`, then `~/.kube/config`.
- `networks`, `volumes`, `images: load` and `--rmi all` do not apply.
- nemo refuses a kubeconfig that starts a program to log in, as some clouds do. Use a token or a certificate.
- The bundle says itself how it reaches the cluster, most often with a credential such as `kubeconfig`: give it, as in [this example](../use-cases.md#bundles-of-other-tools-on-kubernetes). `target.kubernetes` only tells nemo which cluster it is.
- The address in the kubeconfig of the bundle must be one that a container can reach. `127.0.0.1`, which kind, k3d and Docker Desktop write, is the container itself.
- The installer still runs in a container. By default, it is on the Docker of your environment. To run it in the cluster, see [below](#where-the-installer-runs).

## Reach the Docker

nemo uses the first of these that is given:

1. `target.host`;
2. `target.socket`, if there is no `target.context`;
3. `target.context`;
4. the variable `DOCKER_HOST`;
5. the variable `DOCKER_CONTEXT`;
6. the current docker context.

So a manifest without an address deploys to the Docker that your `docker` command uses.

| Address | Example |
|---|---|
| SSH | `host: ssh://deploy@server.example.com` |
| TCP | `host: tcp://server.example.com:2376` |
| A local socket | `host: unix:///var/run/docker.sock` |
| A docker context | `context: production` |

For SSH, nemo uses your `ssh` command, with its keys and its configuration.

If the Docker of the target is not at `/var/run/docker.sock`, for example a rootless Docker, give its path on the target: `socket: /run/user/1000/docker.sock`. The installers use this path.

### TLS

Protect a `tcp://` address with TLS. Without it, anyone who reaches the port controls the machine.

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
      env: DOCKER_CLIENT_KEY
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
```

Each entry is a [source](../reference/manifest.md#sources) that gives PEM text. Without `ca`, nemo trusts the authorities of your system.

## Images

| `images` | How the images arrive | Use it when |
|---|---|---|
| `registry` (default) | The target pulls them. | The target reaches the registry. |
| `load` | nemo reads them and loads them into the target. | The target reaches no registry, or the bundles are in folders. |

With `registry`, nemo gives the target your logins of `docker login`. The target needs no login of its own.

`load` works with Compose, and with a Swarm of one node. For more nodes, use a registry that they all reach. See [Offline sites](offline.md).

## Volume types

A bundle can say what kind of volume it needs, such as `data`, without saying how it is made. The target answers. On a laptop, `data` can be a local volume. In production, it can be a network disk.

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
  volumes:
    data:
      driver: local
      options:
        type: nfs
        o: addr=nfs.example.com,rw
        device: ":/exports/{{ .Stack }}/{{ .Name }}"
      provision:
        directory: "{{ .Stack }}/{{ .Name }}"
        volume:
          driver: local
          options:
            type: nfs
            o: addr=nfs.example.com,rw
            device: ":/exports"
installations:
  - name: database
    bundle:
      repository: registry.example.com/shop/database
      version: 2.1.0
```

Here, if `database` has a volume `files` of type `data`, it is the folder `/exports/shop/files` of the NFS server. An NFS volume does not create its folder. `provision` does: before it creates the volume, gill mounts `provision.volume` and creates `provision.directory` in it.

If a bundle asks for a type that the target does not have, nemo refuses before it changes anything. All the keys and templates are in the [reference](../reference/manifest.md#volume-types).

<a id="where-gill-runs"></a>

## Where the installer runs

| `installer.driver` | The installer is | Use it when |
|---|---|---|
| `docker` (default) | A container on the Docker of the target. For a Kubernetes target, on the Docker of your environment | You want nothing more than Docker. |
| `kubernetes` | A job in a Kubernetes cluster | The target is a cluster, or installers must not run on the target. |

`driver` does not say where the services run. That is `target.orchestrator`.

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: kubernetes
installer:
  driver: kubernetes
  deadline: 30m
  kubernetes:
    namespace: deployments
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api-porter
      version: 1.4.0
```

With `driver: kubernetes`:

- If the target is a Docker, its address must be `tcp://`, with TLS. A job cannot use a local socket or SSH.
- nemo itself must still reach the target and the cluster.
- The cluster must be able to pull the image of the installer from a registry.
- The account of nemo needs these rights in the namespace: create, get, list, patch and delete `jobs`; get and list `pods`; get `pods/log`; create and get `secrets`.
- Use a namespace for nemo alone, since its account can read every secret there.

An installer may run for one hour. `installer.deadline` changes this.
