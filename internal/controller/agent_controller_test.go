package controller

import (
	"net/http"
	"strings"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	corev1 "k8s.io/api/core/v1"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func agent(name string) *v1alpha1.MulticaAgent {
	return &v1alpha1.MulticaAgent{
		ObjectMeta: meta(name),
		Spec: v1alpha1.MulticaAgentSpec{
			ServerRef:    new(serverRef()),
			WorkspaceRef: &v1alpha1.MulticaWorkspaceRef{WorkspaceID: "ws-1"},
			RuntimeID:    "rt-1",
			Name:         "Reviewer",
			Instructions: "Review pull requests.",
			ConversationStarters: []v1alpha1.ConversationStarter{
				{Label: "Review", Prompt: "Review the open pull request."},
			},
		},
	}
}

func TestAgentBindsRuntime(t *testing.T) {
	e := newEnv(t, agent("reviewer"))
	r := &AgentReconciler{e.base()}
	e.mustReconcile(r, "reviewer")
	e.mustReconcile(r, "reviewer")

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	wantReady(t, &agt, v1alpha1.ReasonReady)
	remote, _ := e.srv.Agent(agt.Status.AgentID)
	if remote.RuntimeID != "rt-1" || agt.Status.RuntimeID != "rt-1" || agt.Status.WorkspaceID != "ws-1" {
		t.Fatalf("remote %+v, status %+v", remote, agt.Status)
	}
	if n := e.count(http.MethodPut, "/api/agents"); n != 0 {
		t.Fatalf("%d updates without drift", n)
	}
}

func TestAgentDriftAndRebinding(t *testing.T) {
	e := newEnv(t, agent("reviewer"))
	r := &AgentReconciler{e.base()}
	e.mustReconcile(r, "reviewer")

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	agt.Spec.RuntimeID = "rt-2"
	agt.Spec.Model = "anthropic/claude"
	agt.Spec.PermissionMode = v1alpha1.AgentPermissionModePublicTo
	agt.Spec.ToolDetailsVisibility = v1alpha1.AgentToolDetailsVisibilityRestricted
	e.update(&agt)
	e.mustReconcile(r, "reviewer")

	if remote, _ := e.srv.Agent(agt.Status.AgentID); remote.RuntimeID != "rt-2" || remote.Model != "anthropic/claude" || remote.PermissionMode != "public_to" || remote.ToolDetailsVisibility != "restricted" {
		t.Fatalf("remote %+v", remote)
	}
}

func TestAgentSkills(t *testing.T) {
	obj := agent("reviewer")
	obj.Spec.SkillIDs = &[]string{"b", "a"}
	e := newEnv(t, obj)
	r := &AgentReconciler{e.base()}
	e.mustReconcile(r, "reviewer")
	e.mustReconcile(r, "reviewer")
	if n := e.count(http.MethodPut, "/api/agents"); n != 0 {
		t.Fatalf("skills attached at create were set again (%d PUTs)", n)
	}

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	agt.Spec.SkillIDs = &[]string{"c"}
	e.update(&agt)
	e.mustReconcile(r, "reviewer")
	if remote, _ := e.srv.Agent(agt.Status.AgentID); len(remote.Skills) != 1 || remote.Skills[0].ID != "c" {
		t.Fatalf("skills %+v", remote.Skills)
	}

	// Unset leaves the remote skills alone.
	e.get("reviewer", &agt)
	agt.Spec.SkillIDs = nil
	e.update(&agt)
	e.mustReconcile(r, "reviewer")
	if remote, _ := e.srv.Agent(agt.Status.AgentID); len(remote.Skills) != 1 {
		t.Fatalf("unset skillIDs changed skills: %+v", remote.Skills)
	}

	// [] detaches all, and survives the operator's own updates.
	e.get("reviewer", &agt)
	agt.Spec.SkillIDs = &[]string{}
	e.update(&agt)
	e.mustReconcile(r, "reviewer")
	if remote, _ := e.srv.Agent(agt.Status.AgentID); len(remote.Skills) != 0 {
		t.Fatalf("skillIDs [] kept skills: %+v", remote.Skills)
	}
	e.get("reviewer", &agt)
	if agt.Spec.SkillIDs == nil {
		t.Fatal("skillIDs [] was dropped")
	}
}

func TestAgentExistingNameConflicts(t *testing.T) {
	e := newEnv(t, agent("reviewer"))
	existing, err := e.api().CreateAgent(t.Context(), "ws-1", multicaapi.AgentRequest{Name: "Reviewer", RuntimeID: "rt-1"})
	if err != nil {
		t.Fatal(err)
	}
	r := &AgentReconciler{e.base()}
	e.mustReconcile(r, "reviewer")

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	wantReady(t, &agt, v1alpha1.ReasonConflict)
	if remote, _ := e.srv.Agent(existing.ID); remote.Instructions != "" || agt.Status.AgentID != "" {
		t.Fatalf("an agent this resource did not create was modified: %+v", remote)
	}

	// Deleting it leaves the agent alone.
	e.delete(&agt)
	e.mustReconcile(r, "reviewer")
	if remote, _ := e.srv.Agent(existing.ID); remote.ArchivedAt != nil {
		t.Fatal("an agent this resource did not create was archived")
	}
}

func TestAgentAdoptsExistingName(t *testing.T) {
	obj := agent("reviewer")
	obj.Spec.AdoptionPolicy = v1alpha1.AdoptionPolicyAdopt
	e := newEnv(t, obj)
	existing, err := e.api().CreateAgent(t.Context(), "ws-1", multicaapi.AgentRequest{Name: "Reviewer", RuntimeID: "rt-1"})
	if err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(&AgentReconciler{e.base()}, "reviewer")

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	if agt.Status.AgentID != existing.ID || !agt.Status.Adopted {
		t.Fatalf("adopted %q (%v), want %q", agt.Status.AgentID, agt.Status.Adopted, existing.ID)
	}
	if remote, _ := e.srv.Agent(existing.ID); remote.Instructions != "Review pull requests." {
		t.Fatalf("adopted agent not updated: %+v", remote)
	}
}

func TestAgentDeletionPolicy(t *testing.T) {
	for _, tc := range []struct {
		policy       v1alpha1.DeletionPolicy
		wantArchived bool
	}{{v1alpha1.DeletionPolicyArchive, true}, {v1alpha1.DeletionPolicyOrphan, false}} {
		t.Run(string(tc.policy), func(t *testing.T) {
			obj := agent("reviewer")
			obj.Spec.DeletionPolicy = tc.policy
			e := newEnv(t, obj)
			r := &AgentReconciler{e.base()}
			e.mustReconcile(r, "reviewer")

			var agt v1alpha1.MulticaAgent
			e.get("reviewer", &agt)
			e.delete(&agt)
			e.mustReconcile(r, "reviewer")

			if remote, _ := e.srv.Agent(agt.Status.AgentID); (remote.ArchivedAt != nil) != tc.wantArchived {
				t.Fatalf("archived = %v, want %v", remote.ArchivedAt != nil, tc.wantArchived)
			}
			if e.exists("reviewer", &v1alpha1.MulticaAgent{}) {
				t.Fatal("finalizer not released")
			}
		})
	}
}

// An agent deleted after its MulticaWorkspace is still archived.
func TestAgentDeletionAfterWorkspace(t *testing.T) {
	obj := agent("reviewer")
	obj.Spec.WorkspaceRef = &v1alpha1.MulticaWorkspaceRef{Name: "ops"}
	e := newEnv(t, obj, readyWorkspace())
	r := &AgentReconciler{e.base()}
	e.mustReconcile(r, "reviewer")

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	e.delete(readyWorkspace())
	e.delete(&agt)
	e.mustReconcile(r, "reviewer")
	if remote, _ := e.srv.Agent(agt.Status.AgentID); remote.ArchivedAt == nil || e.exists("reviewer", &v1alpha1.MulticaAgent{}) {
		t.Fatal("agent not archived and released")
	}
}

func TestAgentDeletionToleratesArchivedRemote(t *testing.T) {
	e := newEnv(t, agent("reviewer"))
	r := &AgentReconciler{e.base()}
	e.mustReconcile(r, "reviewer")

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	if err := e.api().ArchiveAgent(t.Context(), "ws-1", agt.Status.AgentID); err != nil {
		t.Fatal(err)
	}
	e.delete(&agt)
	e.mustReconcile(r, "reviewer")
	if e.exists("reviewer", &v1alpha1.MulticaAgent{}) {
		t.Fatal("finalizer not released")
	}
}

func TestAgentArchivedOutOfBandIsRestored(t *testing.T) {
	e := newEnv(t, agent("reviewer"))
	r := &AgentReconciler{e.base()}
	e.mustReconcile(r, "reviewer")

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	if err := e.api().ArchiveAgent(t.Context(), "ws-1", agt.Status.AgentID); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "reviewer")
	if remote, _ := e.srv.Agent(agt.Status.AgentID); remote.ArchivedAt != nil {
		t.Fatal("archived agent not restored")
	}
}

func TestAgentReportsFieldsTheServerNormalizes(t *testing.T) {
	obj := agent("reviewer")
	obj.Spec.ConversationStarters[0].Prompt = "Review the open pull request.\n"
	e := newEnv(t, obj)
	r := &AgentReconciler{e.base()}
	e.mustReconcile(r, "reviewer")

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	wantReady(t, &agt, v1alpha1.ReasonNotConverged)
	if c := apiMeta.FindStatusCondition(agt.Status.Conditions, v1alpha1.ConditionReady); !strings.Contains(c.Message, "conversation_starters") {
		t.Fatalf("message %q", c.Message)
	}
}

func TestAgentAsServiceAccount(t *testing.T) {
	obj := agent("reviewer")
	obj.Spec.ServerRef, obj.Spec.WorkspaceRef = nil, nil
	obj.Spec.AccountRef = &v1alpha1.MulticaAccountRef{Name: "runner"}
	e := newEnv(t, obj, serviceAccount("runner"), readyServer(), serverSecret(), readyWorkspace())
	sr := &ServiceAccountReconciler{e.base()}
	e.mustReconcile(sr, "runner")
	r := &AgentReconciler{e.base()}
	e.mustReconcile(r, "reviewer")

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	wantReady(t, &agt, v1alpha1.ReasonReady)
	var control corev1.Secret
	e.get("runner-control", &control)
	for _, req := range e.srv.Requests() {
		if strings.HasPrefix(req.Path, "/api/agents") &&
			(req.Authorization != "Bearer "+string(control.Data[v1alpha1.SecretDataToken]) || req.WorkspaceID != "ws-1") {
			t.Fatalf("agent not managed as the service account: %+v", req)
		}
	}

	// Deleted together, the account outlives the agent's cleanup.
	var sa v1alpha1.MulticaServiceAccount
	e.get("runner", &sa)
	e.delete(&sa)
	e.delete(&agt)
	e.mustReconcile(sr, "runner")
	e.get("runner", &sa)
	wantReady(t, &sa, v1alpha1.ReasonInUse)
	if rec, _ := e.srv.Token(control.Annotations[v1alpha1.TokenIDAnnotation]); rec.Revoked {
		t.Fatal("the control token was revoked before the agent was archived")
	}
	e.mustReconcile(r, "reviewer")
	if remote, _ := e.srv.Agent(agt.Status.AgentID); remote.ArchivedAt == nil {
		t.Fatal("agent not archived as the service account")
	}
	e.mustReconcile(sr, "runner")
	if e.exists("runner", &v1alpha1.MulticaServiceAccount{}) {
		t.Fatal("account not deleted after its agent")
	}
}

func TestAgentRuntimeIDFrom(t *testing.T) {
	obj := agent("reviewer")
	obj.Spec.RuntimeID = ""
	obj.Spec.RuntimeIDFrom = &v1alpha1.ConfigMapValueFrom{ConfigMapKeyRef: v1alpha1.KeySelector{Name: "runtime"}}
	e := newEnv(t, obj)
	r := &AgentReconciler{e.base()}
	res, err := e.reconcile(r, "reviewer")
	if err != nil || res.RequeueAfter == 0 {
		t.Fatalf("want a parked retry, got %+v %v", res, err)
	}
	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	wantReady(t, &agt, v1alpha1.ReasonRuntimeIDUnavailable)

	cm := &corev1.ConfigMap{ObjectMeta: meta("runtime"), Data: map[string]string{"runtimeID": "rt-1\n"}}
	if err := e.c.Create(t.Context(), cm); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "reviewer")
	e.get("reviewer", &agt)
	wantReady(t, &agt, v1alpha1.ReasonReady)
	if remote, _ := e.srv.Agent(agt.Status.AgentID); remote.RuntimeID != "rt-1" {
		t.Fatalf("runtime %q", remote.RuntimeID)
	}

	cm.Data["runtimeID"] = "rt-2"
	if err := e.c.Update(t.Context(), cm); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "reviewer")
	if remote, _ := e.srv.Agent(agt.Status.AgentID); remote.RuntimeID != "rt-2" {
		t.Fatalf("runtime %q after the ConfigMap changed", remote.RuntimeID)
	}
}

func TestAgentPublishesID(t *testing.T) {
	obj := agent("reviewer")
	obj.Spec.AgentIDConfigMap = &v1alpha1.AgentIDConfigMap{Name: "reviewer-id", Template: &v1alpha1.MetadataTemplate{Labels: map[string]string{"mirror": "yes"}}}
	e := newEnv(t, obj)
	e.mustReconcile(&AgentReconciler{e.base()}, "reviewer")

	var agt v1alpha1.MulticaAgent
	var cm corev1.ConfigMap
	e.get("reviewer", &agt)
	e.get("reviewer-id", &cm)
	if cm.Data[v1alpha1.AgentIDKey] != agt.Status.AgentID || agt.Status.AgentID == "" || cm.Labels["mirror"] != "yes" {
		t.Fatalf("configmap %v, agent %q", cm.Data, agt.Status.AgentID)
	}
}

func TestAgentIDConfigMapConflict(t *testing.T) {
	obj := agent("reviewer")
	obj.Spec.AgentIDConfigMap = &v1alpha1.AgentIDConfigMap{Name: "taken"}
	e := newEnv(t, obj, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "taken", Namespace: ns}})
	e.mustReconcile(&AgentReconciler{e.base()}, "reviewer")

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	wantReady(t, &agt, v1alpha1.ReasonConfigMapConflict)
}

func TestAgentEnv(t *testing.T) {
	obj := agent("reviewer")
	obj.Spec.Env = &[]v1alpha1.AgentEnvVar{
		{Name: "MODE", Value: "strict"},
		{Name: "API_KEY", ValueFrom: &v1alpha1.SecretValueFrom{SecretKeyRef: v1alpha1.KeySelector{Name: "creds"}}},
	}
	creds := &corev1.Secret{ObjectMeta: meta("creds"), Data: map[string][]byte{"API_KEY": []byte("k1")}}
	e := newEnv(t, obj, creds)
	r := &AgentReconciler{e.base()}
	e.mustReconcile(r, "reviewer")
	e.mustReconcile(r, "reviewer")

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	wantReady(t, &agt, v1alpha1.ReasonReady)
	envPath := "/api/agents/" + agt.Status.AgentID + "/env"
	if env := e.srv.AgentEnv(agt.Status.AgentID); env["MODE"] != "strict" || env["API_KEY"] != "k1" || len(env) != 2 {
		t.Fatalf("env %v", env)
	}
	if n := e.count(http.MethodPut, envPath); n != 1 {
		t.Fatalf("%d env writes, want 1", n)
	}

	creds.Data["API_KEY"] = []byte("k2")
	e.update(creds)
	e.mustReconcile(r, "reviewer")
	if env := e.srv.AgentEnv(agt.Status.AgentID); env["API_KEY"] != "k2" {
		t.Fatalf("Secret change not applied: %v", env)
	}

	// Values are not returned, but a changed number of variables is drift.
	if err := e.api().SetAgentEnv(t.Context(), "ws-1", agt.Status.AgentID, map[string]string{"MODE": "strict"}); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "reviewer")
	if env := e.srv.AgentEnv(agt.Status.AgentID); len(env) != 2 {
		t.Fatalf("drift not corrected: %v", env)
	}

	e.get("reviewer", &agt)
	agt.Spec.Env = &[]v1alpha1.AgentEnvVar{}
	e.update(&agt)
	e.mustReconcile(r, "reviewer")
	if env := e.srv.AgentEnv(agt.Status.AgentID); len(env) != 0 {
		t.Fatalf("env not cleared: %v", env)
	}
}

func TestAgentEnvWaitsForSecret(t *testing.T) {
	obj := agent("reviewer")
	obj.Spec.Env = &[]v1alpha1.AgentEnvVar{
		{Name: "API_KEY", ValueFrom: &v1alpha1.SecretValueFrom{SecretKeyRef: v1alpha1.KeySelector{Name: "creds", Key: "key"}}},
	}
	e := newEnv(t, obj)
	if _, err := e.reconcile(&AgentReconciler{e.base()}, "reviewer"); err != nil {
		t.Fatal(err)
	}
	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	wantReady(t, &agt, v1alpha1.ReasonSecretUnavailable)
	if n := e.count(http.MethodPost, "/api/agents"); n != 0 {
		t.Fatalf("agent created without its env (%d)", n)
	}
}

func TestAgentMCPServers(t *testing.T) {
	obj := agent("reviewer")
	e := newEnv(t, obj)
	e.srv.AddWorkspace("ws-1")
	var ids []string
	for _, name := range []string{"github", "linear", "sentry"} {
		s, err := e.api().CreateMCPServer(t.Context(), "ws-1", multicaapi.MCPServerRequest{Name: name, Config: []byte(`{"command":"x"}`)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s.ID)
	}
	ref := &v1alpha1.MulticaMCPServer{ObjectMeta: meta("linear"), Status: v1alpha1.MulticaMCPServerStatus{MCPServerID: ids[1]}}
	if err := e.c.Create(t.Context(), ref); err != nil {
		t.Fatal(err)
	}
	obj.Spec.MCPServerIDs = &[]string{ids[0]}
	obj.Spec.MCPServerRefs = []v1alpha1.LocalObjectReference{{Name: "linear"}}
	e.update(obj)
	r := &AgentReconciler{e.base()}
	e.mustReconcile(r, "reviewer")

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	api := e.api()
	if err := api.SetAgentMCPServerEnabled(t.Context(), "ws-1", agt.Status.AgentID, ids[0], false); err != nil {
		t.Fatal(err)
	}
	if err := api.AddAgentMCPServer(t.Context(), "ws-1", agt.Status.AgentID, ids[2]); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "reviewer")
	if got := e.srv.AgentMCPServers(agt.Status.AgentID); len(got) != 2 || !got[ids[0]] || !got[ids[1]] {
		t.Fatalf("attached %v, want %s and %s enabled", got, ids[0], ids[1])
	}

	before := len(e.srv.Requests())
	e.mustReconcile(r, "reviewer")
	for _, req := range e.srv.Requests()[before:] {
		if req.Method != http.MethodGet {
			t.Fatalf("%s %s without drift", req.Method, req.Path)
		}
	}
}
