## nemo

Deploy stacks of CNAB bundles

### Synopsis

Deploy stacks of CNAB bundles on a Docker engine, a Docker Swarm or a Kubernetes cluster.

  bundle        a package in the CNAB format: the images of an application, and what installs them
  stack         the bundles that are deployed together on a target: a Docker engine or a cluster
  manifest      the YAML file that describes a stack: its target, and its bundles with their parameters
  installation  one bundle of a stack, under the name that the manifest gives it
  records       the file where nemo writes what it installed on each target, and how each run ended

nemo keeps the records, and the manifests saved with nemo stack import, in the folder NEMO_HOME (by
default ~/.nemo). A manifest may give another location for the records, such as a bucket.

### Examples

```
  nemo up -f shop.yaml
  nemo status -f shop.yaml
  nemo down -f shop.yaml
```

### Options

```
  -h, --help[=true|false]   help for nemo
      --home FOLDER         the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo bundle](nemo_bundle.md)	 - Build, copy and inspect bundles
* [nemo completion](nemo_completion.md)	 - Generate the autocompletion script for the specified shell
* [nemo down](nemo_down.md)	 - Uninstall a stack, or only the given installations
* [nemo installation](nemo_installation.md)	 - Install, upgrade or uninstall one bundle of a stack, and see what the records have of it
* [nemo logs](nemo_logs.md)	 - Print the logs of all the services of a stack, or of the given services
* [nemo stack](nemo_stack.md)	 - Manage the saved stacks, their records and their locks
* [nemo status](nemo_status.md)	 - Show the status of a stack: its installations, and the services that are not ready
* [nemo up](nemo_up.md)	 - Install and upgrade the installations of a stack, and uninstall those removed from the manifest

