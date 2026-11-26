package controller

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	"github.com/fayusohenson/multica-operator/internal/multicaapi/fake"
	corev1 "k8s.io/api/core/v1"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
)

// runtimeObj matches the claude runtime of daemon "laptop" in ws-1.
func runtimeObj(name string) *v1alpha1.MulticaRuntime {
	return &v1alpha1.MulticaRuntime{
		ObjectMeta: meta(name),
		Spec: v1alpha1.MulticaRuntimeSpec{
			ServerRef:    new(serverRef()),
			WorkspaceRef: &v1alpha1.MulticaWorkspaceRef{WorkspaceID: "ws-1"},
			Match:        &v1alpha1.RuntimeMatch{DaemonID: "laptop", Provider: "claude"},
		},
	}
}

func newRuntimeEnv(t *testing.T, objs ...client.Object) *env {
	e := newEnv(t, objs...)
	e.srv.AddWorkspace("ws-1")
	return e
}

func (e *env) register() string {
	return e.srv.RegisterRuntime("ws-1", "laptop", "claude", fake.AdminUserID)
}

func TestRuntimeIdentity(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*v1alpha1.MulticaRuntimeSpec, string)
	}{
		{"match", func(*v1alpha1.MulticaRuntimeSpec, string) {}},
		{"runtimeID", func(s *v1alpha1.MulticaRuntimeSpec, id string) { s.Match, s.RuntimeID = nil, id }},
		{"runtimeIDFrom", func(s *v1alpha1.MulticaRuntimeSpec, _ string) {
			s.Match = nil
			s.RuntimeIDFrom = &v1alpha1.ConfigMapValueFrom{ConfigMapKeyRef: v1alpha1.KeySelector{Name: "laptop-runtime"}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newRuntimeEnv(t)
			e.srv.RegisterRuntime("ws-1", "laptop", "codex", fake.AdminUserID)
			id := e.register()
			obj := runtimeObj("laptop")
			tc.set(&obj.Spec, id)
			cm := &corev1.ConfigMap{ObjectMeta: meta("laptop-runtime"), Data: map[string]string{"runtimeID": id}}
			for _, o := range []client.Object{obj, cm} {
				if err := e.c.Create(t.Context(), o); err != nil {
					t.Fatal(err)
				}
			}
			r := &RuntimeReconciler{e.base()}
			e.mustReconcile(r, "laptop")
			e.mustReconcile(r, "laptop")

			var rt v1alpha1.MulticaRuntime
			e.get("laptop", &rt)
			wantReady(t, &rt, v1alpha1.ReasonReady)
			s := rt.Status
			if s.RuntimeID != id || s.WorkspaceID != "ws-1" || s.DaemonID != "laptop" || s.Provider != "claude" ||
				s.Name != "claude (laptop)" || !s.Online || s.LastSeenAt == nil {
				t.Fatalf("status %+v", s)
			}
			if n := e.count(http.MethodPatch, "/api/runtimes"); n != 0 {
				t.Fatalf("%d updates without settings", n)
			}
		})
	}
}

func TestRuntimeNotRegistered(t *testing.T) {
	e := newRuntimeEnv(t, runtimeObj("laptop"))
	r := &RuntimeReconciler{e.base()}
	e.mustReconcile(r, "laptop")

	var rt v1alpha1.MulticaRuntime
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonRuntimeNotRegistered)

	id := e.register()
	e.mustReconcile(r, "laptop")
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonReady)
	if rt.Status.RuntimeID != id {
		t.Fatalf("runtime ID %q, want %q", rt.Status.RuntimeID, id)
	}
}

func TestRuntimeSettingsConverge(t *testing.T) {
	obj := runtimeObj("laptop")
	obj.Spec.CustomName, obj.Spec.Visibility, obj.Spec.MaxConcurrentTasks = new("Build box"), v1alpha1.RuntimeVisibilityPublic, ptr.To[int32](3)
	e := newRuntimeEnv(t, obj)
	id := e.register()
	r := &RuntimeReconciler{e.base()}
	e.mustReconcile(r, "laptop")
	e.mustReconcile(r, "laptop")

	var rt v1alpha1.MulticaRuntime
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonReady)
	if remote, _ := e.srv.Runtime(id); remote.CustomName != "Build box" || remote.Visibility != "public" || ptr.Deref(remote.MaxConcurrentTasks, 0) != 3 {
		t.Fatalf("remote %+v", remote)
	}
	if n := e.count(http.MethodPatch, "/api/runtimes"); n != 1 {
		t.Fatalf("%d updates, want 1", n)
	}

	if _, err := e.api().UpdateRuntime(t.Context(), "ws-1", id, multicaapi.RuntimeRequest{CustomName: new("renamed")}); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "laptop")
	if remote, _ := e.srv.Runtime(id); remote.CustomName != "Build box" {
		t.Fatalf("drift not corrected: %+v", remote)
	}

	// Trimmed as the server trims it, so it converges.
	e.get("laptop", &rt)
	rt.Spec.CustomName = new(" Build box 2\n")
	e.update(&rt)
	e.mustReconcile(r, "laptop")
	patches := e.count(http.MethodPatch, "/api/runtimes")
	e.mustReconcile(r, "laptop")
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonReady)
	if remote, _ := e.srv.Runtime(id); remote.CustomName != "Build box 2" || e.count(http.MethodPatch, "/api/runtimes") != patches {
		t.Fatalf("customName %q not converged", remote.CustomName)
	}

	rt.Spec.CustomName = nil
	e.update(&rt)
	if _, err := e.api().UpdateRuntime(t.Context(), "ws-1", id, multicaapi.RuntimeRequest{CustomName: new("renamed")}); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "laptop")
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonReady)
	if remote, _ := e.srv.Runtime(id); remote.CustomName != "renamed" {
		t.Fatalf("unset customName changed it to %q", remote.CustomName)
	}

	rt.Spec.CustomName = new("")
	e.update(&rt)
	e.mustReconcile(r, "laptop")
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonReady)
	if remote, _ := e.srv.Runtime(id); remote.CustomName != "" {
		t.Fatalf("customName \"\" kept %q", remote.CustomName)
	}
}

func TestRuntimeSharedWith(t *testing.T) {
	obj := runtimeObj("laptop")
	obj.Spec.Visibility = v1alpha1.RuntimeVisibilityPrivate
	ada := &v1alpha1.MulticaMember{ObjectMeta: meta("ada"), Status: v1alpha1.MulticaMemberStatus{UserID: "user-ada"}}
	e := newRuntimeEnv(t, obj, ada)
	for _, u := range []string{"user-ada", "user-bob"} {
		if err := e.srv.SetMember(t.Context(), "ws-1", u, "member"); err != nil {
			t.Fatal(err)
		}
	}
	id := e.register()
	r := &RuntimeReconciler{e.base()}

	// Grants made in Multica stay while sharedWith is unset, even as other
	// settings are corrected.
	if _, err := e.api().UpdateRuntime(t.Context(), "ws-1", id, multicaapi.RuntimeRequest{SharedWith: &[]string{"user-bob"}}); err != nil {
		t.Fatal(err)
	}
	var rt v1alpha1.MulticaRuntime
	e.get("laptop", &rt)
	rt.Spec.CustomName = new("Build box")
	e.update(&rt)
	e.mustReconcile(r, "laptop")
	if remote, _ := e.srv.Runtime(id); len(remote.SharedWith) != 1 || remote.CustomName != "Build box" {
		t.Fatalf("remote %+v", remote)
	}

	e.get("laptop", &rt)
	rt.Spec.SharedWith = &[]v1alpha1.MulticaRef{{Name: "ada"}, {ID: "user-bob"}, {ID: "user-ada"}}
	e.update(&rt)
	e.mustReconcile(r, "laptop")
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonReady)
	if remote, _ := e.srv.Runtime(id); strings.Join(remote.SharedWith, ",") != "user-ada,user-bob" {
		t.Fatalf("shared with %v", remote.SharedWith)
	}

	rt.Spec.SharedWith = &[]v1alpha1.MulticaRef{}
	e.update(&rt)
	e.mustReconcile(r, "laptop")
	if remote, _ := e.srv.Runtime(id); len(remote.SharedWith) != 0 {
		t.Fatalf("sharedWith [] kept %v", remote.SharedWith)
	}
}

// Restricting a public runtime another person's agent uses asks for
// confirmation, which the operator leaves to Multica.
func TestRuntimeRestrictionInUse(t *testing.T) {
	obj := runtimeObj("laptop")
	obj.Spec.Visibility = v1alpha1.RuntimeVisibilityPrivate
	e := newRuntimeEnv(t)
	id := e.register()
	if _, err := e.api().UpdateRuntime(t.Context(), "ws-1", id, multicaapi.RuntimeRequest{Visibility: "public"}); err != nil {
		t.Fatal(err)
	}
	bob, _ := e.srv.CreateToken(t.Context(), "user-bob", "bob", 0)
	asBob := multicaapi.New(multicaapi.Config{BaseURL: fake.URL, Token: bob.Value, HTTPClient: e.srv.Client()})
	agt, err := asBob.CreateAgent(t.Context(), "ws-1", multicaapi.AgentRequest{Name: "Bob's", RuntimeID: id})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.c.Create(t.Context(), obj); err != nil {
		t.Fatal(err)
	}
	r := &RuntimeReconciler{e.base()}
	e.mustReconcile(r, "laptop")

	var rt v1alpha1.MulticaRuntime
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonInUse)
	if remote, _ := e.srv.Runtime(id); remote.Visibility != "public" {
		t.Fatalf("visibility %q, want public until confirmed", remote.Visibility)
	}
	if n := e.count(http.MethodPost, "/api/runtimes"); n != 0 {
		t.Fatalf("%d confirmed requests", n)
	}

	if err := asBob.ArchiveAgent(t.Context(), "ws-1", agt.ID); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "laptop")
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonReady)
}

func TestRuntimeDeletionPolicy(t *testing.T) {
	for _, policy := range []v1alpha1.DeletionPolicy{v1alpha1.DeletionPolicyOrphan, v1alpha1.DeletionPolicyDelete} {
		t.Run(string(policy), func(t *testing.T) {
			obj := runtimeObj("laptop")
			obj.Spec.DeletionPolicy = policy
			e := newRuntimeEnv(t, obj)
			id := e.register()
			agt, err := e.api().CreateAgent(t.Context(), "ws-1", multicaapi.AgentRequest{Name: "Reviewer", RuntimeID: id})
			if err != nil {
				t.Fatal(err)
			}
			r := &RuntimeReconciler{e.base()}
			e.mustReconcile(r, "laptop")

			var rt v1alpha1.MulticaRuntime
			e.get("laptop", &rt)
			e.delete(&rt)
			e.mustReconcile(r, "laptop")
			if policy == v1alpha1.DeletionPolicyOrphan {
				if _, ok := e.srv.Runtime(id); !ok || e.exists("laptop", &rt) {
					t.Fatal("runtime deleted, or finalizer not released")
				}
				return
			}
			e.get("laptop", &rt)
			wantReady(t, &rt, v1alpha1.ReasonInUse)
			if _, ok := e.srv.Runtime(id); !ok {
				t.Fatal("runtime deleted while an agent is bound")
			}
			if n := e.count(http.MethodPost, "/api/runtimes"); n != 0 {
				t.Fatalf("%d unbind requests", n)
			}

			if err := e.api().ArchiveAgent(t.Context(), "ws-1", agt.ID); err != nil {
				t.Fatal(err)
			}
			e.mustReconcile(r, "laptop")
			if _, ok := e.srv.Runtime(id); ok || e.exists("laptop", &rt) {
				t.Fatal("runtime kept, or finalizer not released")
			}
		})
	}
}

// Two MulticaRuntimes for the same runtime: the older manages it, and
// deleting it hands the runtime to the other.
func TestRuntimeConflict(t *testing.T) {
	first, second := runtimeObj("laptop"), runtimeObj("laptop-again")
	first.CreationTimestamp = metav1.NewTime(time.Now().Add(-time.Hour))
	second.CreationTimestamp = metav1.NewTime(time.Now())
	first.Spec.CustomName, first.Spec.DeletionPolicy = new("Laptop"), v1alpha1.DeletionPolicyDelete
	second.Spec.CustomName = new("Other")
	e := newRuntimeEnv(t, first, second)
	id := e.register()
	r := &RuntimeReconciler{e.base()}
	e.mustReconcile(r, "laptop")
	e.mustReconcile(r, "laptop-again")
	e.mustReconcile(r, "laptop")

	var rt v1alpha1.MulticaRuntime
	e.get("laptop-again", &rt)
	wantReady(t, &rt, v1alpha1.ReasonConflict)
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonReady)
	if remote, _ := e.srv.Runtime(id); remote.CustomName != "Laptop" {
		t.Fatalf("custom name %q, want the older resource's", remote.CustomName)
	}

	e.delete(&rt)
	e.mustReconcile(r, "laptop")
	if _, ok := e.srv.Runtime(id); !ok {
		t.Fatal("deleting the older resource deleted a runtime the other selects")
	}
	e.mustReconcile(r, "laptop-again")
	e.get("laptop-again", &rt)
	wantReady(t, &rt, v1alpha1.ReasonReady)
	if remote, _ := e.srv.Runtime(id); remote.CustomName != "Other" {
		t.Fatalf("custom name %q after hand-over", remote.CustomName)
	}
}

func TestRuntimeMatchFollowsReregistration(t *testing.T) {
	obj := runtimeObj("laptop")
	obj.Spec.CustomName = new("Laptop")
	e := newRuntimeEnv(t, obj)
	first := e.register()
	r := &RuntimeReconciler{e.base()}
	e.mustReconcile(r, "laptop")

	if err := e.api().DeleteRuntime(t.Context(), "ws-1", first); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "laptop")
	var rt v1alpha1.MulticaRuntime
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonRuntimeNotRegistered)
	if rt.Status.Online {
		t.Fatal("online without a runtime")
	}

	second := e.register()
	e.mustReconcile(r, "laptop")
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonReady)
	if rt.Status.RuntimeID != second || second == first {
		t.Fatalf("runtime ID %q, want %q", rt.Status.RuntimeID, second)
	}
	if remote, _ := e.srv.Runtime(second); remote.CustomName != "Laptop" {
		t.Fatalf("settings not applied to the new runtime: %+v", remote)
	}
	if ev := <-e.events.Events; !strings.Contains(ev, "Reregistered") || !strings.Contains(ev, second) {
		t.Fatalf("event %q", ev)
	}
}

func TestAgentRuntimeRef(t *testing.T) {
	obj := agent("reviewer")
	obj.Spec.RuntimeID, obj.Spec.RuntimeRef = "", &v1alpha1.LocalObjectReference{Name: "laptop"}
	other := agent("other")
	e := newRuntimeEnv(t, obj, other)
	r := &AgentReconciler{e.base()}
	rr := &RuntimeReconciler{e.base()}
	e.mustReconcile(r, "reviewer")

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	wantReady(t, &agt, v1alpha1.ReasonReferenceUnavailable)

	// Not Ready until a daemon registers the runtime.
	if err := e.c.Create(t.Context(), runtimeObj("laptop")); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(rr, "laptop")
	var rt v1alpha1.MulticaRuntime
	e.get("laptop", &rt)
	rt.Status.RuntimeID = "rt-stale"
	if err := e.c.Status().Update(t.Context(), &rt); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "reviewer")
	e.get("reviewer", &agt)
	wantReady(t, &agt, v1alpha1.ReasonReferenceUnresolved)

	id := e.register()
	e.mustReconcile(rr, "laptop")
	e.mustReconcile(r, "reviewer")
	e.get("reviewer", &agt)
	wantReady(t, &agt, v1alpha1.ReasonReady)
	if remote, _ := e.srv.Agent(agt.Status.AgentID); remote.RuntimeID != id || agt.Status.RuntimeID != id {
		t.Fatalf("remote %+v, status %+v", remote, agt.Status)
	}

	e.get("laptop", &rt)
	reqs := r.forRuntime(t.Context(), &rt)
	if len(reqs) != 1 || reqs[0].Name != "reviewer" {
		t.Fatalf("requeued %v, want only reviewer", reqs)
	}
}

func TestAgentRuntimeRefFollowsRuntime(t *testing.T) {
	obj := agent("reviewer")
	obj.Spec.RuntimeID, obj.Spec.RuntimeRef = "", &v1alpha1.LocalObjectReference{Name: "laptop"}
	ready := runtimeObj("laptop")
	ready.Status.WorkspaceID, ready.Status.RuntimeID = "ws-1", "rt-1"
	apiMeta.SetStatusCondition(&ready.Status.Conditions, metav1.Condition{Type: v1alpha1.ConditionReady, Status: metav1.ConditionTrue, Reason: v1alpha1.ReasonReady})
	e := newRuntimeEnv(t, obj, ready)
	r := &AgentReconciler{e.base()}
	e.mustReconcile(r, "reviewer")

	var rt v1alpha1.MulticaRuntime
	e.get("laptop", &rt)
	rt.Status.RuntimeID = "rt-2"
	if err := e.c.Status().Update(t.Context(), &rt); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "reviewer")
	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	if remote, _ := e.srv.Agent(agt.Status.AgentID); remote.RuntimeID != "rt-2" {
		t.Fatalf("agent on %q, want rt-2", remote.RuntimeID)
	}
}

// An agent binds to a runtime whose settings have not converged, but not
// to one another MulticaRuntime manages.
func TestAgentRuntimeRefReason(t *testing.T) {
	for _, tc := range []struct {
		reason string
		want   string
	}{
		{v1alpha1.ReasonNotConverged, v1alpha1.ReasonReady},
		{v1alpha1.ReasonConflict, v1alpha1.ReasonReferenceUnresolved},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			obj := agent("reviewer")
			obj.Spec.RuntimeID, obj.Spec.RuntimeRef = "", &v1alpha1.LocalObjectReference{Name: "laptop"}
			rt := runtimeObj("laptop")
			rt.Status.WorkspaceID, rt.Status.RuntimeID = "ws-1", "rt-1"
			apiMeta.SetStatusCondition(&rt.Status.Conditions, metav1.Condition{Type: v1alpha1.ConditionReady, Status: metav1.ConditionFalse, Reason: tc.reason})
			e := newRuntimeEnv(t, obj, rt)
			e.mustReconcile(&AgentReconciler{e.base()}, "reviewer")

			var agt v1alpha1.MulticaAgent
			e.get("reviewer", &agt)
			wantReady(t, &agt, tc.want)
			if remote, ok := e.srv.Agent(agt.Status.AgentID); ok != (tc.want == v1alpha1.ReasonReady) || ok && remote.RuntimeID != "rt-1" {
				t.Fatalf("remote %+v, created %v", remote, ok)
			}
		})
	}
}

// Refusals retrying will not change release the finalizer and leave the
// runtime in place.
func TestRuntimeDeleteRefused(t *testing.T) {
	for _, tc := range []struct {
		name     string
		provider string
		owner    string
		set      func(*fake.Server, string)
		want     string
	}{
		{"forbidden", "claude", "user-bob", func(s *fake.Server, _ string) {
			if err := s.SetMember(t.Context(), "ws-1", fake.AdminUserID, "member"); err != nil {
				t.Fatal(err)
			}
		}, "HTTP 403"},
		{"profile instance", "claude", fake.AdminUserID, func(s *fake.Server, id string) { s.SetRuntimeProfile(id, "profile-1") },
			"runtime_profile_instance_delete_unsupported"},
		{"connection", "qoder_cloud", fake.AdminUserID, func(s *fake.Server, _ string) { s.ConnectQoder("ws-1") },
			"runtime_managed_by_connection"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newRuntimeEnv(t)
			id := e.srv.RegisterRuntime("ws-1", "laptop", tc.provider, tc.owner)
			obj := runtimeObj("laptop")
			obj.Spec.Match, obj.Spec.RuntimeID, obj.Spec.DeletionPolicy = nil, id, v1alpha1.DeletionPolicyDelete
			if err := e.c.Create(t.Context(), obj); err != nil {
				t.Fatal(err)
			}
			r := &RuntimeReconciler{e.base()}
			e.mustReconcile(r, "laptop")
			tc.set(e.srv, id)

			var rt v1alpha1.MulticaRuntime
			e.get("laptop", &rt)
			e.delete(&rt)
			e.mustReconcile(r, "laptop")
			if _, ok := e.srv.Runtime(id); !ok || e.exists("laptop", &rt) {
				t.Fatal("runtime deleted, or finalizer not released")
			}
			if ev := <-e.events.Events; !strings.Contains(ev, "Warning Orphaned") || !strings.Contains(ev, tc.want) {
				t.Fatalf("event %q", ev)
			}
		})
	}
}

func TestRuntimeDeleteNotDrained(t *testing.T) {
	obj := runtimeObj("laptop")
	obj.Spec.DeletionPolicy = v1alpha1.DeletionPolicyDelete
	e := newRuntimeEnv(t, obj)
	id := e.register()
	r := &RuntimeReconciler{e.base()}
	e.mustReconcile(r, "laptop")

	e.srv.SetRuntimeBusy(id, true)
	var rt v1alpha1.MulticaRuntime
	e.get("laptop", &rt)
	e.delete(&rt)
	e.mustReconcile(r, "laptop")
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonInUse)
	if _, ok := e.srv.Runtime(id); !ok {
		t.Fatal("runtime deleted with tasks in flight")
	}

	e.srv.SetRuntimeBusy(id, false)
	e.mustReconcile(r, "laptop")
	if _, ok := e.srv.Runtime(id); ok || e.exists("laptop", &rt) {
		t.Fatal("runtime kept, or finalizer not released")
	}
}

// The server drops the owner from shared_with and returns lower-case IDs.
func TestRuntimeSharedWithCanonical(t *testing.T) {
	obj := runtimeObj("laptop")
	obj.Spec.Visibility = v1alpha1.RuntimeVisibilityPrivate
	obj.Spec.SharedWith = &[]v1alpha1.MulticaRef{{ID: "USER-BOB"}, {ID: fake.AdminUserID}, {ID: "user-bob"}}
	e := newRuntimeEnv(t, obj)
	if err := e.srv.SetMember(t.Context(), "ws-1", "user-bob", "member"); err != nil {
		t.Fatal(err)
	}
	id := e.register()
	r := &RuntimeReconciler{e.base()}
	e.mustReconcile(r, "laptop")
	e.mustReconcile(r, "laptop")

	var rt v1alpha1.MulticaRuntime
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonReady)
	if remote, _ := e.srv.Runtime(id); strings.Join(remote.SharedWith, ",") != "user-bob" {
		t.Fatalf("shared with %v", remote.SharedWith)
	}
	if n := e.count(http.MethodPatch, "/api/runtimes"); n != 1 {
		t.Fatalf("%d updates, want 1", n)
	}
}

// sharedWith on a runtime that is Public remotely is a spec error, not a
// request the server rejects.
func TestRuntimeSharedWithPublic(t *testing.T) {
	obj := runtimeObj("laptop")
	obj.Spec.SharedWith = &[]v1alpha1.MulticaRef{{ID: "user-bob"}}
	e := newRuntimeEnv(t, obj)
	id := e.register()
	if _, err := e.api().UpdateRuntime(t.Context(), "ws-1", id, multicaapi.RuntimeRequest{Visibility: "public"}); err != nil {
		t.Fatal(err)
	}
	r := &RuntimeReconciler{e.base()}
	e.mustReconcile(r, "laptop")

	var rt v1alpha1.MulticaRuntime
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonInvalidSpec)
	if c := apiMeta.FindStatusCondition(rt.Status.Conditions, v1alpha1.ConditionReady); !strings.Contains(c.Message, "visibility Private") {
		t.Fatalf("message %q", c.Message)
	}
	if n := e.count(http.MethodPatch, "/api/runtimes"); n != 1 {
		t.Fatalf("%d updates, want only the test's own", n)
	}
}

func TestRuntimeAccessChangeBusy(t *testing.T) {
	obj := runtimeObj("laptop")
	obj.Spec.Visibility = v1alpha1.RuntimeVisibilityPublic
	e := newRuntimeEnv(t, obj)
	id := e.register()
	e.srv.SetRuntimeBusy(id, true)
	r := &RuntimeReconciler{e.base()}
	e.mustReconcile(r, "laptop")

	var rt v1alpha1.MulticaRuntime
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonInUse)
	if remote, _ := e.srv.Runtime(id); remote.Visibility != "private" {
		t.Fatalf("visibility %q while busy", remote.Visibility)
	}

	e.srv.SetRuntimeBusy(id, false)
	e.mustReconcile(r, "laptop")
	e.get("laptop", &rt)
	wantReady(t, &rt, v1alpha1.ReasonReady)
	if remote, _ := e.srv.Runtime(id); remote.Visibility != "public" {
		t.Fatalf("visibility %q", remote.Visibility)
	}
}

func TestAgentRuntimeRefWorkspace(t *testing.T) {
	obj := agent("reviewer")
	obj.Spec.RuntimeID, obj.Spec.RuntimeRef = "", &v1alpha1.LocalObjectReference{Name: "laptop"}
	rt := runtimeObj("laptop")
	rt.Spec.WorkspaceRef.WorkspaceID = "ws-2"
	rt.Status.WorkspaceID, rt.Status.RuntimeID = "ws-2", "rt-1"
	apiMeta.SetStatusCondition(&rt.Status.Conditions, metav1.Condition{Type: v1alpha1.ConditionReady, Status: metav1.ConditionTrue, Reason: v1alpha1.ReasonReady})
	e := newRuntimeEnv(t, obj, rt)
	e.mustReconcile(&AgentReconciler{e.base()}, "reviewer")

	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	wantReady(t, &agt, v1alpha1.ReasonReferenceUnresolved)
	if c := apiMeta.FindStatusCondition(agt.Status.Conditions, v1alpha1.ConditionReady); !strings.Contains(c.Message, `"ws-2"`) || !strings.Contains(c.Message, `"ws-1"`) {
		t.Fatalf("message %q", c.Message)
	}
	if n := len(e.srv.Requests()); n != 0 {
		t.Fatalf("%d API requests", n)
	}
}

// A service account that is a plain member sees its own, shared, and public
// runtimes only.
func TestRuntimeAsServiceAccount(t *testing.T) {
	sa := serviceAccount("runner")
	sa.Spec.Role = v1alpha1.MemberRoleMember
	e := newRuntimeEnv(t, sa, readyServer(), serverSecret(), readyWorkspace())
	e.mustReconcile(&ServiceAccountReconciler{e.base()}, "runner")
	e.get("runner", sa)
	user := sa.Status.UserID

	own := e.srv.RegisterRuntime("ws-1", "runner", "claude", user)
	hidden := e.srv.RegisterRuntime("ws-1", "laptop", "claude", fake.AdminUserID)
	public := e.srv.RegisterRuntime("ws-1", "laptop", "codex", fake.AdminUserID)
	shared := e.srv.RegisterRuntime("ws-1", "laptop", "opencode", fake.AdminUserID)
	for id, req := range map[string]multicaapi.RuntimeRequest{
		public: {Visibility: "public"},
		shared: {SharedWith: &[]string{user}},
	} {
		if _, err := e.api().UpdateRuntime(t.Context(), "ws-1", id, req); err != nil {
			t.Fatal(err)
		}
	}
	r := &RuntimeReconciler{e.base()}
	for name, tc := range map[string]struct{ id, reason string }{
		"own": {own, v1alpha1.ReasonReady}, "hidden": {hidden, v1alpha1.ReasonRuntimeNotRegistered},
		"public": {public, v1alpha1.ReasonReady}, "shared": {shared, v1alpha1.ReasonReady},
	} {
		obj := runtimeObj(name)
		obj.Spec.ServerRef, obj.Spec.WorkspaceRef, obj.Spec.Match = nil, nil, nil
		obj.Spec.AccountRef, obj.Spec.RuntimeID = &v1alpha1.MulticaAccountRef{Name: "runner"}, tc.id
		if err := e.c.Create(t.Context(), obj); err != nil {
			t.Fatal(err)
		}
		e.mustReconcile(r, name)
		var rt v1alpha1.MulticaRuntime
		e.get(name, &rt)
		if c := apiMeta.FindStatusCondition(rt.Status.Conditions, v1alpha1.ConditionReady); c == nil || c.Reason != tc.reason {
			t.Fatalf("%s: Ready %+v, want %s", name, c, tc.reason)
		}
	}
}

// Only changes to what a runtimeRef resolves to requeue agents.
func TestRuntimeBindingChanged(t *testing.T) {
	old := runtimeObj("laptop")
	old.Status.WorkspaceID, old.Status.RuntimeID, old.Status.Online = "ws-1", "rt-1", true
	apiMeta.SetStatusCondition(&old.Status.Conditions, metav1.Condition{Type: v1alpha1.ConditionReady, Status: metav1.ConditionTrue, Reason: v1alpha1.ReasonReady})
	for name, tc := range map[string]struct {
		set  func(*v1alpha1.MulticaRuntime)
		want bool
	}{
		"heartbeat": {func(rt *v1alpha1.MulticaRuntime) {
			rt.Status.Online, rt.Status.LastSeenAt = false, &metav1.Time{Time: time.Now()}
		}, false},
		"runtime ID":   {func(rt *v1alpha1.MulticaRuntime) { rt.Status.RuntimeID = "rt-2" }, true},
		"workspace ID": {func(rt *v1alpha1.MulticaRuntime) { rt.Status.WorkspaceID = "ws-2" }, true},
		"reason": {func(rt *v1alpha1.MulticaRuntime) {
			apiMeta.SetStatusCondition(&rt.Status.Conditions, metav1.Condition{Type: v1alpha1.ConditionReady, Status: metav1.ConditionFalse, Reason: v1alpha1.ReasonConflict})
		}, true},
	} {
		updated := old.DeepCopy()
		tc.set(updated)
		if got := runtimeBindingChanged.Update(event.UpdateEvent{ObjectOld: old, ObjectNew: updated}); got != tc.want {
			t.Errorf("%s: requeue %v, want %v", name, got, tc.want)
		}
	}
}
