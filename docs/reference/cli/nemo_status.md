## nemo status

Show the status of a stack: its installations, and the services that are not ready

### Synopsis

Show the status of a stack: a line for each installation, then the services that are not ready.
SERVICES is how many services of the installation are ready, and STATE is Ready or Not ready.

nemo cannot see the services of a bundle that it did not build. It runs the action io.cnab.status,
or status, of this bundle, and STATE is what the bundle answers.

```
nemo status [INSTALLATION...] [flags]
```

### Examples

```
  nemo status --stack shop
  nemo status -f shop.yaml web --all
```

### Options

```
  -a, --all[=true|false]    show all the services, and the installations that are uninstalled
  -f, --file FILE           the manifest of the stack, a YAML FILE that nemo does not modify
      --format json         print the result or the error as JSON on stdout
  -h, --help[=true|false]   help for status
      --stack NAME          the NAME of a saved stack (default: the current stack)
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo](nemo.md)	 - Deploy stacks of CNAB bundles

