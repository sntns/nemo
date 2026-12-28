## nemo bundle build

Build a bundle from compose files

### Synopsis

Build a bundle from compose files, and print its address. One of the files must have x-nemo-bundle:

  x-nemo-bundle:
    name: api
    version: 1.4.0

The bundle has the digests of its images: --image says where nemo reads the image of each name
that the services use, docker://REFERENCE in a registry or oci:PATH in an OCI layout (a folder).

```
nemo bundle build [flags]
```

### Examples

```
  nemo bundle build -f compose.yaml --image nginx:1.27-alpine=docker://nginx:1.27-alpine
  nemo bundle build -f compose.yaml --version 1.4.0 \
    --image shop-api:latest=oci:build/images/shop-api.oci \
    -o docker://registry.example.com/shop/api
```

### Options

```
  -f, --file FILE             a compose FILE; several files are merged in this order, and one must have x-nemo-bundle (repeatable)
      --format json           print the result or the error as JSON on stdout
  -h, --help[=true|false]     help for build
      --image NAME=ADDRESS    an image of the compose files, NAME=ADDRESS, where ADDRESS is docker://REFERENCE or oci:PATH (repeatable)
      --installer ADDRESS     the ADDRESS of the installer image (gill), which deploys the bundle on a target (default: NEMO_INSTALLER, or the gill of the same version as nemo)
  -o, --output DESTINATION    the bundle.json to write, or the DESTINATION to push the bundle and its images to: docker://REPOSITORY[:TAG] or oci:PATH[:TAG]; the default TAG is the version of the bundle (default "bundle.json")
      --progress plain|json   how to print the progress on stderr: plain, for lines that do not change, or json, for one event per line (default: a live view on a terminal, and plain elsewhere)
      --version VERSION       the VERSION of the bundle; it overrides version in x-nemo-bundle
```

### Options inherited from parent commands

```
      --home FOLDER   the FOLDER of the records and of the saved manifests (default: NEMO_HOME, or ~/.nemo)
```

### SEE ALSO

* [nemo bundle](nemo_bundle.md)	 - Build, copy and inspect bundles

