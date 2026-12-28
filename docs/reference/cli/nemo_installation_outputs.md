## nemo installation outputs

List the outputs of an installation, or print the value of one

### Synopsis

List the outputs that the bundle of an installation gave, or print the value of OUTPUT. The value is
printed as the bundle wrote it, with nothing after it except on a terminal, even if it is sensitive: it can go to a file
or to a variable. nemo reads the outputs in the records, and does not connect to the target.

In the list, the sensitive outputs are hidden, except with --format json.

```
nemo installation outputs INSTALLATION [OUTPUT] [flags]
```

### Examples

```
  nemo installation outputs database
  export DATABASE_URL="$(nemo installation outputs database url)"
```

### Options

```
  -f, --file FILE           the manifest of the stack, a YAML FILE that nemo does not modify
      --format json         print the result or the error as JSON on stdout, with the value of the sensitive outputs
  -h, --help[=true|false]   help for outputs
      --stack NAME          the NAME of a saved stack (default: the current stack)
      --target TARGET       the TARGET of the installation, if the stack is on several, written as in nemo stack ls: swarm:k2x9
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo installation](nemo_installation.md)	 - Install, upgrade or uninstall one bundle of a stack, and see what the records have of it

