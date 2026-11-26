# MulticaServer

How to configure the Multica installation a `MulticaServer` runs or connects to.

## Environment and Secrets

The backend's environment is the `secretRef.name` Secret, then the variables
`publicURL` sets (`MULTICA_APP_URL` and `FRONTEND_ORIGIN`), overridden by
`env`.
`env` entries can read other Secrets with `valueFrom.secretKeyRef` and
reference earlier entries as `$(VAR)`; substituted values are not escaped.
Spec changes roll the backend at once, and Secret changes within 10 minutes;
ConfigMap references are not watched.

```yaml
env:
  - name: DATABASE_URL
    valueFrom: {secretKeyRef: {name: db, key: uri}}
  - name: REDIS_PASSWORD
    valueFrom: {secretKeyRef: {name: redis, key: password}}
  - name: REDIS_URL
    value: redis://:$(REDIS_PASSWORD)@redis:6379/0
```

## Settings most installations need

| Keys | Without them |
| --- | --- |
| `RESEND_API_KEY` or `SMTP_*` | Login codes only go to the backend log |
| `publicURL` (`MULTICA_APP_URL`, `FRONTEND_ORIGIN`) | Links and allowed origins point at localhost |
| `S3_*`, `AWS_*` | Files go to `uploads`, limiting the backend to one replica |
| `REDIS_URL` | No login rate limiting; replicas do not share realtime events |
| `ALLOW_SIGNUP`, `ALLOWED_EMAILS` | Anyone who can reach the server can sign up |
| `WORKSPACE_CREATION_ALLOWED_EMAILS` | Anyone can create workspaces. `DISABLE_WORKSPACE_CREATION` also stops the operator, so list its account's email here instead |

All settings are in Multica's
[`.env.example`](https://github.com/multica-ai/multica/blob/main/.env.example).

## Metrics

`metrics: {}` serves Prometheus metrics on the backend Service's unauthenticated
`metrics` port, 9090 by default.

## Database

Without `postgres`, set `DATABASE_URL`. The database needs the
[pgvector](https://github.com/pgvector/pgvector) extension and must be
reachable from the operator too.

Multica's API cannot yet create the first account or non-human accounts, so
the operator writes those to the database directly. Their addresses
end in `@multica-operator.invalid`. On an external `MulticaServer`, or if the
schema is unrecognized, the resource reports `ProvisioningUnsupported`.

## External installations

For an installation the operator does not run, set
`external: {url, adminTokenSecretRef}` instead; its `Ready` condition
reports whether the token authenticates.
