## nemo installation inspect

Show what the records have of an installation: its bundle, parameters, credentials and outputs

### Synopsis

Show what the records have of an installation: its bundle, its target, its last run, and its
parameters, credentials, dependencies and outputs. nemo does not connect to the target.

The records never have the value of a credential or of a sensitive parameter. The sensitive outputs
are hidden, except with --format json, for a program that needs them.

```
nemo installation inspect INSTALLATION [flags]
```

### Examples

```
  nemo installation inspect api
  nemo installation inspect api -f shop.yaml --format json
```

### Options

```
  -f, --file FILE           the manifest of the stack, a YAML FILE that nemo does not modify
      --format json         print the result or the error as JSON on stdout, with the value of the sensitive outputs
  -h, --help[=true|false]   help for inspect
      --stack NAME          the NAME of a saved stack (default: the current stack)
      --target TARGET       the TARGET of the installation, if the stack is on several, written as in nemo stack ls: swarm:k2x9
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo installation](nemo_installation.md)	 - Install, upgrade or uninstall one bundle of a stack, and see what the records have of it

