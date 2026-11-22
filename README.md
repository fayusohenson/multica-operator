# multica-operator

A Kubernetes operator for [Multica](https://github.com/multica-ai/multica).
It deploys a self-hosted installation and manages its workspaces, members,
service accounts, tokens, agents, skills, squads, projects, workflows,
autopilots, labels, issue statuses, and properties as custom resources.

> This is a community project, not affiliated with or endorsed by Multica.

## Install

```sh
helm install multica-operator oci://ghcr.io/fayusohenson/multica-operator-chart/multica-operator \
  -n multica-system --create-namespace
```

Requires Kubernetes 1.29 or later. CRDs are kept on `helm uninstall`.

## Usage

See [`config/samples/environment.yaml`](config/samples/environment.yaml).

1. Create a Secret with `JWT_SECRET`, plus `POSTGRES_PASSWORD` for the
   embedded database.
2. Apply a `MulticaServer`. It runs the backend, and optionally PostgreSQL
   and the web frontend. For an installation the operator does not run, set
   `external: {url, adminTokenSecretRef}` instead; its `Ready` condition
   reports whether the token authenticates.
3. Expose it with your own Ingress or HTTPRoute
   ([sample](config/samples/ingress.yaml)): `/ws`, `/collab`, and, with
   `uploads`, `/uploads` go to `<name>:8080`, the rest to `<name>-web:3000`.
   Set `publicURL` to its URL, or realtime updates are rejected; it sets
   `MULTICA_APP_URL` and `FRONTEND_ORIGIN`. Runners use `status.publicURL`.
4. The operator creates its own account and writes its token to the
   `<name>-admin` Secret (`status.adminTokenSecretRef`). To use your own
   account, create that Secret with your token under `token` first.
5. Apply the other resources with `serverRef.name` and `workspaceRef.name`.

Every resource reports a `Ready` condition and retries missing references,
so apply order does not matter.

## Configuration

The backend's environment is the `secretRef.name` Secret, then the variables
`publicURL` sets, overridden by `env`.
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

Most installations need:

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

`metrics: {}` serves Prometheus metrics on the backend Service's unauthenticated
`metrics` port, 9090 by default.

Without `postgres`, set `DATABASE_URL`. The database needs the
[pgvector](https://github.com/pgvector/pgvector) extension and must be
reachable from the operator too.

## Resources

| Kind | Manages | On delete |
| --- | --- | --- |
| `MulticaServer` | Backend, web frontend, and PostgreSQL Deployments and Services | Removed; PersistentVolumeClaims are kept |
| `MulticaWorkspace` | A workspace, identified by slug | `Orphan` (default) or `Delete` |
| `MulticaToken` | A token, written to a Secret under `token` and `workspaceID` | Revoked with `Delete` (default); kept, with its Secret, with `Orphan` |
| `MulticaAgent` | An agent on a runtime, identified by name | `Archive` (default) or `Orphan` |
| `MulticaProject` | A project | `Orphan` (default) or `Delete` |
| `MulticaServiceAccount` | A non-human workspace member | After the agents and tokens using it: membership removed and tokens revoked with `Delete` (default); kept with `Orphan` |
| `MulticaMember` | A person's invitation to a workspace, then their role | Invitation revoked; membership removed with `Delete` (default), kept with `Orphan` |
| `MulticaSkill` | A skill and its files, identified by name | `Delete` (default) or `Orphan` |
| `MulticaSquad` | A squad, its leader, and its members | `Archive` (default), for good, or `Orphan` |
| `MulticaAutopilot` | An autopilot and its schedule and webhook triggers; each webhook's `url`, `path`, and `token` are written to its `secretName` | `Archive` (default) or `Orphan` |
| `MulticaIssueWorkflow` | A workflow's statuses and handoffs, identified by name | `Orphan` (default) or `Delete` once unused |
| `MulticaLabel` | A label, identified by resource type and name | `Orphan` (default) or `Delete` |
| `MulticaIssueStatus` | A custom issue status, identified by key | `Orphan` (default) or `Archive`, for good, once unused |
| `MulticaProperty` | A custom issue property and its options, identified by name | `Orphan` (default) or `Archive` |

Unset fields are left alone on the remote object; `skillIDs: []` detaches
all skills. Fields naming another object take `name`, a resource in the same
namespace, or `id`. Resources are rechecked every 10 minutes; a field the
server changes or ignores reports `NotConverged`. The admin account must be an
owner or admin of the workspaces it manages. Workflow handoffs and autopilots
run by a squad can only use another account's agents with
`permissionMode: PublicTo`.

An object with an identity above that exists but was not created by the
resource reports `Conflict` and is left alone; set `adoptionPolicy: Adopt` to
manage it, and `deletionPolicy` then applies to it too (`status.adopted`). A
workspace deleted out of band is recreated, empty, under the same slug; one
the admin account lost access to reports `Conflict`. Squads and autopilots
archived out of band are created again.

A workflow change, or a project's `workflowRef` change, that would leave
issues on a status the workflow lacks reports `StatusMappingRequired`; the
workflow's `statusMapping` moves them. An autopilot the server pauses, e.g.
when its agent loses its runtime, reports `PausedByServer` until resumed in
Multica.

Reasons ending in `Unavailable` name a referenced object or key that does not
exist, `Unresolved` one that is not ready yet, and `Conflict` an identity
clash. `Rejected` carries the server's reason for refusing a request, and
`ServerUnreachable` a Multica API that cannot be reached, e.g. during a
rollout. All are retried.

Multica can only invite people: a `MulticaMember` reports `Invited` until the
person signs in and accepts, and is re-sent after the 7-day expiry; a declined
or revoked invitation is not re-sent until it would have expired. A pending
invitation lets that email sign up even with `ALLOW_SIGNUP=false` or outside
`ALLOWED_EMAILS`. Multica has no instance-wide admin; `role: Admin` makes the
person a workspace admin. Without `role`, the person is invited as a member
and their role is left alone. The owner's role is never changed. Use one
`MulticaMember` per workspace; for the same person and workspace, the oldest
manages the membership and the others report `Conflict`.

A token's value is only returned on creation: if its Secret is deleted, the
token reports `TokenValueLost`; recreate the `MulticaToken` to rotate it.
`expiresInDays` sets its lifetime; unset never expires.

Multica's API cannot yet create the first account or non-human accounts, so
the operator writes those to the database directly. Their addresses
end in `@multica-operator.invalid`. On an external `MulticaServer`, or if the
schema is unrecognized, the resource reports `ProvisioningUnsupported`.

## Runners

1. A `MulticaServiceAccount` is a workspace's runner identity.
2. A `MulticaToken` with `accountRef` writes its token and `workspaceID` to a
   Secret for a runner, which registers runtimes as that account at the
   `MulticaServer`'s `status.publicURL`, which runners typically need to be
   https with a publicly trusted certificate; `status.serviceURL` is for
   in-cluster HTTP clients.
3. A `MulticaAgent` with the same `accountRef` can always use the runtimes
   the account registered. Set `runtimeID`, or `runtimeIDFrom` to read it
   from a ConfigMap key (default `runtimeID`) in its namespace that
   the runner's controller writes. `agentIDConfigMap` writes the agent's ID
   to a ConfigMap under `agentID`, for runners that bind agents by ID.

## Development

Requires [mise](https://mise.jdx.dev) or Go 1.27.

```sh
mise run build
mise run test
mise run lint
mise run gen  # deepcopy, CRDs, and RBAC
mise run e2e  # real Multica in a throwaway kind cluster (KEEP=1 keeps it)
```

CI runs `e2e` on `main`. Tags `v*` publish the image and chart to GHCR.

## License

Apache-2.0
