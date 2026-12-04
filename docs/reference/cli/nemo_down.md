## nemo down

Uninstall every installation of a stack

```
nemo down [flags]
```

### Examples

```
  nemo down                     # the current stack
  nemo down --stack demo --purge
  nemo down -f manifest.yaml
```

### Options

```
  -a, --all           show the services of every installation at work, not only of those in trouble
  -f, --file string   a stack's manifest
      --force         write a stack another tool manages, Terraform: its next run undoes it
  -h, --help          help for down
      --json          print the record of the runs as JSON on stdout
      --purge         also remove the volumes and the images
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

