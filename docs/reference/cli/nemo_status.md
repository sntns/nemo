## nemo status

Show where a stack stands: its installations, and the services they run

```
nemo status [flags]
```

### Examples

```
  nemo status                   # the current stack
  nemo status --stack demo --all
```

### Options

```
  -a, --all    show the services of every installation, not only of those not ready
  -h, --help   help for status
      --json   print the status as JSON on stdout
```

### Options inherited from parent commands

```
  -D, --debug              enable debug mode
      --home string        where nemo keeps its files (default: NEMO_HOME, else ~/.nemo)
  -l, --log-level string   set the logging level ("debug", "info", "warn", "error", "fatal") (default "warn")
      --stack string       name of the stack (default: the current one, set with "nemo stack use")
```

### SEE ALSO

* [nemo](nemo.md)	 - Deploy CNAB bundles to Docker, with Compose or Swarm

