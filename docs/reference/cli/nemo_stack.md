## nemo stack

Keep stacks: their manifests, in nemo's home, and the current one

### Options

```
  -h, --help[=true|false]   help for stack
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
* [nemo stack create](nemo_stack_create.md)	 - Create a stack in the editor: its bundles, its target, and the parameters and credentials they declare
* [nemo stack edit](nemo_stack_edit.md)	 - Change a stack in the editor, the current one by default
* [nemo stack import](nemo_stack_import.md)	 - Keep a stack from its manifest, YAML or JSON, and make it the current one
* [nemo stack inspect](nemo_stack_inspect.md)	 - Print the manifest of a stack, the current one by default
* [nemo stack list](nemo_stack_list.md)	 - List the stacks, the current one marked
* [nemo stack remove](nemo_stack_remove.md)	 - Forget a stack, its manifest and its installations' records, once nothing of it is installed
* [nemo stack set](nemo_stack_set.md)	 - Change a stack, the current one by default
* [nemo stack use](nemo_stack_use.md)	 - Make a stack the current one, which up and down act on

