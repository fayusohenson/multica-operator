package fake

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/fayusohenson/multica-operator/internal/multicaapi"
)

// Project members and resources follow the server's project_member.go,
// project_owner_recovery.go, and project_resource.go. A private project is
// visible to its members only.

func (s *Server) projectRoutes() map[string]func(*http.Request, []byte) (int, any) {
	return map[string]func(*http.Request, []byte) (int, any){
		"POST /api/projects/{id}/join":                     s.joinProject,
		"GET /api/projects/{id}/members":                   s.listProjectMembers,
		"POST /api/projects/{id}/members":                  s.addProjectMembers,
		"DELETE /api/projects/{id}/members/{userId}":       s.removeProjectMember,
		"GET /api/projects/{id}/resources":                 s.listProjectResources,
		"POST /api/projects/{id}/resources":                s.createProjectResource,
		"PUT /api/projects/{id}/resources/{resourceId}":    s.updateProjectResource,
		"DELETE /api/projects/{id}/resources/{resourceId}": s.deleteProjectResource,
	}
}

// keepAccess adds the caller and a member lead to a private project, as the
// server does on making it private and on a lead change.
func (p *project) keepAccess(caller string) {
	if p.Visibility != "private" {
		return
	}
	for _, id := range []string{caller, p.lead()} {
		if id != "" && !slices.Contains(p.members, id) {
			p.members = append(p.members, id)
		}
	}
}

func (p *project) lead() string {
	if p.LeadType == "member" {
		return p.LeadID
	}
	return ""
}

func (s *Server) joinProject(r *http.Request, _ []byte) (int, any) {
	ws, ok := scoped(r)
	p, found := s.projects[r.PathValue("id")]
	if !ok || !found || p.workspaceID != ws {
		return http.StatusNotFound, nil
	}
	if s.notOwned[ws] {
		return http.StatusForbidden, nil
	}
	if !slices.Contains(p.members, s.caller(r)) {
		p.members = append(p.members, s.caller(r))
	}
	return http.StatusOK, p.Project
}

func (s *Server) listProjectMembers(r *http.Request, _ []byte) (int, any) {
	p, status := s.project(r)
	if p == nil {
		return status, nil
	}
	out := []multicaapi.ProjectMember{}
	for _, id := range p.members {
		out = append(out, multicaapi.ProjectMember{UserID: id})
	}
	return http.StatusOK, map[string]any{"members": out, "total": len(out)}
}

func (s *Server) addProjectMembers(r *http.Request, body []byte) (int, any) {
	p, status := s.project(r)
	if p == nil {
		return status, nil
	}
	var in struct {
		UserIDs []string `json:"user_ids"`
	}
	if json.Unmarshal(body, &in) != nil || len(in.UserIDs) == 0 {
		return http.StatusBadRequest, nil
	}
	for _, id := range in.UserIDs {
		if !slices.Contains(p.members, id) {
			p.members = append(p.members, id)
		}
	}
	return s.listProjectMembers(r, nil)
}

func (s *Server) removeProjectMember(r *http.Request, _ []byte) (int, any) {
	p, status := s.project(r)
	if p == nil {
		return status, nil
	}
	id := r.PathValue("userId")
	if id == p.lead() {
		return conflict("change the project lead before removing the current lead")
	}
	i := slices.Index(p.members, id)
	if i < 0 {
		return http.StatusNotFound, nil
	}
	p.members = slices.Delete(p.members, i, i+1)
	return http.StatusNoContent, nil
}

func (s *Server) listProjectResources(r *http.Request, _ []byte) (int, any) {
	p, status := s.project(r)
	if p == nil {
		return status, nil
	}
	out := slices.Clone(p.resources)
	slices.SortStableFunc(out, func(a, b multicaapi.ProjectResource) int { return cmp.Compare(a.Position, b.Position) })
	return http.StatusOK, map[string]any{"resources": out, "total": len(out)}
}

// normalizeRepoRef trims a github_repo ref and drops its empty fields.
func normalizeRepoRef(raw json.RawMessage) (json.RawMessage, bool) {
	var ref multicaapi.GitRepoRef
	if json.Unmarshal(raw, &ref) != nil || strings.TrimSpace(ref.URL) == "" {
		return nil, false
	}
	ref.URL, ref.DefaultBranchHint, ref.Ref = strings.TrimSpace(ref.URL), strings.TrimSpace(ref.DefaultBranchHint), strings.TrimSpace(ref.Ref)
	out, _ := json.Marshal(ref)
	return out, true
}

func (s *Server) createProjectResource(r *http.Request, body []byte) (int, any) {
	p, status := s.project(r)
	if p == nil {
		return status, nil
	}
	var in multicaapi.ProjectResourceRequest
	if json.Unmarshal(body, &in) != nil || in.ResourceType != multicaapi.ResourceTypeGitHubRepo {
		return http.StatusBadRequest, nil
	}
	ref, ok := normalizeRepoRef(in.ResourceRef)
	if !ok {
		return http.StatusBadRequest, nil
	}
	if slices.ContainsFunc(p.resources, func(res multicaapi.ProjectResource) bool { return string(res.ResourceRef) == string(ref) }) {
		return conflict("this resource is already attached to the project")
	}
	res := multicaapi.ProjectResource{ID: s.id("resource"), ResourceType: in.ResourceType, ResourceRef: ref, Label: strings.TrimSpace(in.Label), Position: in.Position}
	p.resources = append(p.resources, res)
	return http.StatusCreated, res
}

func (s *Server) projectResource(r *http.Request) (*project, int, int) {
	p, status := s.project(r)
	if p == nil {
		return nil, 0, status
	}
	i := slices.IndexFunc(p.resources, func(res multicaapi.ProjectResource) bool { return res.ID == r.PathValue("resourceId") })
	if i < 0 {
		return nil, 0, http.StatusNotFound
	}
	return p, i, 0
}

func (s *Server) updateProjectResource(r *http.Request, body []byte) (int, any) {
	p, i, status := s.projectResource(r)
	if p == nil {
		return status, nil
	}
	var in multicaapi.ProjectResourceRequest
	if json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	ref, ok := normalizeRepoRef(in.ResourceRef)
	if !ok {
		return http.StatusBadRequest, nil
	}
	res := &p.resources[i]
	res.ResourceRef, res.Label, res.Position = ref, strings.TrimSpace(in.Label), in.Position
	return http.StatusOK, *res
}

func (s *Server) deleteProjectResource(r *http.Request, _ []byte) (int, any) {
	p, i, status := s.projectResource(r)
	if p == nil {
		return status, nil
	}
	p.resources = slices.Delete(p.resources, i, i+1)
	return http.StatusNoContent, nil
}

// ProjectMembers returns a stored project's members by user ID.
func (s *Server) ProjectMembers(id string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.projects[id].members)
}

// ProjectResources returns a stored project's resources.
func (s *Server) ProjectResources(id string) []multicaapi.ProjectResource {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.projects[id].resources)
}

// RemoveProjectMember removes a user from a project out of band.
func (s *Server) RemoveProjectMember(id, userID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.projects[id]
	p.members = slices.DeleteFunc(p.members, func(m string) bool { return m == userID })
}
