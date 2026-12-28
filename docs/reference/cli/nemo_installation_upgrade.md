## nemo installation upgrade

Upgrade one installation of a stack, or change its parameters

### Synopsis

Upgrade one installation of a stack, with another version of its bundle or with other parameters. They
are saved in the manifest of the stack once the upgrade has succeeded, unless the manifest is a
file given with -f: nemo never modifies this file.

```
nemo installation upgrade INSTALLATION [flags]
```

### Examples

```
  nemo installation upgrade api --version 1.5.0 --param log-level=debug
```

### Options

```
      --bundle ADDRESS           the ADDRESS of the bundle: docker://REPOSITORY[:TAG] in a registry (docker:// may be left out), oci:PATH[:TAG] in an OCI layout (a folder), or the path of a bundle.json
      --credential NAME=SOURCE   a credential of the bundles, NAME=SOURCE, where SOURCE is env:VARIABLE, path:FILE or command:COMMAND; it overrides the manifest (repeatable)
  -f, --file FILE                the manifest of the stack, a YAML FILE that nemo does not modify
      --format json              print the result or the error as JSON on stdout
  -h, --help[=true|false]        help for upgrade
      --lock-timeout duration    how long to wait for another command on the same stack to end (default 1m0s)
      --param NAME=VALUE         a parameter of the bundles, NAME=VALUE; it overrides the manifest (repeatable)
      --progress plain|json      how to print the progress on stderr: plain, for lines that do not change, or json, for one event per line (default: a live view on a terminal, and plain elsewhere)
      --stack NAME               the NAME of a saved stack (default: the current stack)
      --version VERSION          the VERSION of the bundle; it cannot be used with a --bundle that has a tag
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo installation](nemo_installation.md)	 - Install, upgrade or uninstall one bundle of a stack, and see what the records have of it

