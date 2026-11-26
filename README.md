# multica-operator

A Kubernetes operator for [Multica](https://github.com/multica-ai/multica).
It deploys a self-hosted installation and manages its workspaces, members,
service accounts, tokens, agents, skills, MCP servers, squads, projects,
workflows, autopilots, quick actions, runtimes, labels, issue statuses, and
properties as custom resources.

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
   and the web frontend. For an installation the operator does not run, see
   [External installations](docs/server.md#external-installations).
3. Expose it with your own Ingress or HTTPRoute
   ([sample](config/samples/ingress.yaml)): `/ws`, `/collab`, and, with
   `uploads`, `/uploads` go to `<name>:8080`, the rest to `<name>-web:3000`.
   Set `publicURL` to its URL, or realtime updates are rejected.
4. The operator creates its own account and writes its token to the
   `<name>-admin` Secret (`status.adminTokenSecretRef`). To use your own
   account, create that Secret with your token under `token` first.
5. Apply the other resources with `serverRef.name` and `workspaceRef.name`.

Every resource reports a `Ready` condition and retries missing references,
so apply order does not matter.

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
| `MulticaMCPServer` | A workspace MCP server, identified by name, for agents that list it in `mcpServerRefs` | `Delete` (default) or `Orphan` |
| `MulticaQuickAction` | A prompt for an agent or squad that members run on an issue | `Archive` (default), `Delete`, or `Orphan` |
| `MulticaRuntime` | The settings of a runtime a daemon registered, identified by ID or by daemon ID and provider | `Orphan` (default) or `Delete` once no agent is bound |

How unset fields, references, adoption, conflicts, and condition reasons work
is in [docs/resources.md](docs/resources.md).

## Runners

A runner registers runtimes as a `MulticaServiceAccount` with a
`MulticaToken`, and `MulticaAgent`s bind to them. See
[docs/runners.md](docs/runners.md).

## Documentation

- [docs/server.md](docs/server.md): `MulticaServer` configuration, metrics,
  the database, and external installations.
- [docs/resources.md](docs/resources.md): behaviour shared by all resources,
  and notes per kind.
- [docs/runners.md](docs/runners.md): runner identities, tokens, and
  runtimes.
- [CONTRIBUTING.md](CONTRIBUTING.md): building, testing, and releasing.
- [SECURITY.md](SECURITY.md): reporting a vulnerability.

## License

Apache-2.0
