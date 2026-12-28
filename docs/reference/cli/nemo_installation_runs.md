## nemo installation runs

List the last runs of an installation, oldest first

### Synopsis

List the last runs of an installation, oldest first. A run is one execution of the installer of its
bundle: an install, an upgrade, an uninstall, or a custom action that modifies the installation.

```
nemo installation runs INSTALLATION [flags]
```

### Options

```
  -f, --file FILE           the manifest of the stack, a YAML FILE that nemo does not modify
      --format json         print the result or the error as JSON on stdout
  -h, --help[=true|false]   help for runs
      --stack NAME          the NAME of a saved stack (default: the current stack)
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo installation](nemo_installation.md)	 - Install, upgrade or uninstall one bundle of a stack, and see what the records have of it

