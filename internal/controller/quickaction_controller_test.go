package controller

import (
	"net/http"
	"strings"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	"github.com/fayusohenson/multica-operator/internal/multicaapi/fake"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func quickAction(name string) *v1alpha1.MulticaQuickAction {
	return &v1alpha1.MulticaQuickAction{
		ObjectMeta: meta(name),
		Spec: v1alpha1.MulticaQuickActionSpec{
			ServerRef: serverRef(), WorkspaceRef: wsRef(), Name: "Triage", Prompt: "Triage this issue.",
			Assignee: &v1alpha1.Assignee{Agent: &v1alpha1.MulticaRef{Name: "triager"}},
		},
	}
}

// newQuickActionEnv holds objs and the MulticaAgent "triager", whose remote
// agent every member may run, and returns its ID.
func newQuickActionEnv(t *testing.T, objs ...client.Object) (*env, string) {
	t.Helper()
	e := newEnv(t, append(objs, readyWorkspace())...)
	agt, err := e.api().CreateAgent(t.Context(), "ws-1", multicaapi.AgentRequest{Name: "Triager", RuntimeID: "rt-1", PermissionMode: "public_to"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.c.Create(t.Context(), readyAgent("triager", agt.ID)); err != nil {
		t.Fatal(err)
	}
	return e, agt.ID
}

func TestQuickActionCreateIsIdempotent(t *testing.T) {
	e, agentID := newQuickActionEnv(t, quickAction("triage"))
	r := &QuickActionReconciler{e.base()}
	e.mustReconcile(r, "triage")
	e.mustReconcile(r, "triage")

	var qa v1alpha1.MulticaQuickAction
	e.get("triage", &qa)
	wantReady(t, &qa, v1alpha1.ReasonReady)
	remote, _ := e.srv.QuickAction(qa.Status.QuickActionID)
	if remote.Prompt != "Triage this issue." || remote.AssigneeType != "agent" || remote.AssigneeID != agentID || remote.Status != "active" {
		t.Fatalf("remote %+v", remote)
	}
	if e.count(http.MethodPost, "/api/quick-actions") != 1 || e.count(http.MethodPatch, "/api/quick-actions") != 0 {
		t.Fatal("second reconcile created or updated again")
	}
}

func TestQuickActionRestoresAndRecreates(t *testing.T) {
	e, _ := newQuickActionEnv(t, quickAction("triage"))
	r := &QuickActionReconciler{e.base()}
	e.mustReconcile(r, "triage")

	var qa v1alpha1.MulticaQuickAction
	e.get("triage", &qa)
	id := qa.Status.QuickActionID
	if _, err := e.api().UpdateQuickAction(t.Context(), "ws-1", id, multicaapi.QuickActionRequest{Status: "archived", Prompt: "Other."}); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "triage")
	if remote, _ := e.srv.QuickAction(id); remote.Status != "active" || remote.Prompt != "Triage this issue." {
		t.Fatalf("not restored: %+v", remote)
	}

	if err := e.api().DeleteQuickAction(t.Context(), "ws-1", id); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "triage")
	e.get("triage", &qa)
	if _, ok := e.srv.QuickAction(qa.Status.QuickActionID); !ok || qa.Status.QuickActionID == id {
		t.Fatalf("not recreated: %+v", qa.Status)
	}
}

func TestQuickActionDeletionPolicy(t *testing.T) {
	for _, tc := range []struct {
		policy v1alpha1.DeletionPolicy
		status string
	}{{v1alpha1.DeletionPolicyArchive, "archived"}, {v1alpha1.DeletionPolicyDelete, ""}, {v1alpha1.DeletionPolicyOrphan, "active"}} {
		t.Run(string(tc.policy), func(t *testing.T) {
			obj := quickAction("triage")
			obj.Spec.DeletionPolicy = tc.policy
			e, _ := newQuickActionEnv(t, obj)
			r := &QuickActionReconciler{e.base()}
			e.mustReconcile(r, "triage")

			var qa v1alpha1.MulticaQuickAction
			e.get("triage", &qa)
			e.delete(&qa)
			e.mustReconcile(r, "triage")
			if remote, _ := e.srv.QuickAction(qa.Status.QuickActionID); remote.Status != tc.status {
				t.Fatalf("status %q, want %q", remote.Status, tc.status)
			}
		})
	}
}

// Archiving revalidates the assignee, so one archived since falls back to
// deleting.
func TestQuickActionArchiveAfterAssigneeArchived(t *testing.T) {
	e, agentID := newQuickActionEnv(t, quickAction("triage"))
	r := &QuickActionReconciler{e.base()}
	e.mustReconcile(r, "triage")

	var qa v1alpha1.MulticaQuickAction
	e.get("triage", &qa)
	if err := e.api().ArchiveAgent(t.Context(), "ws-1", agentID); err != nil {
		t.Fatal(err)
	}
	e.delete(&qa)
	e.mustReconcile(r, "triage")
	if _, ok := e.srv.QuickAction(qa.Status.QuickActionID); ok || e.exists("triage", &qa) {
		t.Fatal("quick action kept, or finalizer not released")
	}
	if e.count(http.MethodPatch, "/api/quick-actions") != 1 {
		t.Fatal("archive not tried first")
	}
}

// A quick action the admin account may neither archive nor delete is left in
// place, releasing the finalizer.
func TestQuickActionArchiveRefused(t *testing.T) {
	e, _ := newQuickActionEnv(t, quickAction("triage"))
	r := &QuickActionReconciler{e.base()}
	e.mustReconcile(r, "triage")

	var qa v1alpha1.MulticaQuickAction
	e.get("triage", &qa)
	if err := e.srv.SetMember(t.Context(), "ws-1", fake.AdminUserID, "member"); err != nil {
		t.Fatal(err)
	}
	e.delete(&qa)
	e.mustReconcile(r, "triage")
	if remote, ok := e.srv.QuickAction(qa.Status.QuickActionID); !ok || remote.Status != "active" || e.exists("triage", &qa) {
		t.Fatal("quick action changed, or finalizer not released")
	}
	if ev := <-e.events.Events; !strings.Contains(ev, "Warning Orphaned") || !strings.Contains(ev, "HTTP 403") {
		t.Fatalf("event %q", ev)
	}
}

func TestQuickActionRejected(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		set        func(*v1alpha1.MulticaQuickActionSpec)
	}{
		{"private agent", "every workspace member can trigger", func(s *v1alpha1.MulticaQuickActionSpec) {
			s.Assignee.Agent = &v1alpha1.MulticaRef{Name: "private"}
		}},
		{"template", "template variables are not supported", func(s *v1alpha1.MulticaQuickActionSpec) { s.Prompt = "Triage {{issue.title}}." }},
		{"mention", "cannot @mention", func(s *v1alpha1.MulticaQuickActionSpec) { s.Prompt = "Ask [@Ann](mention://member/user-ann)." }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			obj := quickAction("triage")
			tc.set(&obj.Spec)
			e, _ := newQuickActionEnv(t, obj)
			private, err := e.api().CreateAgent(t.Context(), "ws-1", multicaapi.AgentRequest{Name: "Private", RuntimeID: "rt-1"})
			if err != nil {
				t.Fatal(err)
			}
			if err := e.c.Create(t.Context(), readyAgent("private", private.ID)); err != nil {
				t.Fatal(err)
			}
			e.mustReconcile(&QuickActionReconciler{e.base()}, "triage")

			var qa v1alpha1.MulticaQuickAction
			e.get("triage", &qa)
			wantReady(t, &qa, v1alpha1.ReasonRejected)
			if c := apiMeta.FindStatusCondition(qa.Status.Conditions, v1alpha1.ConditionReady); !strings.Contains(c.Message, tc.want) {
				t.Fatalf("message %q", c.Message)
			}
		})
	}
}

// Fields are trimmed as the server trims them, so a block scalar converges.
func TestQuickActionWhitespaceConverges(t *testing.T) {
	obj := quickAction("triage")
	obj.Spec.Name, obj.Spec.Description, obj.Spec.Prompt = " Triage ", "Sorts new issues.\n", "Triage this issue.\n"
	e, _ := newQuickActionEnv(t, obj)
	r := &QuickActionReconciler{e.base()}
	e.mustReconcile(r, "triage")
	e.mustReconcile(r, "triage")

	var qa v1alpha1.MulticaQuickAction
	e.get("triage", &qa)
	wantReady(t, &qa, v1alpha1.ReasonReady)
	if n := e.count(http.MethodPatch, "/api/quick-actions"); n != 0 {
		t.Fatalf("%d updates without drift", n)
	}
	if remote, _ := e.srv.QuickAction(qa.Status.QuickActionID); remote.Name != "Triage" || remote.Prompt != "Triage this issue." {
		t.Fatalf("remote %+v", remote)
	}
}
