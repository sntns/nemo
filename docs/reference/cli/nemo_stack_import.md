## nemo stack import

Save a manifest, to use its stack by name, and make it the current stack

### Synopsis

Save a copy of the manifest FILE in NEMO_HOME (by default ~/.nemo), and make its stack the current
one. The other commands then use this stack without -f, or by its name with --stack NAME. If a
manifest was saved for this stack, the new one replaces it. Nothing is deployed: nemo up does it.

On a terminal, an editor first reads the bundles, shows the stack and what it lacks, and can change
it. With --yes, and in a script, the manifest is saved as it is and the bundles are not read.

```
nemo stack import FILE [flags]
```

### Examples

```
  nemo stack import shop.yaml
  nemo stack import shop.yaml --yes
  nemo up
```

### Options

```
  -h, --help[=true|false]       help for import
      --lock-timeout duration   how long to wait for another command on the same stack to end (default 1m0s)
      --name NAME               the NAME of the stack; it overrides name in the manifest
      --remote ADDRESS          the ADDRESS of the bundles that only have a version, such as docker://registry.example.com/shop/{{.Component}}:{{.Version}}; it overrides remote in the manifest
  -y, --yes[=true|false]        save the manifest as it is, without the editor
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo stack](nemo_stack.md)	 - Manage the saved stacks, their records and their locks

