# Security policy

## Supported versions

Only the latest release and `main` receive fixes.

## How to report a vulnerability

Do not open a public issue for a security problem.

Use GitHub private vulnerability reporting: open
https://github.com/fayusohenson/multica-operator/security/advisories/new

Include the operator image tag or digest, the chart version, your Kubernetes
and Multica versions, reproduction steps and impact. Redact secrets from logs
and manifests.

## What happens next

- We confirm your report within three business days.
- We prepare a fix on a private branch.
- We publish the fix in a patch release and a security advisory.
- We credit you in the advisory by default. Tell us if you want to stay
  anonymous.

## Scope

In scope:

- The operator binary and its image.
- The Helm chart in `chart/`.
- The samples in `config/samples/`.
- The CI workflows in `.github/workflows/`.

Out of scope:

- Multica upstream. Report those problems to Multica.
- Social engineering and attacks that need physical access.
- Reports from automated scanners without a working exploit or a clear
  impact.

## Hardening rules

These rules are security controls, not style rules. A change that weakens
one needs a security review in the pull request. No CI check enforces them
beyond what each rule names; reviewers do.

- No credentials in the repo or logs. Never commit a real token, key, or
  password.
- Tokens live only in Secrets. The operator writes every token it creates
  (the admin token, `MulticaToken`s, service account control tokens, and
  autopilot webhook tokens) to a Secret; no status field holds a token
  value.
- Do not log request or response bodies. The Multica API client
  (`internal/multicaapi/client.go`) sends the token only in the
  `Authorization` header, and its errors keep only the method, path, status,
  and the server's error message cut to 200 characters; it drops the
  wrapper that holds the full URL. An unparseable `DATABASE_URL` is reported
  without its value (`internal/provision/postgres.go`).
- Bootstrapping leaves one admin token. When the operator bootstraps its
  account, it revokes the account's earlier tokens, writes the new one to a Secret
  owned by the `MulticaServer`, and revokes it again if the Secret cannot be
  created. A Secret that already exists, such as one holding your own token,
  is used as is; a deleted one is bootstrapped again
  (`internal/controller/server_controller.go`).
- Never weaken TLS. No `InsecureSkipVerify` and no custom TLS config: the
  API client uses Go's default certificate verification. Plaintext HTTP is
  used only to the in-cluster Service of a `MulticaServer` the operator runs
  (`http://<name>.<namespace>.svc:8080`) and to an external `url` set to
  `http://`. The database connection is the exception: the operator and the
  backend reach the embedded PostgreSQL with `sslmode=disable`
  (`internal/controller/server_controller.go`), and an external `DATABASE_URL`
  without `sslmode` gets the pgx default, `prefer`, which tries TLS without
  verifying the certificate and falls back to plaintext. Set
  `sslmode=verify-full` in an external `DATABASE_URL` to require verified TLS.
- Pure Go, no cgo. The operator builds with `CGO_ENABLED=0` and runs on a
  distroless static image as the numeric non-root user 65532.
- Digest-pin the base images in the `Dockerfile`. Verify the digest by hand
  when you update one.
- Pin every GitHub Action by full commit SHA, with the version in a comment.
  Workflows default to `contents: read` and grant write permissions per
  workflow or job; the publishing chart job uses no caches.
