## nemo completion fish

Generate the autocompletion script for fish

### Synopsis

Generate the autocompletion script for the fish shell.

To load completions in your current shell session:

	nemo completion fish | source

To load completions for every new session, execute once:

	nemo completion fish > ~/.config/fish/completions/nemo.fish

You will need to start a new shell for this setup to take effect.


```
nemo completion fish [flags]
```

### Options

```
  -h, --help[=true|false]              help for fish
      --no-descriptions[=true|false]   disable completion descriptions
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   enable debug mode
      --home string          where nemo keeps its files (default: NEMO_HOME, else ~/.nemo)
  -l, --log-level string     set the logging level ("debug", "info", "warn", "error", "fatal") (default "warn")
      --stack string         name of the stack (default: the current one, set with "nemo stack use")
```

### SEE ALSO

* [nemo completion](nemo_completion.md)	 - Generate the autocompletion script for the specified shell

