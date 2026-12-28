## nemo bundle inspect

Show the parameters, credentials, outputs, actions, dependencies and images of a bundle

### Synopsis

Show the parameters, credentials, outputs, actions, dependencies and images of a bundle.

BUNDLE is docker://REPOSITORY[:TAG] in a registry (docker:// may be left out), oci:PATH[:TAG] in an OCI layout (a folder), or the path of a bundle.json.

```
nemo bundle inspect BUNDLE [flags]
```

### Examples

```
  nemo bundle inspect registry.example.com/shop/api:1.4.0
  nemo bundle inspect oci:build/api.oci
  nemo bundle inspect ./bundle.json --format json
```

### Options

```
      --format json         print the result or the error as JSON on stdout
  -h, --help[=true|false]   help for inspect
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo bundle](nemo_bundle.md)	 - Build, copy and inspect bundles

