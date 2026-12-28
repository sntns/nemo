## nemo stack unlock

Remove the lock that a killed nemo left on records in a bucket

### Synopsis

Remove the lock that a killed nemo left on the records of a stack. Only records in a bucket need it:
in a folder, a lock ends with its nemo. The error of the command that finds the lock gives its ID.
First check that the nemo that took the lock does not run any more.

```
nemo stack unlock (STACK | -f FILE) ID [flags]
```

### Examples

```
  nemo stack unlock shop 01JG3Q5T9W
  nemo stack unlock -f shop.yaml 01JG3Q5T9W
```

### Options

```
  -f, --file FILE           the manifest of the stack, a YAML FILE, if the stack is not saved
  -h, --help[=true|false]   help for unlock
      --records LOCATION    the LOCATION of the records, s3://BUCKET/PREFIX, if no saved manifest gives it; for a stack deployed with Terraform, the value of records in its nemo_stack resource
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo stack](nemo_stack.md)	 - Manage the saved stacks, their records and their locks

