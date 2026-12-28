## nemo installation invoke

Run a custom action of a bundle on an installation, such as io.cnab.status or a backup

### Synopsis

Run a custom action that the bundle of an installation declares. nemo bundle inspect lists the
actions of a bundle. The action runs with the bundle and the parameters that are installed, and
does not change them. The lines that the action prints go to stdout, then its outputs. An action
that modifies the installation is recorded: nemo installation runs lists it.

The sensitive outputs are hidden, except with --format json, for a program that needs them.

```
nemo installation invoke INSTALLATION ACTION [flags]
```

### Examples

```
  nemo installation invoke web io.cnab.status
  nemo installation invoke database backup --param target=nightly
```

### Options

```
      --credential NAME=SOURCE   a credential of the bundles, NAME=SOURCE, where SOURCE is env:VARIABLE, path:FILE or command:COMMAND; it overrides the manifest (repeatable)
  -f, --file FILE                the manifest of the stack, a YAML FILE that nemo does not modify
      --format json              print the result or the error as JSON on stdout, with the value of the sensitive outputs
  -h, --help[=true|false]        help for invoke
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

