## nemo installation uninstall

Uninstall one installation of a stack

### Synopsis

Uninstall one installation of a stack, and remove it from the manifest of the stack, unless the
manifest is a file given with -f: nemo never modifies this file. The next nemo up with this file
installs it again.

```
nemo installation uninstall INSTALLATION [flags]
```

### Options

```
      --credential NAME=SOURCE   a credential of the bundles, NAME=SOURCE, where SOURCE is env:VARIABLE, path:FILE or command:COMMAND; it overrides the manifest (repeatable)
  -f, --file FILE                the manifest of the stack, a YAML FILE that nemo does not modify
      --format json              print the result or the error as JSON on stdout
  -h, --help[=true|false]        help for uninstall
      --lock-timeout duration    how long to wait for another command on the same stack to end (default 1m0s)
      --param NAME=VALUE         a parameter of the bundles, NAME=VALUE; it overrides the manifest (repeatable)
      --progress plain|json      how to print the progress on stderr: plain, for lines that do not change, or json, for one event per line (default: a live view on a terminal, and plain elsewhere)
      --stack NAME               the NAME of a saved stack (default: the current stack)
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo installation](nemo_installation.md)	 - Install, upgrade or uninstall one bundle of a stack, and see what the records have of it

