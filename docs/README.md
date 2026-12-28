# nemo documentation

nemo deploys stacks of bundles. A bundle is a versioned package: the images of an application, and what installs them. A stack is the bundles that you deploy together, on a Docker engine, a Docker Swarm or a Kubernetes cluster.

If you are new here, read [Getting started](getting-started.md), then [Concepts](concepts.md).

## Learn

- [Getting started](getting-started.md): install nemo and deploy a first stack on your machine.
- [Concepts](concepts.md): bundle, gill, target, stack, manifest, installation, plan and records.
- [How it works](how-it-works.md): what happens when you build a bundle, bring a stack up and take it down.
- [Use cases](use-cases.md): developer machines, test environments, remote sites, Swarm clusters, sites with no network, software vendors, Kubernetes.
- [Comparison](comparison.md): nemo next to Docker Compose, Swarm stacks, Porter, Helm, Kamal, scripts and Terraform.

## Guides

- [Writing bundles](guides/bundles.md): turn a compose file into a bundle, and publish it.
- [Managing stacks](guides/stacks.md): write a manifest, give parameters and credentials, bring a stack up and down.
- [Targets](guides/targets.md): choose where a stack runs, how its images arrive, what its volumes are made of, and where the installers run.
- [Continuous delivery](guides/ci.md): build, publish and deploy bundles from a pipeline.
- [Offline sites](guides/offline.md): deploy where there is no network and no registry.
- [Troubleshooting](troubleshooting.md): common errors, and how to find what went wrong.

## Reference

- [Commands](reference/cli/nemo.md): every command and every flag.
- [Stack manifest](reference/manifest.md): every key of a manifest.
- [Bundle format](reference/bundle-format.md): `x-nemo-bundle`, `x-nemo-volume`, and what a bundle contains.
- [Environment and files](reference/environment.md): the variables that nemo reads, and the files that it keeps.
- [Standards](reference/standards.md): CNAB, OCI, and the bundles of other tools.
