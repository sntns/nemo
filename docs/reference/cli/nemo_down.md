## nemo down

Uninstall a stack, or only the given installations

### Synopsis

Uninstall a stack, or only the given installations. The manifest and the records of the stack stay:
nemo up installs it again, and nemo stack rm removes them. The volumes stay too, unless --volumes
is given.

```
nemo down [INSTALLATION...] [flags]
```

### Examples

```
  nemo down -f shop.yaml
  nemo down --stack shop --volumes
```

### Options

```
  -a, --all[=true|false]         show the services of all the installations at work, not only of those in trouble
      --credential NAME=SOURCE   a credential of the bundles, NAME=SOURCE, where SOURCE is env:VARIABLE, path:FILE or command:COMMAND; it overrides the manifest (repeatable)
      --dry-run[=true|false]     print the plan without changing anything
  -f, --file FILE                the manifest of the stack, a YAML FILE that nemo does not modify
      --format json              print the result or the error as JSON on stdout
  -h, --help[=true|false]        help for down
      --lock-timeout duration    how long to wait for another command on the same stack to end (default 1m0s)
      --param NAME=VALUE         a parameter of the bundles, NAME=VALUE; it overrides the manifest (repeatable)
      --progress plain|json      how to print the progress on stderr: plain, for lines that do not change, or json, for one event per line (default: a live view on a terminal, and plain elsewhere)
      --rmi all                  remove the images too; the only value is all
      --stack NAME               the NAME of a saved stack (default: the current stack)
  -v, --volumes[=true|false]     also remove the volumes, with their data
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo](nemo.md)	 - Deploy stacks of CNAB bundles

