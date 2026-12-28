## nemo logs

Print the logs of all the services of a stack, or of the given services

```
nemo logs [SERVICE...] [flags]
```

### Examples

```
  nemo logs --stack shop --follow
  nemo logs -f shop.yaml postgres --tail 100
  nemo logs --installation api
```

### Options

```
  -f, --file FILE                    the manifest of the stack, a YAML FILE that nemo does not modify
      --follow[=true|false]          follow the logs until interrupted with Ctrl-C
  -h, --help[=true|false]            help for logs
      --installation INSTALLATION    print only the logs of the services of this INSTALLATION
      --no-log-prefix[=true|false]   do not print the name of the service before each line
      --stack NAME                   the NAME of a saved stack (default: the current stack)
  -n, --tail NUMBER                  the NUMBER of lines to show from the end of the logs of each service, or all (default "all")
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo](nemo.md)	 - Deploy stacks of CNAB bundles

