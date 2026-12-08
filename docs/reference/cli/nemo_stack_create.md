## nemo stack create

Create a stack in the editor: its bundles, its target, and the parameters and credentials they declare

### Synopsis

Create a stack in the editor, and make it the current one. The bundles come
from a directory of OCI layouts or from a registry; the editor then asks for
the target, the volume types they use, and the parameters and the credentials
they declare, one at a time, and reviews the stack before saving it.

```
nemo stack create [NAME] [flags]
```

### Options

```
      --format string       format to keep it in, yaml or json (default "yaml")
  -h, --help[=true|false]   help for create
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

