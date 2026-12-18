## nemo installation install

Install a bundle

```
nemo installation install [INSTALLATION] [flags]
```

### Examples

```
  nemo installation install -f docker://registry.example.com/hello/nginx:1.0.0 --stack demo \
    --orchestrator compose --param region=eu5 --credential token=env:HELLO_TOKEN
```

### Options

```
      --context string                docker context to reach the target with, instead of --host
      --credential stringArray        credential source, NAME=KEY:VALUE with KEY a CNAB source, path, env, command or value, over the stack manifest's and the installation's (repeatable)
      --driver string                 where the invocation image runs: docker, on the target; or kubernetes, as a Job in a cluster that reaches the target over tcp:// (default: the stack manifest's, else the installation's, else docker)
  -f, --file string                   the bundle: a bundle.json, or where it was pushed, docker://REFERENCE or oci:PATH (default: the installation's)
      --force[=true|false]            write a stack another tool manages, Terraform: its next run undoes it
  -h, --help[=true|false]             help for install
      --host string                   address of the target's Docker: unix://, tcp:// or ssh://user@host (default: the stack manifest's, else the installation's, else the environment's)
      --images string                 how the images reach the target: registry, which the target pulls from, or load, into its daemon with no registry (default: the stack manifest's, else the installation's, else registry)
      --json[=true|false]             print the record of the run as JSON on stdout
      --kubeconfig string             kubeconfig of the cluster, with --driver kubernetes (default: KUBECONFIG, ~/.kube/config, else the cluster nemo runs in)
      --kubernetes-namespace string   namespace of the Job, with --driver kubernetes
      --orchestrator string           how the installer deploys the bundle on the target: compose or swarm (default: the stack manifest's, else the installation's)
      --param stringArray             parameter value, NAME=VALUE, over the installation's (repeatable)
      --volumes string                JSON file of the target's volume types, which make the volumes of a bundle with an x-nemo-volume type (default: the stack manifest's, else the installation's)
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   enable debug mode
      --home string          where nemo keeps its files (default: NEMO_HOME, else ~/.nemo)
  -l, --log-level string     set the logging level ("debug", "info", "warn", "error", "fatal") (default "warn")
      --stack string         name of the stack (default: the current one, set with "nemo stack use")
```

### SEE ALSO

* [nemo installation](nemo_installation.md)	 - What nemo remembers of an installation, and the CNAB actions on one, without a manifest

