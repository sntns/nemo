## nemo stack set

Change the saved manifest of a stack, by default the current one

### Synopsis

Change the parameters, the credentials or the remote of the saved manifest of a stack, by default
the current one. What the flags do not give stays as it is. Nothing is deployed: nemo up does it.

The parameters and the credentials are those of the stack, for every bundle that declares them. If
the manifest also gives one to an installation, this installation keeps its own: to change it, use
nemo installation upgrade.

```
nemo stack set [NAME] [flags]
```

### Examples

```
  nemo stack set --param region=eu6 --credential token=env:TOKEN
  nemo stack set shop --remote docker://mirror.example.com/shop/{{.Component}}:{{.Version}}
```

### Options

```
      --credential NAME=SOURCE   a credential of the bundles, NAME=SOURCE, where SOURCE is env:VARIABLE, path:FILE or command:COMMAND; it overrides the manifest (repeatable)
  -h, --help[=true|false]        help for set
      --lock-timeout duration    how long to wait for another command on the same stack to end (default 1m0s)
      --param NAME=VALUE         a parameter of the bundles, NAME=VALUE; it overrides the manifest (repeatable)
      --remote ADDRESS           the ADDRESS of the bundles that only have a version, such as docker://registry.example.com/shop/{{.Component}}:{{.Version}}
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo stack](nemo_stack.md)	 - Manage the saved stacks, their records and their locks

