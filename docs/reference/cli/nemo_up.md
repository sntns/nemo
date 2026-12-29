## nemo up

Install and upgrade the installations of a stack, and uninstall those removed from the manifest

### Synopsis

Install and upgrade the installations of a stack, and uninstall those removed from the manifest.
With INSTALLATION, only the given ones are installed or upgraded. The manifest of a stack is a
YAML file such as this one:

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
nemo up [INSTALLATION...] [flags]
```

### Examples

```
  nemo up -f shop.yaml
  nemo up api --param log-level=debug
  nemo up --stack shop --dry-run --format json
```

### Options

```
  -a, --all[=true|false]              show the services of all the installations at work, not only of those in trouble
      --credential NAME=SOURCE        a credential of the bundles, NAME=SOURCE, where SOURCE is env:VARIABLE, path:FILE or command:COMMAND; it overrides the manifest (repeatable)
      --dry-run[=true|false]          print the plan without changing anything
  -f, --file FILE                     the manifest of the stack, a YAML FILE that nemo does not modify
      --force-recreate[=true|false]   restart the services even if nothing changed
      --format json                   print the result or the error as JSON on stdout
  -h, --help[=true|false]             help for up
      --lock-timeout duration         how long to wait for another command on the same stack to end (default 1m0s)
      --parallel int                  how many installers run at once, and how many images are sent at once with images: load (default 10)
      --param NAME=VALUE              a parameter of the bundles, NAME=VALUE; it overrides the manifest (repeatable)
      --progress plain|json           how to print the progress on stderr: plain, for lines that do not change, or json, for one event per line (default: a live view on a terminal, and plain elsewhere)
      --stack NAME                    the NAME of a saved stack (default: the current stack)
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo](nemo.md)	 - Deploy stacks of CNAB bundles

