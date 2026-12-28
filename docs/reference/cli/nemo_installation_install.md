## nemo installation install

Install a bundle in a stack, under the name INSTALLATION

### Synopsis

Install a bundle in a stack, under the name INSTALLATION. The bundle, the parameters and the sources
of the credentials are saved in the manifest of the stack, unless the manifest is a file given
with -f: nemo never modifies this file.

With --orchestrator, the command creates the stack if it does not exist. The flags on its target and
on its installers are only for this. To change them later, change the manifest of the stack.

```
nemo installation install INSTALLATION [flags]
```

### Examples

```
  nemo installation install cache --bundle docker://registry.example.com/shop/cache:1.0.0 --stack shop
  nemo installation install cache --bundle oci:build/cache.oci --stack tools --orchestrator compose
```

### Options

```
      --bundle ADDRESS              the ADDRESS of the bundle: docker://REPOSITORY[:TAG] in a registry (docker:// may be left out), oci:PATH[:TAG] in an OCI layout (a folder), or the path of a bundle.json
      --context CONTEXT             the docker CONTEXT of a stack to create
      --credential NAME=SOURCE      a credential of the bundles, NAME=SOURCE, where SOURCE is env:VARIABLE, path:FILE or command:COMMAND; it overrides the manifest (repeatable)
      --driver DRIVER               what runs the installers of a stack to create, DRIVER: docker (default) or kubernetes
  -f, --file FILE                   the manifest of the stack, a YAML FILE that nemo does not modify
      --format json                 print the result or the error as JSON on stdout
  -h, --help[=true|false]           help for install
      --host ADDRESS                the ADDRESS of the Docker engine of a stack to create, such as ssh://user@server (default: the one of the current docker context)
      --images HOW                  how the images reach the target of a stack to create, HOW: registry, the target pulls them (default), or load, nemo loads them into it
      --kube-context CONTEXT        the CONTEXT of the kubeconfig of a stack to create
      --kubeconfig FILE             the kubeconfig FILE of a stack to create, for its orchestrator and its driver (default: the one that kubectl uses)
      --lock-timeout duration       how long to wait for another command on the same stack to end (default 1m0s)
      --namespace NAMESPACE         the NAMESPACE where --driver kubernetes runs the installers of a stack to create
      --orchestrator ORCHESTRATOR   create the stack if it does not exist, with this ORCHESTRATOR: compose, swarm or kubernetes
      --param NAME=VALUE            a parameter of the bundles, NAME=VALUE; it overrides the manifest (repeatable)
      --progress plain|json         how to print the progress on stderr: plain, for lines that do not change, or json, for one event per line (default: a live view on a terminal, and plain elsewhere)
      --stack NAME                  the NAME of a saved stack (default: the current stack)
      --version VERSION             the VERSION of the bundle; it cannot be used with a --bundle that has a tag
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo installation](nemo_installation.md)	 - Install, upgrade or uninstall one bundle of a stack, and see what the records have of it

