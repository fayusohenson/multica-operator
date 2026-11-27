package fake

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/fayusohenson/multica-operator/internal/multicaapi"
)

// Runtimes follow the server's runtime.go and runtime_sharing.go. Daemons
// register them, which RegisterRuntime stands in for. Active tasks are not
// modeled, so only others' agents block restricting access; SetRuntimeBusy
// stands in for work in flight. IDs stand in for UUIDs, which the server
// returns lower-case.

func (s *Server) runtimeRoutes() map[string]func(*http.Request, []byte) (int, any) {
	return map[string]func(*http.Request, []byte) (int, any){
		"GET /api/runtimes":         s.listRuntimes,
		"PATCH /api/runtimes/{id}":  s.updateRuntime,
		"DELETE /api/runtimes/{id}": s.deleteRuntime,
	}
}

// RegisterRuntime stores an online private runtime owned by ownerID, as a
// daemon registering it does, and returns its ID. The runtime already
// registered for the daemon ID and provider keeps its ID.
func (s *Server) RegisterRuntime(workspaceID, daemonID, provider, ownerID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.runtimes {
		if o.ws == workspaceID && o.v.DaemonID == daemonID && o.v.Provider == provider && o.v.ProfileID == "" {
			o.v.Status = "online"
			return o.v.ID
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	rt := multicaapi.Runtime{ID: s.id("rt"), DaemonID: daemonID, Name: provider + " (" + daemonID + ")", Provider: provider,
		Status: "online", OwnerID: ownerID, Visibility: "private", SharedWith: []string{}, LastSeenAt: &now}
	s.runtimes[rt.ID] = &held[multicaapi.Runtime]{v: rt, ws: workspaceID}
	return rt.ID
}

// SetRuntimeProfile makes a runtime an instance of a live runtime profile.
func (s *Server) SetRuntimeProfile(id, profileID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runtimes[id].v.ProfileID = profileID
}

// SetRuntimeBusy stands in for work changing on a runtime: tasks still in
// flight when deleting it, and rows locked when changing its access.
func (s *Server) SetRuntimeBusy(id string, busy bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy[id] = busy
}

// ConnectQoder stands in for a Qoder Cloud connection in a workspace, which
// manages its qoder_cloud runtimes.
func (s *Server) ConnectQoder(workspaceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.qoder[workspaceID] = true
}

// Runtime returns a stored runtime.
func (s *Server) Runtime(id string) (multicaapi.Runtime, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.runtimes[id]
	if !ok {
		return multicaapi.Runtime{}, false
	}
	return o.v, true
}

// listRuntimes lists every runtime to a workspace owner or admin, and to
// others their own, those shared with them, and public ones.
func (s *Server) listRuntimes(r *http.Request, _ []byte) (int, any) {
	ws, _ := scoped(r)
	caller, role := s.caller(r), s.role(r, ws)
	return list(s.runtimes, r, func(rt multicaapi.Runtime) bool {
		return role == multicaapi.RoleOwner || role == "admin" || rt.OwnerID == caller || rt.Visibility == "public" ||
			rt.Visibility == "private" && slices.Contains(rt.SharedWith, caller)
	})
}

func (s *Server) updateRuntime(r *http.Request, body []byte) (int, any) {
	o, status := lookup(s.runtimes, r, "id")
	if o == nil {
		return status, nil
	}
	if !s.canEditRuntime(r, o) {
		return http.StatusForbidden, map[string]string{"error": "you can only edit your own runtimes"}
	}
	var in multicaapi.RuntimeRequest
	if json.Unmarshal(body, &in) != nil || in.Visibility != "" && in.Visibility != "private" && in.Visibility != "public" ||
		in.MaxConcurrentTasks != nil && (*in.MaxConcurrentTasks < 1 || *in.MaxConcurrentTasks > 50) {
		return http.StatusBadRequest, nil
	}
	rt := &o.v
	if in.Visibility != "" || in.SharedWith != nil {
		if s.busy[rt.ID] {
			return http.StatusConflict, map[string]string{
				"error": "runtime work is changing; retry to review the current plan.",
				"code":  multicaapi.CodeRuntimeAccessRevocationBusy,
			}
		}
		visibility, shared := rt.Visibility, rt.SharedWith
		if in.Visibility != "" {
			visibility, shared = in.Visibility, []string{}
		}
		if in.SharedWith != nil {
			shared = []string{}
			for _, id := range *in.SharedWith {
				id = strings.ToLower(id)
				if _, ok := s.members[[2]string{o.ws, id}]; !ok {
					return http.StatusBadRequest, map[string]string{"error": "invalid runtime share: every recipient must be a workspace member"}
				}
				if id != rt.OwnerID && !slices.Contains(shared, id) {
					shared = append(shared, id)
				}
			}
			slices.Sort(shared)
		}
		if visibility == "public" && len(shared) > 0 {
			return http.StatusBadRequest, map[string]string{"error": "invalid runtime share: shared_with requires private visibility"}
		}
		if visibility != rt.Visibility || !slices.Equal(shared, rt.SharedWith) {
			if rt.OwnerID != s.caller(r) {
				return http.StatusForbidden, map[string]string{"error": "only the runtime owner can change its visibility"}
			}
			if visibility == "private" && s.borrowed(rt, shared) {
				return http.StatusConflict, map[string]string{
					"error": "restricting runtime access will unbind affected agents, cancel their active runs, and pause their active autopilots; review and confirm first.",
					"code":  multicaapi.CodeRuntimeHasNonownerDependents,
				}
			}
			rt.Visibility, rt.SharedWith = visibility, shared
		}
	}
	if in.CustomName != nil {
		rt.CustomName = strings.TrimSpace(*in.CustomName)
	}
	if in.MaxConcurrentTasks != nil {
		rt.MaxConcurrentTasks = in.MaxConcurrentTasks
	}
	return http.StatusOK, *rt
}

// borrowed reports an unarchived agent on the runtime whose owner is neither
// the runtime's owner nor in shared.
func (s *Server) borrowed(rt *multicaapi.Runtime, shared []string) bool {
	for _, a := range s.agents {
		if a.RuntimeID == rt.ID && a.ArchivedAt == nil && a.owner != rt.OwnerID && !slices.Contains(shared, a.owner) {
			return true
		}
	}
	return false
}

func (s *Server) deleteRuntime(r *http.Request, _ []byte) (int, any) {
	o, status := lookup(s.runtimes, r, "id")
	if o == nil {
		return status, nil
	}
	switch {
	case !s.canEditRuntime(r, o):
		return http.StatusForbidden, map[string]string{"error": "you can only delete your own runtimes"}
	case o.v.Provider == "qoder_cloud" && s.qoder[o.ws]:
		return http.StatusConflict, map[string]string{"error": "disconnect Qoder to remove its runtime", "code": multicaapi.CodeRuntimeManagedByConnection}
	case o.v.ProfileID != "":
		return http.StatusConflict, map[string]string{
			"error": "this runtime is an instance of a runtime profile and cannot be deleted on its own.",
			"code":  multicaapi.CodeRuntimeProfileInstanceDeleteUnsupported,
		}
	}
	for _, a := range s.agents {
		if a.RuntimeID == o.v.ID && a.ArchivedAt == nil {
			return http.StatusConflict, map[string]string{
				"error": "cannot delete runtime: it has active agents bound to it. Reassign them or confirm unbinding them first.",
				"code":  multicaapi.CodeRuntimeHasActiveAgents,
			}
		}
	}
	if s.busy[o.v.ID] {
		return http.StatusConflict, map[string]string{"error": "the runtime still has tasks in flight; retry in a moment.", "code": multicaapi.CodeRuntimeDeleteNotDrained}
	}
	delete(s.runtimes, o.v.ID)
	return http.StatusOK, map[string]string{"status": "ok"}
}

// canEditRuntime reports a caller that owns the runtime or is a workspace
// owner or admin.
func (s *Server) canEditRuntime(r *http.Request, o *held[multicaapi.Runtime]) bool {
	role := s.role(r, o.ws)
	return o.v.OwnerID == s.caller(r) || role == multicaapi.RoleOwner || role == "admin"
}
