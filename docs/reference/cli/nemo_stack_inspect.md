## nemo stack inspect

Print the manifest of a stack, the current one by default

```
nemo stack inspect [NAME] [flags]
```

### Options

```
      --format string       yaml or json (default: the manifest's)
  -h, --help[=true|false]   help for inspect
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

