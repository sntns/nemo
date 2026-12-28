# Examples

## hello

Two bundles that are deployed together with Compose, on the Docker of your machine, without a registry:

| File | What it is |
|---|---|
| [`hello/nginx/compose.yaml`](hello/nginx/compose.yaml) | The bundle `nginx`: a web page with the parameter `region`, a token from the credential `token`, and a volume of the type `data`. |
| [`hello/whoami/compose.yaml`](hello/whoami/compose.yaml) | The bundle `whoami`: a service that says who it is, and that needs `nginx`. |
| [`hello/stack.yaml`](hello/stack.yaml) | The stack: its target, where the bundles are, the region, and the token, which is read from the variable `HELLO_TOKEN`. |

Build the bundles, save the stack, and deploy it:

```bash
cd examples/hello
nemo bundle build -f nginx/compose.yaml \
  --image nginx:1.27-alpine=docker://nginx:1.27-alpine -o oci:build/nginx.oci
nemo bundle build -f whoami/compose.yaml \
  --image traefik/whoami:v1.10=docker://traefik/whoami:v1.10 -o oci:build/whoami.oci

nemo stack import --yes stack.yaml
export HELLO_TOKEN=s3cret
nemo up
curl localhost:8080          # hello from nemo in eu5
curl localhost:8080/token    # s3cret
curl localhost:8081          # Hostname: ...
```

Change the region, then remove everything, with the volume and the images:

```bash
nemo stack set --param region=eu6
nemo up
curl localhost:8080          # hello from nemo in eu6
nemo status
nemo down --volumes --rmi all
```

[Getting started](../docs/getting-started.md) explains each step.
