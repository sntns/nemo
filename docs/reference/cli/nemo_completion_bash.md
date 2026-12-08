## nemo completion bash

Generate the autocompletion script for bash

### Synopsis

Generate the autocompletion script for the bash shell.

This script depends on the 'bash-completion' package.
If it is not installed already, you can install it via your OS's package manager.

To load completions in your current shell session:

	source <(nemo completion bash)

To load completions for every new session, execute once:

#### Linux:

	nemo completion bash > /etc/bash_completion.d/nemo

#### macOS:

	nemo completion bash > $(brew --prefix)/etc/bash_completion.d/nemo

You will need to start a new shell for this setup to take effect.


```
nemo completion bash
```

### Options

```
  -h, --help[=true|false]              help for bash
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

