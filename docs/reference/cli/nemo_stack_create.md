## nemo stack create

Create a stack in an editor, and make it the current stack

### Synopsis

Create a stack in an editor, which asks for its bundles, its target, and the parameters and the
credentials that the bundles declare. Its manifest is saved in NEMO_HOME (by default ~/.nemo), and the
stack becomes the current one. Nothing is deployed: nemo up does it.

The editor needs a terminal. In a script, write the manifest and run nemo stack import.

```
nemo stack create [NAME] [flags]
```

### Examples

```
  nemo stack create shop
  nemo up
```

### Options

```
  -h, --help[=true|false]       help for create
      --lock-timeout duration   how long to wait for another command on the same stack to end (default 1m0s)
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo stack](nemo_stack.md)	 - Manage the saved stacks, their records and their locks

