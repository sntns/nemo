## nemo stack rm

Remove the saved manifest and the records of a stack, without uninstalling anything

### Synopsis

Remove the saved manifest of a stack, and its records for all its targets. Nothing is uninstalled:
run nemo down first, or add --force to leave what is installed. With --target, only the records of
this target are removed, and the manifest stays saved. This is for a target that no longer exists.
With --records, only the records of that place are removed. This is for a stack that is not saved.

```
nemo stack rm NAME [flags]
```

### Examples

```
  nemo stack rm shop
  nemo stack rm shop --target swarm:k2x9 --force
  nemo stack rm shop --target swarm:k2x9 --force --records s3://shop-deployments/records
```

### Options

```
      --force[=true|false]      remove the records even if the stack is installed: its services keep running, but nemo no longer manages them
  -h, --help[=true|false]       help for rm
      --lock-timeout duration   how long to wait for another command on the same stack to end (default 1m0s)
      --records LOCATION        the LOCATION of the records, such as s3://BUCKET/PREFIX, if no saved manifest gives it
      --target TARGET           remove only the records of this TARGET, written as in nemo stack ls: swarm:k2x9
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo stack](nemo_stack.md)	 - Manage the saved stacks, their records and their locks

