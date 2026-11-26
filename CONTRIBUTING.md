# Contributing

Start with the [README](README.md) and the [docs](docs/).

## Prerequisites

Requires [mise](https://mise.jdx.dev) or Go 1.27.

- `mise install` installs the pinned Go, golangci-lint, helm, jq, kind and
  kubectl from `.mise/config.toml`.
- Docker, for `mise run e2e`.

## Build and test

```sh
mise run build
mise run test
mise run lint
mise run gen  # deepcopy, CRDs, and RBAC
mise run e2e  # real Multica in a throwaway kind cluster (KEEP=1 keeps it)
```

- `build` writes `bin/multica-operator` with `CGO_ENABLED=0`.
- `test` runs `go test -race -count=1 ./...`. The `internal/provision`
  database tests skip unless `MULTICA_TEST_DATABASE_URL` points at a
  PostgreSQL server; CI runs them against `postgres:17`.
- `lint` runs `golangci-lint run` and `helm lint --quiet chart`. golangci-lint's
  default linters include `govet`, and its `gofmt` and `goimports`
  formatters are enabled in `.golangci.yml`, so there is no separate `vet`
  or `gofmt` task.
- `gen` regenerates `api/v1alpha1/zz_generated.deepcopy.go`, the CRDs in
  `chart/templates/crds/`, and `chart/templates/clusterrole.yaml`. Run it
  after changing `api/` or the RBAC markers in `internal/controller` or
  `cmd/multica-operator`, and commit the result.

Before a pull request, `build`, `test` and `lint` must pass, and `gen` must
leave the working tree clean.

## End-to-end suite

`mise run e2e` creates the kind cluster `multica-operator-e2e`, builds the
operator image, installs the chart from `./chart`, and runs a real Multica
against it. It deletes the cluster afterwards unless `KEEP=1`; a later run
reuses a kept cluster. `E2E_KUBECONFIG` sets the kubeconfig path (default
`/tmp/multica-operator-e2e.kubeconfig`) and `TIMEOUT` the wait per step
(default `10m`). On failure it prints the operator's logs and the state of
the `multica` namespace.

## CI

`.github/workflows/ci.yml` runs on pull requests, pushes to `main`, and by
hand:

- `lint`: `mise run lint`.
- `test`: `mise run test`, with a PostgreSQL service for the database tests.
- `generated files`: `mise run gen`, then fails if the tree changed or has
  untracked files, then renders the chart with `helm template chart`.
- `e2e`: `mise run e2e`, on every event except pull requests, so on `main`
  and by hand.

## Releases

Tags `v*` publish the image and chart to GHCR. Pushing one runs
`.github/workflows/release.yml`. It builds the linux/amd64 and linux/arm64
image from the `Dockerfile` and pushes it to
`ghcr.io/fayusohenson/multica-operator`, tagged with the version, its minor
and major versions, and `latest` for tags without a `-`. It then packages the
chart with the tag's version as chart and app version, pushes it to
`oci://ghcr.io/fayusohenson/multica-operator-chart`, and creates the GitHub
release.

## Ground rules

The security rules (credentials, TLS, image and action pinning) are in
[`SECURITY.md`](SECURITY.md).

## Reporting issues

Include the operator image tag or digest, the Kubernetes and Multica
versions, the affected resources with their `status.conditions` and secrets
redacted, and the operator's logs.
