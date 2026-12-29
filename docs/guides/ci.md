# Continuous delivery

A pipeline does three things with nemo: it builds a bundle, publishes it, and deploys the stack that uses it.

In a pipeline, nemo:

- opens no editor and asks no question;
- prints one line for each change on the error output, and the result on the standard output;
- returns when every service is ready, with the status `0`, or `1` if something failed.

## Build and publish

Build the images as you do today, then the bundle:

```bash
docker build -t registry.example.com/build/shop-api:"$VERSION" api/
docker push registry.example.com/build/shop-api:"$VERSION"
nemo bundle build -f api/compose.yaml --version "$VERSION" \
  --image shop-api:latest=docker://registry.example.com/build/shop-api:"$VERSION" \
  -o docker://registry.example.com/shop/api
```

nemo uses the logins of `docker login`. See [Writing bundles](bundles.md).

## Share the records

A pipeline often runs on a new machine each time. The records in the home of nemo would be lost, and nemo would no longer know what it installed. Put them in a bucket:

```yaml
# deploy/staging.yaml
schemaVersion: 1
name: shop-staging
records: s3://shop-deployments/records?region=eu-west-1
target:
  orchestrator: swarm
  host: ssh://deploy@staging.example.com
remote: docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}
credentials:
  - name: database-password
    source:
      env: DATABASE_PASSWORD
installations:
  - name: database
    bundle:
      version: 2.1.0
  - name: api
    bundle:
      version: 1.4.0
```

Give the access keys of the bucket in the variables of the job, such as `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`. Read [Records](stacks.md#records) first: who can write the records can run code on the target.

## Deploy

```bash
nemo up -f deploy/staging.yaml
```

Keep one manifest for each environment in Git, and give each stack its own name, such as `shop-staging`. To deploy a new version, change it in the manifest and run `nemo up`. To deploy one bundle alone, name it: `nemo up -f deploy/staging.yaml api`.

### Show the plan in a pull request

```bash
nemo up -f deploy/staging.yaml --dry-run
```

This checks the manifest, the bundles and the credentials, and changes nothing. It needs access to the target, the records and the credentials.

### Two jobs at once

If another command changes the same stack, nemo waits for one minute, then fails. Give more time to a pipeline whose deployments are long:

```bash
nemo up -f deploy/staging.yaml --lock-timeout 15m
```

`--lock-timeout 0` does not wait.

If a job is killed, its lock stays in the bucket. The next job fails and prints the ID of the lock. Check that the first job has ended, then run `nemo stack unlock -f deploy/staging.yaml ID`. To avoid this, let your CI stop jobs with a signal and wait a little: nemo then stops the installers and removes its lock.

## Read the result in a script

| Flag | Output | Content |
|---|---|---|
| `--format json` | standard | The result, or the error. One JSON document. |
| `--progress plain` | error | One line for each change. The default outside a terminal. |
| `--progress json` | error | One JSON event for each line. |

```bash
nemo up -f deploy/staging.yaml --format json > result.json
jq -r '.nodes[] | "\(.id) \(.status)"' result.json
```

`nodes` has one entry for each action of the plan:

| Field | Meaning |
|---|---|
| `id` | What the action is about, such as `installation:api`. |
| `status` | `done`, `unchanged`, `failed`, `not run` or `canceled`. |
| `error` | Why it failed. |
| `blockedBy` | What failed before it, if it did not run. |

If the command cannot start, the document has `error`, and `diagnostics` with one entry for each problem.

With `--dry-run --format json`, the document is the plan: `nodes` has the `id`, the `action` and the causes of each action.

> [!WARNING]
> `nemo installation inspect`, `outputs` and `invoke` with `--format json` print the sensitive outputs in clear. Do not send them to the log of the job.

## A stack for each pull request

Use the bundles that the job just built, and a name of its own. `nemo stack import` can change the name and the remote:

```bash
export NEMO_HOME="$PWD/.nemo-home"
nemo stack import deploy/ci.yaml --name "shop-pr-$PR" \
  --remote "oci:$PWD/build/{{ .Component }}.oci"
nemo up
./run-tests.sh
nemo down -v --rmi all
```

```yaml
# deploy/ci.yaml
schemaVersion: 1
name: shop
target:
  orchestrator: compose
  images: load
installations:
  - name: database
    bundle:
      version: 2.1.0
  - name: api
    bundle:
      version: 1.4.0
```

Two stacks with different names can share a Docker, if they do not publish the same port. Run `nemo down` even if the tests fail.

## GitHub Actions

```yaml
name: Deploy

on:
  push:
    branches:
      - main

concurrency: staging

jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4

      - name: Install nemo
        env:
          GH_TOKEN: ${{ github.token }}
        run: |
          gh release download --repo sntns/nemo --pattern 'nemo_*_linux_amd64.tar.gz' --output - \
            | sudo tar -xz -C /usr/local/bin nemo

      - uses: docker/login-action@v3
        with:
          registry: registry.example.com
          username: ${{ secrets.REGISTRY_USER }}
          password: ${{ secrets.REGISTRY_PASSWORD }}

      - name: Prepare SSH
        env:
          SSH_KEY: ${{ secrets.STAGING_SSH_KEY }}
          SSH_KNOWN_HOSTS: ${{ secrets.STAGING_KNOWN_HOSTS }}
        run: |
          mkdir -p ~/.ssh
          install -m 600 /dev/null ~/.ssh/id_ed25519
          echo "$SSH_KEY" > ~/.ssh/id_ed25519
          echo "$SSH_KNOWN_HOSTS" >> ~/.ssh/known_hosts

      - name: Deploy
        env:
          AWS_ACCESS_KEY_ID: ${{ secrets.RECORDS_ACCESS_KEY_ID }}
          AWS_SECRET_ACCESS_KEY: ${{ secrets.RECORDS_SECRET_ACCESS_KEY }}
          DATABASE_PASSWORD: ${{ secrets.STAGING_DATABASE_PASSWORD }}
        run: nemo up -f deploy/staging.yaml --lock-timeout 15m
```
