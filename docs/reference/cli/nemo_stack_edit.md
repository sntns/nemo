## nemo stack edit

Change a stack in the editor, the current one by default

### Synopsis

Open a stack in the editor, on its review: what is missing is marked, and
each line opens the step that changes it.

```
nemo stack edit [NAME] [flags]
```

### Options

```
  -h, --help[=true|false]   help for edit
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   enable debug mode
      --home string          where nemo keeps its files (default: NEMO_HOME, else ~/.nemo)
  -l, --log-level string     set the logging level ("debug", "info", "warn", "error", "fatal") (default "warn")
      --stack string         name of the stack (default: the current one, set with "nemo stack use")
```

### SEE ALSO

* [nemo stack](nemo_stack.md)	 - Keep stacks: their manifests, in nemo's home, and the current one

