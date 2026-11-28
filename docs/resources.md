# Resources

How the kinds in the [README](../README.md#resources) behave, in common and per kind.

## Unset fields and references

Unset fields are left alone on the remote object; `skillIDs: []` and
`mcpServerIDs: []` detach all skills or MCP servers, a runtime's
`customName: ""` clears its custom name, and a workspace's `settings` only
sets the keys it lists. Fields naming another object take `name`, a resource in the same
namespace, or `id`. The admin account must be an owner or admin of the
workspaces it manages. Workflow handoffs and autopilots run by a squad can
only use another account's agents with `permissionMode: PublicTo`.

## Rechecks

Resources are rechecked every 10 minutes; a field the server changes or
ignores reports `NotConverged`.

## Adoption and Conflict

An object with an identity in the README's table that exists but was not
created by the resource reports `Conflict` and is left alone; set
`adoptionPolicy: Adopt` to manage it, and `deletionPolicy` then applies to it
too (`status.adopted`).

## Out-of-band deletion

A workspace deleted out of band is recreated, empty, under the same slug; one
the admin account lost access to reports `Conflict`. Squads and autopilots
archived out of band are created again; quick actions are restored.

## Refused deletion

A quick action Multica refuses to archive, because its assignee was archived
or may no longer be run by every member, is deleted instead. A quick action
Multica refuses to delete, and a project or MCP server the admin account may
not delete, is left in place with a Warning Event and the finalizer is
released.

## Update-only fields

A squad's `handoffMode` and an agent's `toolDetailsVisibility` cannot be set
on create, so they are applied right after it. Multica only lets a person change
`toolDetailsVisibility`; the admin account's token counts as one. Multica
v0.13.0 has no `toolDetailsVisibility`: there, setting it leaves the agent
NotConverged.

## Agent env and MCP server config

Multica never returns an agent's `env` values or an MCP server's config, so
they are written when the spec or a referenced Secret changes. Edits to an
agent's `env` made in Multica are corrected only when the number of variables
changes. An MCP server's config is rewritten only when the spec or its Secret
changes; edits made in Multica are not corrected.

## Private projects

A `Private` project is visible only to its members, so the operator keeps its
account a member; a workspace owner removed from one rejoins it, and an admin
reports `Conflict`.

## Workflow status mapping

A workflow change, or a project's `workflowRef` change, that would leave
issues on a status the workflow lacks reports `StatusMappingRequired`; the
workflow's `statusMapping` moves them.

## Paused autopilots

An autopilot the server pauses, e.g. when its agent loses its runtime, reports
`PausedByServer` until resumed in Multica.

## Condition reasons

Reasons ending in `Unavailable` name a referenced object or key that does not
exist, `Unresolved` one that is not ready yet, and `Conflict` an identity
clash. `Rejected` carries the server's reason for refusing a request, and
`ServerUnreachable` a Multica API that cannot be reached, e.g. during a
rollout. All are retried.

## Runtimes

A runtime is registered by its daemon or cloud bridge, so a `MulticaRuntime`
never creates one: it reports `RuntimeNotRegistered` until one matches, and
`match` follows the daemon when it registers the runtime under a new ID. Only
the runtime's owner may change its `visibility` and `sharedWith`; restricting
a runtime that others' agents or runs use reports `InUse` until they move or
the change is confirmed in Multica. A refused visibility or sharing change
(`InUse`, or an owner-only 403) also holds back the same request's
`customName` and `maxConcurrentTasks`, because the server stops at the access
check. With `deletionPolicy: Delete`, a runtime Multica refuses to delete (a
runtime profile instance, one a connection manages, or another member's when
the account is not a workspace owner or admin) is left in place with a Warning
Event. The oldest `MulticaRuntime` in the same namespace that selects a
runtime manages it and the others report `Conflict`; `MulticaRuntime`s in
different namespaces must not select the same runtime.

How agents bind to runtimes is in [docs/runners.md](runners.md).

## Members and invitations

Multica can only invite people: a `MulticaMember` reports `Invited` until the
person signs in and accepts, and is re-sent after the 7-day expiry; a declined
or revoked invitation is not re-sent until it would have expired. A pending
invitation lets that email sign up even with `ALLOW_SIGNUP=false` or outside
`ALLOWED_EMAILS`. Multica has no instance-wide admin; `role: Admin` makes the
person a workspace admin. Without `role`, the person is invited as a member
and their role is left alone. The owner's role is never changed. Use one
`MulticaMember` per workspace; for the same person and workspace, the oldest
manages the membership and the others report `Conflict`.

## Tokens

A token's value is only returned on creation: if its Secret is deleted, the
token reports `TokenValueLost`; recreate the `MulticaToken` to rotate it.
`expiresInDays` sets its lifetime; unset never expires.
