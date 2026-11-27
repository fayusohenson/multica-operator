package fake

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/fayusohenson/multica-operator/internal/multicaapi"
)

// Members and invitations follow the server's workspace.go and
// invitation.go. The caller is taken to be a workspace admin, not an owner,
// so changing or removing an owner returns HTTP 403. Guests are not modeled.
// The routes return HTTP 404 for a workspace the server does not hold, as the
// server does for a deleted workspace or one the caller is not a member of.

// recipientLimit is the server's default invitations per email per 24 hours.
const recipientLimit = 6

// workspaceRoute answers 404 for an unknown workspace.
func (s *Server) workspaceRoute(h func(*http.Request, []byte) (int, any)) func(*http.Request, []byte) (int, any) {
	return func(r *http.Request, body []byte) (int, any) {
		if _, ok := s.workspaces[r.PathValue("id")]; !ok {
			return http.StatusNotFound, nil
		}
		return h(r, body)
	}
}

// AddWorkspace stores a workspace with a given ID.
func (s *Server) AddWorkspace(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.workspaces[id] = &multicaapi.Workspace{ID: id, Name: id, Slug: id}
}

func (s *Server) email(userID string) string {
	for email, id := range s.users {
		if id == userID {
			return email
		}
	}
	return ""
}

func (s *Server) memberJSON(userID string, m *member) multicaapi.Member {
	email := s.email(userID)
	return multicaapi.Member{ID: m.id, UserID: userID, Role: m.role, Email: email}
}

func (s *Server) memberByID(workspaceID, id string) (string, *member) {
	for k, m := range s.members {
		if k[0] == workspaceID && m.id == id {
			return k[1], m
		}
	}
	return "", nil
}

func (s *Server) listMembers(r *http.Request, _ []byte) (int, any) {
	ws := r.PathValue("id")
	out := []multicaapi.Member{}
	for k, m := range s.members {
		if k[0] == ws {
			out = append(out, s.memberJSON(k[1], m))
		}
	}
	slices.SortFunc(out, func(a, b multicaapi.Member) int { return strings.Compare(a.ID, b.ID) })
	return http.StatusOK, out
}

func normalizeRole(role string) (string, bool) {
	if role == "" {
		return "member", true
	}
	role = strings.TrimSpace(role)
	return role, role == multicaapi.RoleOwner || role == "admin" || role == "member"
}

func (s *Server) createInvitation(r *http.Request, body []byte) (int, any) {
	ws := r.PathValue("id")
	var in multicaapi.InvitationRequest
	if json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	role, ok := normalizeRole(in.Role)
	if email == "" || !ok || role == multicaapi.RoleOwner {
		return http.StatusBadRequest, nil
	}
	userID, known := s.users[email]
	if _, ok := s.members[[2]string{ws, userID}]; known && ok {
		return http.StatusConflict, map[string]string{"error": "user is already a member"}
	}
	now := time.Now()
	for _, inv := range s.invitations {
		if inv.WorkspaceID != ws || inv.InviteeEmail != email || inv.Status != "pending" {
			continue
		}
		if !inv.expiresAt.After(now) {
			inv.Status = "expired"
			continue
		}
		return http.StatusConflict, map[string]string{"error": "invitation already pending for this email"}
	}
	sent := 0
	for _, inv := range s.invitations {
		if inv.InviteeEmail == email && now.Sub(inv.createdAt) < 24*time.Hour {
			sent++
		}
	}
	if sent >= recipientLimit {
		return http.StatusTooManyRequests, nil
	}
	inv := &invitation{createdAt: now, expiresAt: now.Add(7 * 24 * time.Hour).UTC().Truncate(time.Second)}
	inv.Invitation = multicaapi.Invitation{ID: s.id("inv"), WorkspaceID: ws, InviteeEmail: email, Role: role, Status: "pending"}
	s.invitations[inv.ID] = inv
	return http.StatusCreated, inv.json()
}

func (inv *invitation) json() multicaapi.Invitation {
	out := inv.Invitation
	out.ExpiresAt = &inv.expiresAt
	return out
}

func (s *Server) listInvitations(r *http.Request, _ []byte) (int, any) {
	ws := r.PathValue("id")
	out := []multicaapi.Invitation{}
	for _, inv := range s.invitations {
		if inv.WorkspaceID == ws && inv.Status == "pending" && inv.expiresAt.After(time.Now()) {
			out = append(out, inv.json())
		}
	}
	slices.SortFunc(out, func(a, b multicaapi.Invitation) int { return strings.Compare(a.ID, b.ID) })
	return http.StatusOK, out
}

func (s *Server) revokeInvitation(r *http.Request, _ []byte) (int, any) {
	inv, ok := s.invitations[r.PathValue("invitationId")]
	if !ok || inv.WorkspaceID != r.PathValue("id") || inv.Status != "pending" {
		return http.StatusNotFound, nil
	}
	inv.Status = "revoked"
	return http.StatusNoContent, nil
}

func (s *Server) updateMember(r *http.Request, body []byte) (int, any) {
	ws := r.PathValue("id")
	userID, m := s.memberByID(ws, r.PathValue("memberId"))
	if m == nil {
		return http.StatusNotFound, nil
	}
	var in multicaapi.MemberRequest
	if json.Unmarshal(body, &in) != nil || strings.TrimSpace(in.Role) == "" {
		return http.StatusBadRequest, nil
	}
	role, ok := normalizeRole(in.Role)
	if !ok {
		return http.StatusBadRequest, nil
	}
	if m.role == multicaapi.RoleOwner || role == multicaapi.RoleOwner {
		return http.StatusForbidden, nil
	}
	m.role = role
	return http.StatusOK, s.memberJSON(userID, m)
}

func (s *Server) deleteMember(r *http.Request, _ []byte) (int, any) {
	ws := r.PathValue("id")
	userID, m := s.memberByID(ws, r.PathValue("memberId"))
	if m == nil {
		return http.StatusNotFound, nil
	}
	if m.role == multicaapi.RoleOwner {
		return http.StatusForbidden, nil
	}
	delete(s.members, [2]string{ws, userID})
	return http.StatusNoContent, nil
}

// Invitation returns a stored invitation, whatever its status.
func (s *Server) Invitation(id string) (multicaapi.Invitation, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inv, ok := s.invitations[id]
	if !ok {
		return multicaapi.Invitation{}, false
	}
	return inv.json(), true
}

// AcceptInvitation accepts a pending invitation as its invitee, signing them
// up if needed, and returns the new member's ID.
func (s *Server) AcceptInvitation(id string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inv, ok := s.invitations[id]
	if !ok || inv.Status != "pending" || !inv.expiresAt.After(time.Now()) {
		return "", false
	}
	userID, ok := s.users[inv.InviteeEmail]
	if !ok {
		userID = s.id("user")
		s.users[inv.InviteeEmail] = userID
	}
	inv.Status = "accepted"
	return s.setMember(inv.WorkspaceID, userID, inv.Role).id, true
}

// DeclineInvitation declines a pending invitation as its invitee.
func (s *Server) DeclineInvitation(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if inv, ok := s.invitations[id]; ok && inv.Status == "pending" {
		inv.Status = "declined"
	}
}

// ExpireInvitation moves an invitation's expiry into the past.
func (s *Server) ExpireInvitation(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if inv, ok := s.invitations[id]; ok {
		inv.expiresAt = time.Now().Add(-time.Minute)
	}
}

// role returns the caller's role in a workspace. The admin token's user is an
// admin unless SetMember gives it another role.
func (s *Server) role(r *http.Request, ws string) string {
	caller, role := s.caller(r), ""
	if caller == AdminUserID {
		role = "admin"
	}
	if m, ok := s.members[[2]string{ws, caller}]; ok {
		role = m.role
	}
	return role
}

// manager reports a caller who is a workspace owner or admin.
func (s *Server) manager(r *http.Request, ws string) bool {
	role := s.role(r, ws)
	return role == multicaapi.RoleOwner || role == "admin"
}

var insufficientPermissions = map[string]string{"error": "insufficient permissions"}
