## nemo bundle copy

Copy a bundle and its images, from an OCI layout to a registry for one

```
nemo bundle copy SOURCE DESTINATION [flags]
```

### Examples

```
  nemo bundle copy oci:build/api.oci docker://registry.example.com/shop/api:1.4.0
  nemo bundle copy docker://registry.example.com/shop/api:1.4.0 oci:/media/usb/api.oci
```

### Options

```
  -h, --help[=true|false]   help for copy
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   enable debug mode
      --home string          where nemo keeps its files (default: NEMO_HOME, else ~/.nemo)
  -l, --log-level string     set the logging level ("debug", "info", "warn", "error", "fatal") (default "warn")
      --stack string         name of the stack (default: the current one, set with "nemo stack use")
```

### SEE ALSO

* [nemo bundle](nemo_bundle.md)	 - Build and copy bundles

