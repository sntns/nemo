## nemo installation ls

List the installations of a stack, as its records have them

### Synopsis

List the installations of a stack on all its targets, as the records have them. nemo does not
ask the targets: to know whether the services are ready, run nemo status.

```
nemo installation ls [flags]
```

### Options

```
  -a, --all[=true|false]    also list the installations that are uninstalled
  -f, --file FILE           the manifest of the stack, a YAML FILE that nemo does not modify
      --format json         print the result or the error as JSON on stdout
  -h, --help[=true|false]   help for ls
      --stack NAME          the NAME of a saved stack (default: the current stack)
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo installation](nemo_installation.md)	 - Install, upgrade or uninstall one bundle of a stack, and see what the records have of it

