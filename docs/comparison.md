# Comparison

This page says where nemo overlaps with other tools, and when to choose the other one.

## Docker Compose

`docker compose up` runs one project, from its files, on one Docker.

nemo starts from the same compose files. It adds a version and the digests of the images to each project, deploys several projects in the order of their dependencies, and records what it did. The same project also runs on a Swarm.

**Choose Docker Compose** for one project on one machine, or while you write the compose file.

## Docker Swarm stacks

`docker stack deploy` deploys one compose file on a Swarm. It does not follow dependencies between stacks.

nemo deploys several compose files as one stack, in order. It waits until the tasks run and stay up, and gives new names to the configs and the secrets that change. The same bundles also run without Swarm.

**Choose `docker stack deploy`** if one file describes everything and you need no history.

## Porter

[Porter](https://porter.sh) builds and runs CNAB bundles of any kind. You describe the installation in `porter.yaml`, with Helm, Terraform, scripts or the command line of a cloud.

nemo builds one kind of bundle: a compose file, for Compose or Swarm. You do not write how to install it. nemo also deploys a stack of several bundles from one manifest, which can be on Kubernetes if the bundles have their own installer.

The two work together, because both follow CNAB:

- nemo can deploy the bundles that Porter builds, next to its own.
- Porter can install one bundle that nemo built. It must give the installer access to Docker (`--allow-docker-host-access`). There is then no stack: no dependencies and no loading of images. See [Standards](reference/standards.md).

**Choose Porter** to build a bundle that installs something else than containers on Docker.

## Helm

[Helm](https://helm.sh) packages and deploys applications on Kubernetes.

The ideas are close: a bundle is like a chart, an installation is like a release. But nemo does not write Kubernetes objects. The bundles that it builds are for Docker, where a Kubernetes cluster would be too much: a laptop, one server, a small Swarm.

One difference matters: nemo has no rollback command. To go back, put the former version in the manifest and run `nemo up`.

**Choose Helm** if your application runs on Kubernetes.

## Kamal

[Kamal](https://kamal-deploy.org) deploys a web application on servers over SSH. It has a proxy that moves the traffic to the new version without interruption.

nemo has no proxy. With Compose, it replaces a container by stopping the former one, so a service with one container is down for a moment. nemo is for an application of many parts, with their dependencies, volumes and secrets, and also works without a network.

**Choose Kamal** for one web application on a few servers.

## Scripts and Ansible

A script or a playbook can run `docker compose` on each server. It must then also handle the order, the wait, the secrets, the services that you remove, and the versions.

nemo does this part from a manifest. It does not prepare the machines: Ansible is still a good tool to install Docker, users and firewalls.

## Terraform

[Terraform](https://www.terraform.io) creates machines, networks and cloud services.

nemo deploys what runs on them. You can use the two one after the other. There is also a [nemo provider](https://github.com/sntns/terraform-provider-nemo), which deploys a stack from Terraform.
