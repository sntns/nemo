## nemo logs

Print the logs of the services of a stack, of one installation, or of one service

```
nemo logs [INSTALLATION [SERVICE]] [flags]
```

### Examples

```
  nemo logs -f
  nemo logs api --tail 100
  nemo logs database postgres -f
```

### Options

```
  -f, --follow[=true|false]   follow the logs, until interrupted
  -h, --help[=true|false]     help for logs
  -n, --tail string           how many lines of each service to start with: a number, or all (default "all")
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   enable debug mode
      --home string          where nemo keeps its files (default: NEMO_HOME, else ~/.nemo)
  -l, --log-level string     set the logging level ("debug", "info", "warn", "error", "fatal") (default "warn")
      --stack string         name of the stack (default: the current one, set with "nemo stack use")
```

### SEE ALSO

* [nemo](nemo.md)	 - Deploy CNAB bundles to Docker, with Compose or Swarm

