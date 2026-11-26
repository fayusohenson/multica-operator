# Runners

How a runner gets an identity, a token, and the runtimes its agents use.

1. A `MulticaServiceAccount` is a workspace's runner identity.
2. A `MulticaToken` with `accountRef` writes its token and `workspaceID` to a
   Secret for a runner. The runner registers runtimes as that account at the
   `MulticaServer`'s `status.publicURL`. Runners typically need that URL to
   be https with a publicly trusted certificate. `status.serviceURL` is for
   in-cluster HTTP clients.
   Deleting a `MulticaToken` with its default `deletionPolicy: Delete`
   revokes the token, so anything using it (for example a multica-ax
   bridge) stops; use `deletionPolicy: Orphan` for such tokens.
3. A `MulticaAgent` with the same `accountRef` can always use the runtimes
   the account registered. Set `runtimeID`, or `runtimeIDFrom` to read it
   from a ConfigMap key (default `runtimeID`) in its namespace that
   the runner's controller writes, or `runtimeRef` to name a `MulticaRuntime`,
   used once it finds a registered runtime in the agent's workspace and is
   not in `Conflict`.
   `agentIDConfigMap` writes the agent's ID to a ConfigMap under `agentID`,
   for runners that bind agents by ID.

A `MulticaRuntime` never creates a runtime; how it matches, shares, and
deletes one is in [Runtimes](resources.md#runtimes).

For runtimes that run each agent turn in an [AX](https://github.com/google/ax)
task, see [multica-ax](https://github.com/fayusohenson/multica-ax).
