# Environment and files

## Variables that nemo reads

| Variable | Use |
|---|---|
| `NEMO_HOME` | The folder of the saved manifests and of the records. Default: `~/.nemo`. The flag `--home` wins over it. |
| `NEMO_INSTALLER` | The gill that `nemo bundle build` puts in a bundle, instead of the one of this nemo. |
| `DOCKER_HOST`, `DOCKER_CONTEXT` | The Docker of the target, when the manifest gives no `host`, `context` or `socket`. |
| `DOCKER_TLS_VERIFY`, `DOCKER_TLS`, `DOCKER_CERT_PATH` | The TLS files for `DOCKER_HOST`. |
| `DOCKER_CONFIG` | The folder where `docker login` wrote the logins. Default: `~/.docker`. |
| `KUBECONFIG` | The kubeconfig, when the manifest gives none. |
| `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_PROFILE`, `AWS_REGION`... | Access to records in a bucket. nemo reads the same variables and files as the AWS tools. |
| `NO_COLOR` | If set, nemo prints no color. |
| `TERM` | With `dumb`, nemo shows no live view and opens no editor. |

nemo also reads the variables that your manifest names with `env`.

## Files that nemo keeps

```
~/.nemo/
├── current                  the name of the current stack
└── shop/
    ├── manifest.yaml        the saved manifest
    └── records/
        └── stack.json       the records
```

- Only your user can read these files.
- `manifest.yaml` exists if you saved the stack with `nemo stack create`, `nemo stack import` or `nemo installation install`.
- `records/` is elsewhere if the manifest has [`records`](manifest.md#records).
- The records have the outputs of the bundles in clear, even the sensitive ones. They have no credential and no sensitive parameter.
- `nemo stack rm shop` removes the saved manifest and the records.

## What nemo prints

| Where | What |
|---|---|
| Standard output | The result: a table, a plan, or JSON with `--format json`. |
| Error output | The progress, the warnings and the errors. |

## Exit status

nemo exits with `0` if the command succeeded, and `1` if it failed.
