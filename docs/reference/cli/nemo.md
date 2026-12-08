## nemo

Deploy CNAB bundles to Docker, with Compose or Swarm

### Options

```
  -D, --debug[=true|false]   enable debug mode
  -h, --help[=true|false]    help for nemo
      --home string          where nemo keeps its files (default: NEMO_HOME, else ~/.nemo)
  -l, --log-level string     set the logging level ("debug", "info", "warn", "error", "fatal") (default "warn")
      --stack string         name of the stack (default: the current one, set with "nemo stack use")
```

### SEE ALSO

* [nemo bundle](nemo_bundle.md)	 - Build and copy bundles
* [nemo completion](nemo_completion.md)	 - Generate the autocompletion script for the specified shell
* [nemo down](nemo_down.md)	 - Uninstall every installation of a stack
* [nemo installation](nemo_installation.md)	 - What nemo remembers of an installation, and the CNAB actions on one, without a manifest
* [nemo logs](nemo_logs.md)	 - Print the logs of the services of a stack, of one installation, or of one service
* [nemo stack](nemo_stack.md)	 - Keep stacks: their manifests, in nemo's home, and the current one
* [nemo status](nemo_status.md)	 - Show where a stack stands: its installations, and the services they run
* [nemo up](nemo_up.md)	 - Bring a stack to its manifest: install, upgrade, and uninstall what it no longer has

