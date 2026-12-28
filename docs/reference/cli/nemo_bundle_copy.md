## nemo bundle copy

Copy a bundle and its images, for example from an OCI layout to a registry

### Synopsis

Copy a bundle and its images without changing them: the digest of the bundle stays the same.

SOURCE is docker://REPOSITORY[:TAG] in a registry (docker:// may be left out), oci:PATH[:TAG] in an OCI layout (a folder), or the path of a bundle.json.
A bundle.json cannot be copied: it does not have the images.

DESTINATION is docker://REPOSITORY[:TAG] or oci:PATH[:TAG]. Without TAG, the tag is the version of
the bundle. The command prints the address of the copy.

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
      --format json           print the result or the error as JSON on stdout
  -h, --help[=true|false]     help for copy
      --progress plain|json   how to print the progress on stderr: plain, for lines that do not change, or json, for one event per line (default: a live view on a terminal, and plain elsewhere)
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo bundle](nemo_bundle.md)	 - Build, copy and inspect bundles

