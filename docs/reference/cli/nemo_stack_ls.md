## nemo stack ls

List the saved stacks, and the stacks that were run from a file

### Synopsis

List the stacks, with one line for each target of a stack. A stack is saved by nemo stack import,
or by nemo installation install when it creates the stack. A stack that was run with -f FILE is not
saved: it is listed if its records are in NEMO_HOME (by default ~/.nemo).

```
nemo stack ls [flags]
```

### Options

```
      --format json         print the result or the error as JSON on stdout
  -h, --help[=true|false]   help for ls
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo stack](nemo_stack.md)	 - Manage the saved stacks, their records and their locks

