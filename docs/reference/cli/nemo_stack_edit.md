## nemo stack edit

Change the saved manifest of a stack in an editor, by default the current one

### Synopsis

Change the saved manifest of a stack in an editor, by default the current one. The editor shows the
stack and what it lacks, and each line opens the question that changes it. Nothing is deployed: nemo up
does it. While the editor is open, the other commands that change or deploy this stack wait.

The editor needs a terminal. In a script, use nemo stack set.

```
nemo stack edit [NAME] [flags]
```

### Examples

```
  nemo stack edit
  nemo stack edit shop
```

### Options

```
  -h, --help[=true|false]       help for edit
      --lock-timeout duration   how long to wait for another command on the same stack to end (default 1m0s)
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo stack](nemo_stack.md)	 - Manage the saved stacks, their records and their locks

