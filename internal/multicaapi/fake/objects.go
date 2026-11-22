package fake

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/fayusohenson/multica-operator/internal/multicaapi"
)

// Skills, squads, labels, issue statuses, properties, autopilots, and
// workflows follow the server's handlers of the same names, for an admin
// caller.

type held[T any] struct {
	v  T
	ws string
}

type autopilot struct {
	multicaapi.Autopilot
	triggers []multicaapi.AutopilotTrigger
	secrets  map[string]string
}

type squad struct {
	multicaapi.Squad
	members []multicaapi.SquadMember
}

func (s *Server) objectRoutes() map[string]func(*http.Request, []byte) (int, any) {
	return map[string]func(*http.Request, []byte) (int, any){
		"GET /api/skills":                                        s.listSkills,
		"POST /api/skills":                                       s.createSkill,
		"GET /api/skills/{id}":                                   s.getSkill,
		"PUT /api/skills/{id}":                                   s.updateSkill,
		"DELETE /api/skills/{id}":                                s.deleteSkill,
		"POST /api/squads":                                       s.createSquad,
		"GET /api/squads/{id}":                                   s.getSquad,
		"PUT /api/squads/{id}":                                   s.updateSquad,
		"DELETE /api/squads/{id}":                                s.archiveSquad,
		"GET /api/squads/{id}/members":                           s.listSquadMembers,
		"POST /api/squads/{id}/members":                          s.addSquadMember,
		"DELETE /api/squads/{id}/members":                        s.removeSquadMember,
		"PATCH /api/squads/{id}/members/role":                    s.setSquadMemberRole,
		"GET /api/labels":                                        s.listLabels,
		"POST /api/labels":                                       s.createLabel,
		"GET /api/labels/{id}":                                   s.getLabel,
		"PUT /api/labels/{id}":                                   s.updateLabel,
		"DELETE /api/labels/{id}":                                s.deleteLabel,
		"GET /api/issue-statuses":                                s.listStatuses,
		"POST /api/issue-statuses":                               s.createStatus,
		"PATCH /api/issue-statuses/{id}":                         s.updateStatus,
		"DELETE /api/issue-statuses/{id}":                        s.archiveStatus,
		"GET /api/properties":                                    s.listProperties,
		"POST /api/properties":                                   s.createProperty,
		"GET /api/properties/{id}":                               s.getProperty,
		"PATCH /api/properties/{id}":                             s.updateProperty,
		"POST /api/autopilots":                                   s.createAutopilot,
		"GET /api/autopilots/{id}":                               s.getAutopilot,
		"PATCH /api/autopilots/{id}":                             s.updateAutopilot,
		"DELETE /api/autopilots/{id}":                            s.archiveAutopilot,
		"POST /api/autopilots/{id}/triggers":                     s.createTrigger,
		"PATCH /api/autopilots/{id}/triggers/{tid}":              s.updateTrigger,
		"DELETE /api/autopilots/{id}/triggers/{tid}":             s.deleteTrigger,
		"PUT /api/autopilots/{id}/triggers/{tid}/signing-secret": s.setSigningSecret,
		"GET /api/issue-workflows":                               s.listWorkflows,
		"POST /api/issue-workflows":                              s.createWorkflow,
		"GET /api/issue-workflows/{id}":                          s.getWorkflow,
		"PATCH /api/issue-workflows/{id}":                        s.updateWorkflow,
		"DELETE /api/issue-workflows/{id}":                       s.deleteWorkflow,
		"POST /api/projects/{id}/workflow":                       s.setProjectWorkflow,
	}
}

// lookup returns the object with the path's id in the request's workspace.
func lookup[T any](objs map[string]*held[T], r *http.Request, id string) (*held[T], int) {
	ws, ok := scoped(r)
	if !ok {
		return nil, http.StatusBadRequest
	}
	o, ok := objs[r.PathValue(id)]
	if !ok || o.ws != ws {
		return nil, http.StatusNotFound
	}
	return o, 0
}

func list[T any](objs map[string]*held[T], r *http.Request, keep func(T) bool) (int, []T) {
	ws, ok := scoped(r)
	if !ok {
		return http.StatusBadRequest, nil
	}
	out := []T{}
	for _, o := range objs {
		if o.ws == ws && keep(o.v) {
			out = append(out, o.v)
		}
	}
	return http.StatusOK, out
}

func conflict(msg string) (int, any) {
	return http.StatusConflict, map[string]string{"error": msg}
}

func taken[T any](objs map[string]*held[T], ws string, same func(T) bool) bool {
	for _, o := range objs {
		if o.ws == ws && same(o.v) {
			return true
		}
	}
	return false
}

func (s *Server) listSkills(r *http.Request, _ []byte) (int, any) {
	status, out := list(s.skills, r, func(multicaapi.Skill) bool { return true })
	for i := range out {
		out[i].Content, out[i].Files = "", nil
	}
	return status, out
}

func (s *Server) createSkill(r *http.Request, body []byte) (int, any) {
	ws, ok := scoped(r)
	var sk multicaapi.Skill
	if !ok || json.Unmarshal(body, &sk) != nil || sk.Name == "" {
		return http.StatusBadRequest, nil
	}
	if taken(s.skills, ws, func(o multicaapi.Skill) bool { return o.Name == sk.Name }) {
		return conflict("a skill with this name already exists")
	}
	sk.ID = s.id("skill")
	if sk.Files == nil {
		sk.Files = []multicaapi.SkillFile{}
	}
	s.skills[sk.ID] = &held[multicaapi.Skill]{v: sk, ws: ws}
	return http.StatusCreated, sk
}

func (s *Server) getSkill(r *http.Request, _ []byte) (int, any) {
	o, status := lookup(s.skills, r, "id")
	if o == nil {
		return status, nil
	}
	return http.StatusOK, o.v
}

func (s *Server) updateSkill(r *http.Request, body []byte) (int, any) {
	o, status := lookup(s.skills, r, "id")
	if o == nil {
		return status, nil
	}
	var in multicaapi.SkillRequest
	if json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	if in.Name != "" && in.Name != o.v.Name && taken(s.skills, o.ws, func(sk multicaapi.Skill) bool { return sk.Name == in.Name }) {
		return conflict("a skill with this name already exists")
	}
	setIf(&o.v.Name, in.Name)
	setIf(&o.v.Description, in.Description)
	setIf(&o.v.Content, in.Content)
	if in.Files != nil {
		// The server stores files in its own order.
		o.v.Files = slices.Clone(*in.Files)
		slices.Reverse(o.v.Files)
	}
	return http.StatusOK, o.v
}

func (s *Server) deleteSkill(r *http.Request, _ []byte) (int, any) {
	o, status := lookup(s.skills, r, "id")
	if o == nil {
		return status, nil
	}
	delete(s.skills, o.v.ID)
	return http.StatusNoContent, nil
}

func setIf(dst *string, v string) {
	if v != "" {
		*dst = v
	}
}

func (s *Server) createSquad(r *http.Request, body []byte) (int, any) {
	ws, ok := scoped(r)
	var sq squad
	if !ok || json.Unmarshal(body, &sq.Squad) != nil || sq.Name == "" || sq.LeaderID == "" {
		return http.StatusBadRequest, nil
	}
	sq.ID, sq.Instructions = s.id("squad"), ""
	sq.members = []multicaapi.SquadMember{{MemberType: "agent", MemberID: sq.LeaderID, Role: "leader"}}
	s.squads[sq.ID] = &held[*squad]{v: &sq, ws: ws}
	return http.StatusCreated, sq.Squad
}

func (s *Server) getSquad(r *http.Request, _ []byte) (int, any) {
	o, status := lookup(s.squads, r, "id")
	if o == nil {
		return status, nil
	}
	return http.StatusOK, o.v.Squad
}

func (s *Server) updateSquad(r *http.Request, body []byte) (int, any) {
	o, status := lookup(s.squads, r, "id")
	if o == nil {
		return status, nil
	}
	var in multicaapi.SquadRequest
	if json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	sq := o.v
	setIf(&sq.Name, in.Name)
	setIf(&sq.Description, in.Description)
	setIf(&sq.Instructions, in.Instructions)
	if in.LeaderID != "" && in.LeaderID != sq.LeaderID {
		sq.LeaderID = in.LeaderID
		if !slices.ContainsFunc(sq.members, func(m multicaapi.SquadMember) bool { return m.MemberType == "agent" && m.MemberID == in.LeaderID }) {
			sq.members = append(sq.members, multicaapi.SquadMember{MemberType: "agent", MemberID: in.LeaderID, Role: "leader"})
		}
	}
	return http.StatusOK, sq.Squad
}

func (s *Server) archiveSquad(r *http.Request, _ []byte) (int, any) {
	o, status := lookup(s.squads, r, "id")
	if o == nil {
		return status, nil
	}
	if o.v.ArchivedAt != nil {
		return http.StatusBadRequest, map[string]string{"error": "squad is already archived"}
	}
	now := "2026-01-01T00:00:00Z"
	o.v.ArchivedAt = &now
	return http.StatusNoContent, nil
}

func (s *Server) listSquadMembers(r *http.Request, _ []byte) (int, any) {
	o, status := lookup(s.squads, r, "id")
	if o == nil {
		return status, nil
	}
	return http.StatusOK, o.v.members
}

func squadMemberIndex(sq *squad, m multicaapi.SquadMember) int {
	return slices.IndexFunc(sq.members, func(c multicaapi.SquadMember) bool {
		return c.MemberType == m.MemberType && c.MemberID == m.MemberID
	})
}

func (s *Server) addSquadMember(r *http.Request, body []byte) (int, any) {
	o, status := lookup(s.squads, r, "id")
	if o == nil {
		return status, nil
	}
	var m multicaapi.SquadMember
	if json.Unmarshal(body, &m) != nil || m.MemberType != "agent" && m.MemberType != "member" || m.MemberID == "" {
		return http.StatusBadRequest, nil
	}
	if squadMemberIndex(o.v, m) >= 0 {
		return conflict("member already in squad")
	}
	o.v.members = append(o.v.members, m)
	return http.StatusCreated, m
}

func (s *Server) removeSquadMember(r *http.Request, body []byte) (int, any) {
	o, status := lookup(s.squads, r, "id")
	if o == nil {
		return status, nil
	}
	var m multicaapi.SquadMember
	if json.Unmarshal(body, &m) != nil {
		return http.StatusBadRequest, nil
	}
	if m.MemberType == "agent" && m.MemberID == o.v.LeaderID {
		return http.StatusBadRequest, map[string]string{"error": "cannot remove the squad leader; change leader first"}
	}
	i := squadMemberIndex(o.v, m)
	if i < 0 {
		return http.StatusNotFound, nil
	}
	o.v.members = slices.Delete(o.v.members, i, i+1)
	return http.StatusNoContent, nil
}

func (s *Server) setSquadMemberRole(r *http.Request, body []byte) (int, any) {
	o, status := lookup(s.squads, r, "id")
	if o == nil {
		return status, nil
	}
	var m multicaapi.SquadMember
	if json.Unmarshal(body, &m) != nil {
		return http.StatusBadRequest, nil
	}
	i := squadMemberIndex(o.v, m)
	if i < 0 {
		return http.StatusNotFound, nil
	}
	o.v.members[i].Role = m.Role
	return http.StatusOK, o.v.members[i]
}

func (s *Server) listLabels(r *http.Request, _ []byte) (int, any) {
	typ := r.URL.Query().Get("resource_type")
	status, out := list(s.labels, r, func(l multicaapi.Label) bool { return l.ResourceType == typ })
	return status, map[string]any{"labels": out, "total": len(out)}
}

func (s *Server) createLabel(r *http.Request, body []byte) (int, any) {
	ws, ok := scoped(r)
	l := multicaapi.Label{ResourceType: "issue"}
	if !ok || json.Unmarshal(body, &l) != nil || l.Name == "" || l.Color == "" {
		return http.StatusBadRequest, nil
	}
	if taken(s.labels, ws, func(o multicaapi.Label) bool {
		return o.ResourceType == l.ResourceType && strings.EqualFold(o.Name, l.Name)
	}) {
		return conflict("a label with that name already exists")
	}
	l.ID = s.id("label")
	s.labels[l.ID] = &held[multicaapi.Label]{v: l, ws: ws}
	return http.StatusCreated, l
}

func (s *Server) getLabel(r *http.Request, _ []byte) (int, any) {
	o, status := lookup(s.labels, r, "id")
	if o == nil {
		return status, nil
	}
	return http.StatusOK, o.v
}

func (s *Server) updateLabel(r *http.Request, body []byte) (int, any) {
	o, status := lookup(s.labels, r, "id")
	if o == nil {
		return status, nil
	}
	var in multicaapi.LabelRequest
	if json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	setIf(&o.v.Name, in.Name)
	setIf(&o.v.Description, in.Description)
	setIf(&o.v.Color, in.Color)
	return http.StatusOK, o.v
}

func (s *Server) deleteLabel(r *http.Request, _ []byte) (int, any) {
	o, status := lookup(s.labels, r, "id")
	if o == nil {
		return status, nil
	}
	delete(s.labels, o.v.ID)
	return http.StatusNoContent, nil
}

func (s *Server) listStatuses(r *http.Request, _ []byte) (int, any) {
	archived := r.URL.Query().Get("include_archived") == "true"
	status, out := list(s.statuses, r, func(st multicaapi.IssueStatus) bool { return archived || st.ArchivedAt == nil })
	return status, map[string]any{"statuses": out, "total": len(out)}
}

// legacyCategory is how the server reports a custom status's category.
var legacyCategory = map[string]string{"unstarted": "todo", "started": "in_progress", "done": "done", "closed": "cancelled"}

func (s *Server) createStatus(r *http.Request, body []byte) (int, any) {
	ws, ok := scoped(r)
	var st multicaapi.IssueStatus
	if !ok || json.Unmarshal(body, &st) != nil || st.Key == "" || st.Name == "" || legacyCategory[st.Category] == "" {
		return http.StatusBadRequest, nil
	}
	if taken(s.statuses, ws, func(o multicaapi.IssueStatus) bool {
		return o.Key == st.Key || o.ArchivedAt == nil && strings.EqualFold(o.Name, st.Name)
	}) {
		return conflict("a status with this key or name already exists")
	}
	st.ID, st.Category = s.id("status"), legacyCategory[st.Category]
	s.statuses[st.ID] = &held[multicaapi.IssueStatus]{v: st, ws: ws}
	return http.StatusCreated, st
}

func (s *Server) updateStatus(r *http.Request, body []byte) (int, any) {
	o, status := lookup(s.statuses, r, "id")
	if o == nil {
		return status, nil
	}
	var in multicaapi.IssueStatusRequest
	if json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	if o.v.ArchivedAt != nil {
		return conflict("archived statuses cannot be modified")
	}
	setIf(&o.v.Name, in.Name)
	setIf(&o.v.Description, in.Description)
	setIf(&o.v.Color, in.Color)
	setIf(&o.v.Icon, in.Icon)
	return http.StatusOK, o.v
}

func (s *Server) archiveStatus(r *http.Request, _ []byte) (int, any) {
	o, status := lookup(s.statuses, r, "id")
	if o == nil {
		return status, nil
	}
	if s.inUse[o.v.Key] {
		return http.StatusConflict, map[string]string{"error": "status is in use", "code": "issue_status_in_use"}
	}
	now := "2026-01-01T00:00:00Z"
	o.v.ArchivedAt = &now
	return http.StatusOK, o.v
}

func (s *Server) listProperties(r *http.Request, _ []byte) (int, any) {
	archived := r.URL.Query().Get("include_archived") == "true"
	status, out := list(s.properties, r, func(p multicaapi.Property) bool { return archived || !p.Archived })
	return status, map[string]any{"properties": out, "total": len(out)}
}

func (s *Server) createProperty(r *http.Request, body []byte) (int, any) {
	ws, ok := scoped(r)
	var p multicaapi.Property
	if !ok || json.Unmarshal(body, &p) != nil || p.Name == "" || p.Type == "" {
		return http.StatusBadRequest, nil
	}
	if taken(s.properties, ws, func(o multicaapi.Property) bool { return strings.EqualFold(o.Name, p.Name) }) {
		return conflict("a property with that name already exists")
	}
	p.ID = s.id("property")
	s.setOptions(&p, p.Config.Options)
	s.properties[p.ID] = &held[multicaapi.Property]{v: p, ws: ws}
	return http.StatusCreated, p
}

func (s *Server) setOptions(p *multicaapi.Property, options []multicaapi.PropertyOption) {
	p.Config.Options = []multicaapi.PropertyOption{}
	for _, o := range options {
		if o.ID == "" {
			o.ID = s.id("option")
		}
		p.Config.Options = append(p.Config.Options, o)
	}
}

func (s *Server) getProperty(r *http.Request, _ []byte) (int, any) {
	o, status := lookup(s.properties, r, "id")
	if o == nil {
		return status, nil
	}
	return http.StatusOK, o.v
}

func (s *Server) updateProperty(r *http.Request, body []byte) (int, any) {
	o, status := lookup(s.properties, r, "id")
	if o == nil {
		return status, nil
	}
	var in multicaapi.PropertyRequest
	if json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	if in.Config != nil {
		for _, old := range o.v.Config.Options {
			removed := !slices.ContainsFunc(in.Config.Options, func(n multicaapi.PropertyOption) bool { return n.ID == old.ID })
			if removed && s.inUse[old.ID] {
				return conflict("cannot remove options still in use")
			}
		}
		s.setOptions(&o.v, in.Config.Options)
	}
	setIf(&o.v.Name, in.Name)
	setIf(&o.v.Description, in.Description)
	setIf(&o.v.Icon, in.Icon)
	if in.Archived != nil {
		o.v.Archived = *in.Archived
	}
	return http.StatusOK, o.v
}

func (s *Server) createAutopilot(r *http.Request, body []byte) (int, any) {
	ws, ok := scoped(r)
	a := &autopilot{secrets: map[string]string{}}
	if !ok || json.Unmarshal(body, &a.Autopilot) != nil || a.Title == "" || a.AssigneeID == "" || a.ExecutionMode == "" {
		return http.StatusBadRequest, nil
	}
	if a.AssigneeType == "" {
		a.AssigneeType = "agent"
	}
	if a.Subscribers == nil {
		a.Subscribers = []multicaapi.AutopilotSubscriber{}
	}
	a.ID, a.Status = s.id("autopilot"), "active"
	s.autopilots[a.ID] = &held[*autopilot]{v: a, ws: ws}
	return http.StatusCreated, a.Autopilot
}

func (s *Server) getAutopilot(r *http.Request, _ []byte) (int, any) {
	o, status := lookup(s.autopilots, r, "id")
	if o == nil {
		return status, nil
	}
	return http.StatusOK, map[string]any{"autopilot": o.v.Autopilot, "triggers": o.v.triggers, "collaborators": []any{}}
}

func (s *Server) updateAutopilot(r *http.Request, body []byte) (int, any) {
	o, status := lookup(s.autopilots, r, "id")
	if o == nil {
		return status, nil
	}
	var in multicaapi.AutopilotRequest
	if json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	a := o.v
	for dst, v := range map[*string]string{&a.Title: in.Title, &a.Description: in.Description, &a.ProjectID: in.ProjectID,
		&a.AssigneeType: in.AssigneeType, &a.AssigneeID: in.AssigneeID, &a.ExecutionMode: in.ExecutionMode, &a.IssueTitleTemplate: in.IssueTitleTemplate} {
		setIf(dst, v)
	}
	if in.Status != "" {
		a.Status, a.PauseReason = in.Status, ""
	}
	if in.Subscribers != nil {
		a.Subscribers = *in.Subscribers
	}
	return http.StatusOK, a.Autopilot
}

func (s *Server) archiveAutopilot(r *http.Request, _ []byte) (int, any) {
	o, status := lookup(s.autopilots, r, "id")
	if o == nil {
		return status, nil
	}
	o.v.Status, o.v.PauseReason = "archived", ""
	return http.StatusNoContent, nil
}

func (s *Server) trigger(r *http.Request) (*autopilot, int, int) {
	o, status := lookup(s.autopilots, r, "id")
	if o == nil {
		return nil, 0, status
	}
	i := slices.IndexFunc(o.v.triggers, func(t multicaapi.AutopilotTrigger) bool { return t.ID == r.PathValue("tid") })
	if i < 0 {
		return nil, 0, http.StatusNotFound
	}
	return o.v, i, 0
}

func (s *Server) createTrigger(r *http.Request, body []byte) (int, any) {
	o, status := lookup(s.autopilots, r, "id")
	if o == nil {
		return status, nil
	}
	var in multicaapi.AutopilotTriggerRequest
	if json.Unmarshal(body, &in) != nil || in.Kind != "schedule" && in.Kind != "webhook" || in.Kind == "schedule" && in.CronExpression == "" {
		return http.StatusBadRequest, nil
	}
	t := multicaapi.AutopilotTrigger{ID: s.id("trigger"), Kind: in.Kind, Label: in.Label, Enabled: true, CronExpression: in.CronExpression, Timezone: in.Timezone}
	if in.Kind == "schedule" && t.Timezone == "" {
		t.Timezone = "UTC"
	}
	if in.Kind == "webhook" {
		t.Provider = in.Provider
		if t.Provider == "" {
			t.Provider = "generic"
		}
		if in.EventFilters != nil && len(*in.EventFilters) > 0 {
			t.EventFilters = *in.EventFilters
		}
		t.WebhookToken = "awt_" + t.ID
		t.WebhookPath = "/api/webhooks/autopilots/" + t.WebhookToken
	}
	o.v.triggers = append(o.v.triggers, t)
	return http.StatusCreated, t
}

func (s *Server) updateTrigger(r *http.Request, body []byte) (int, any) {
	a, i, status := s.trigger(r)
	if a == nil {
		return status, nil
	}
	var in multicaapi.AutopilotTriggerRequest
	if json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	t := &a.triggers[i]
	if in.Enabled != nil {
		t.Enabled = *in.Enabled
	}
	setIf(&t.CronExpression, in.CronExpression)
	setIf(&t.Timezone, in.Timezone)
	if in.EventFilters != nil {
		t.EventFilters = *in.EventFilters
		if len(t.EventFilters) == 0 {
			t.EventFilters = nil
		}
	}
	return http.StatusOK, *t
}

func (s *Server) deleteTrigger(r *http.Request, _ []byte) (int, any) {
	a, i, status := s.trigger(r)
	if a == nil {
		return status, nil
	}
	a.triggers = slices.Delete(a.triggers, i, i+1)
	return http.StatusNoContent, nil
}

func (s *Server) setSigningSecret(r *http.Request, body []byte) (int, any) {
	a, i, status := s.trigger(r)
	if a == nil {
		return status, nil
	}
	var in struct {
		SigningSecret string `json:"signing_secret"`
	}
	if json.Unmarshal(body, &in) != nil || in.SigningSecret != "" && len(in.SigningSecret) < 16 {
		return http.StatusBadRequest, nil
	}
	t := &a.triggers[i]
	a.secrets[t.ID] = in.SigningSecret
	t.HasSigningSecret, t.SigningSecretHint = in.SigningSecret != "", ""
	if t.HasSigningSecret {
		t.SigningSecretHint = in.SigningSecret[len(in.SigningSecret)-4:]
	}
	return http.StatusOK, *t
}

func (s *Server) listWorkflows(r *http.Request, _ []byte) (int, any) {
	status, out := list(s.workflows, r, func(multicaapi.IssueWorkflow) bool { return true })
	return status, map[string]any{"workflows": out, "total": len(out)}
}

// normalizeSteps orders steps as the server stores them: backlog and todo,
// the others in order, then blocked, done, and cancelled, adding todo, done,
// and cancelled.
func normalizeSteps(in []multicaapi.WorkflowStep) []multicaapi.WorkflowStep {
	fixed := map[string]multicaapi.WorkflowStep{}
	var custom []multicaapi.WorkflowStep
	for _, st := range in {
		if st.Handler.Type == "" || st.Handler.Type == "none" {
			st.Handler, st.Instructions = multicaapi.WorkflowHandler{Type: "none"}, ""
		}
		switch st.StatusKey {
		case "backlog", "todo", "blocked", "done", "cancelled":
			if _, dup := fixed[st.StatusKey]; !dup {
				fixed[st.StatusKey] = st
			}
		default:
			custom = append(custom, st)
		}
	}
	var out []multicaapi.WorkflowStep
	add := func(key string, required bool) {
		st, ok := fixed[key]
		if !ok && required {
			st, ok = multicaapi.WorkflowStep{StatusKey: key, Handler: multicaapi.WorkflowHandler{Type: "none"}}, true
		}
		if ok {
			out = append(out, st)
		}
	}
	add("backlog", false)
	add("todo", true)
	out = append(out, custom...)
	add("blocked", false)
	add("done", true)
	add("cancelled", true)
	return out
}

func (s *Server) createWorkflow(r *http.Request, body []byte) (int, any) {
	ws, ok := scoped(r)
	var in multicaapi.IssueWorkflowRequest
	if !ok || json.Unmarshal(body, &in) != nil || in.Name == "" {
		return http.StatusBadRequest, nil
	}
	if taken(s.workflows, ws, func(w multicaapi.IssueWorkflow) bool { return strings.EqualFold(w.Name, in.Name) }) {
		return http.StatusConflict, map[string]string{"error": "a workflow with this name exists", "code": "workflow_name_taken"}
	}
	w := multicaapi.IssueWorkflow{ID: s.id("workflow"), Name: in.Name, Description: in.Description}
	var steps []multicaapi.WorkflowStep
	if in.Steps != nil {
		steps = *in.Steps
	}
	w.Steps = normalizeSteps(steps)
	s.workflows[w.ID] = &held[multicaapi.IssueWorkflow]{v: w, ws: ws}
	return http.StatusCreated, w
}

func (s *Server) getWorkflow(r *http.Request, _ []byte) (int, any) {
	o, status := lookup(s.workflows, r, "id")
	if o == nil {
		return status, nil
	}
	return http.StatusOK, o.v
}

// stranded reports the in-use statuses that steps lack and mapping does not
// move.
func (s *Server) stranded(steps []multicaapi.WorkflowStep, mapping map[string]string) (int, any) {
	for key := range s.inUse {
		if !slices.ContainsFunc(steps, func(st multicaapi.WorkflowStep) bool { return st.StatusKey == key }) && mapping[key] == "" {
			return http.StatusConflict, map[string]string{"error": "choose a destination status for the issues on \"" + key + "\"", "code": "workflow_status_mapping_required"}
		}
	}
	for key := range mapping {
		delete(s.inUse, key)
	}
	return 0, nil
}

func (s *Server) updateWorkflow(r *http.Request, body []byte) (int, any) {
	o, status := lookup(s.workflows, r, "id")
	if o == nil {
		return status, nil
	}
	var in multicaapi.IssueWorkflowRequest
	if json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	if in.Steps != nil {
		steps := normalizeSteps(*in.Steps)
		if s.usedBy(o.v.ID) {
			if status, out := s.stranded(steps, in.StatusMapping); status != 0 {
				return status, out
			}
		}
		o.v.Steps = steps
	}
	setIf(&o.v.Name, in.Name)
	setIf(&o.v.Description, in.Description)
	return http.StatusOK, o.v
}

func (s *Server) usedBy(workflowID string) bool {
	for _, p := range s.projects {
		if p.WorkflowID == workflowID {
			return true
		}
	}
	return false
}

func (s *Server) deleteWorkflow(r *http.Request, _ []byte) (int, any) {
	o, status := lookup(s.workflows, r, "id")
	if o == nil {
		return status, nil
	}
	if s.usedBy(o.v.ID) {
		return http.StatusConflict, map[string]string{"error": "workflow is in use", "code": "workflow_in_use"}
	}
	delete(s.workflows, o.v.ID)
	return http.StatusNoContent, nil
}

func (s *Server) setProjectWorkflow(r *http.Request, body []byte) (int, any) {
	p, status := s.project(r)
	if p == nil {
		return status, nil
	}
	var in struct {
		WorkflowID    string            `json:"workflow_id"`
		StatusMapping map[string]string `json:"status_mapping"`
	}
	if json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	w, ok := s.workflows[in.WorkflowID]
	if !ok || w.ws != p.workspaceID {
		return http.StatusBadRequest, nil
	}
	if status, out := s.stranded(w.v.Steps, in.StatusMapping); status != 0 {
		return status, out
	}
	p.WorkflowID = in.WorkflowID
	return http.StatusOK, map[string]any{"project": p.Project}
}

// MarkInUse marks a status key or property option ID as used by issues.
func (s *Server) MarkInUse(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inUse[key] = true
}

// Skill returns a stored skill.
func (s *Server) Skill(id string) (multicaapi.Skill, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.skills[id]
	if !ok {
		return multicaapi.Skill{}, false
	}
	return o.v, true
}

// Squad returns a stored squad and its members.
func (s *Server) Squad(id string) (multicaapi.Squad, []multicaapi.SquadMember, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.squads[id]
	if !ok {
		return multicaapi.Squad{}, nil, false
	}
	return o.v.Squad, slices.Clone(o.v.members), true
}

// Label returns a stored label.
func (s *Server) Label(id string) (multicaapi.Label, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.labels[id]
	if !ok {
		return multicaapi.Label{}, false
	}
	return o.v, true
}

// IssueStatus returns a stored issue status.
func (s *Server) IssueStatus(id string) (multicaapi.IssueStatus, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.statuses[id]
	if !ok {
		return multicaapi.IssueStatus{}, false
	}
	return o.v, true
}

// Property returns a stored property.
func (s *Server) Property(id string) (multicaapi.Property, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.properties[id]
	if !ok {
		return multicaapi.Property{}, false
	}
	return o.v, true
}

// Autopilot returns a stored autopilot, its triggers, and their signing
// secrets by trigger ID.
func (s *Server) Autopilot(id string) (multicaapi.Autopilot, []multicaapi.AutopilotTrigger, map[string]string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.autopilots[id]
	if !ok {
		return multicaapi.Autopilot{}, nil, nil, false
	}
	return o.v.Autopilot, slices.Clone(o.v.triggers), o.v.secrets, true
}

// PauseAutopilot pauses an autopilot as the server does on its own.
func (s *Server) PauseAutopilot(id, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.autopilots[id].v.Status, s.autopilots[id].v.PauseReason = "paused", reason
}

// IssueWorkflow returns a stored workflow.
func (s *Server) IssueWorkflow(id string) (multicaapi.IssueWorkflow, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.workflows[id]
	if !ok {
		return multicaapi.IssueWorkflow{}, false
	}
	return o.v, true
}
