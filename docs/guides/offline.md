# Offline sites

Some sites have no internet and no registry. nemo deploys there with the same bundles and the same commands. The bundles travel as folders, and nemo loads their images into the Docker of the site.

## 1. Prepare the disk

On a machine that reaches the registry, copy each bundle. A copy has all the images of the bundle, and its installer.

```bash
nemo bundle copy docker://registry.example.com/shop/database:2.1.0 oci:/media/delivery/database.oci
nemo bundle copy docker://registry.example.com/shop/api:1.4.0 oci:/media/delivery/api.oci
```

If your pipeline already builds bundles into folders, with `nemo bundle build -o oci:...`, take these folders as they are.

Copy the bundles that the others depend on too. On site, nemo cannot fetch what is missing.

Add the manifest to the disk. `images: load` tells nemo to load the images, and `remote` says where the bundles are, from the folder of the manifest:

```yaml
# /media/delivery/shop.yaml
schemaVersion: 1
name: shop
target:
  orchestrator: compose
  images: load
remote: oci:{{ .Component }}.oci
installations:
  - name: database
    bundle:
      version: 2.1.0
  - name: api
    bundle:
      version: 1.4.0
```

Add the `nemo` program for the machine of the site. Nothing else is needed.

## 2. Deploy on site

```bash
nemo up -f /media/delivery/shop.yaml
```

To give the settings of the site, save the stack first:

```bash
nemo stack import /media/delivery/shop.yaml --yes
nemo stack set --param domain=shop.example.com --credential tls-key=path:/etc/shop/tls.key
nemo up
```

Without `--yes`, `nemo stack import` opens an editor. It shows which parameters and credentials are missing, and asks for them.

The saved manifest has the full path of the disk. Mount the disk at the same place next time, or give the new one: `nemo stack set --remote "oci:/mnt/usb/{{ .Component }}.oci"`.

## 3. The next delivery

Copy the new bundles to a disk, change the versions in the manifest, and run `nemo up` again. nemo only loads the images that the site does not have.

nemo does not remove the images of the former version. `docker image prune -a` removes those that no container uses.

To uninstall the stack, `nemo down` does not need the disk if the images are still in the Docker of the site.

## Several machines

`images: load` works with one Docker: Compose, or a Swarm of one node. A Swarm of several nodes needs a registry on site. Copy the bundles from the disk into it:

```bash
nemo bundle copy oci:/media/delivery/api.oci docker://registry.site.example.com/shop/api
```

Then remove `images: load` from the manifest, and change `remote`:

```yaml
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.site.example.com/shop/{{ .Component }}:{{ .Version }}
installations:
  - name: database
    bundle:
      version: 2.1.0
  - name: api
    bundle:
      version: 1.4.0
```

The copy does not change the bundle: its digest stays the same.
