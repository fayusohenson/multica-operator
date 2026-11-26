package controller

import (
	"errors"
	"net"
	"net/http"
	"syscall"
	"testing"
	"time"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

func TestWire(t *testing.T) {
	for in, want := range map[string]string{
		string(v1alpha1.ProjectStatusInProgress):     "in_progress",
		string(v1alpha1.AgentPermissionModePublicTo): "public_to",
		string(v1alpha1.MemberRoleAdmin):             "admin",
		string(v1alpha1.ProjectPriorityNone):         "none",
		"MultiURL":                                   "multi_url",
		"":                                           "",
	} {
		if got := wire(in); got != want {
			t.Errorf("wire(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUnreachableServerIsParked(t *testing.T) {
	e := newEnv(t, workspace("ops"))
	base := e.base()
	base.NewClient = func(cfg multicaapi.Config) *multicaapi.Client {
		cfg.HTTPClient = &http.Client{Transport: failing{}}
		return multicaapi.New(cfg)
	}
	res, err := e.reconcile(&WorkspaceReconciler{base}, "ops")
	if err != nil || res.RequeueAfter != retryUnresolved {
		t.Fatalf("want a parked retry, got %+v %v", res, err)
	}
	var ws v1alpha1.MulticaWorkspace
	e.get("ops", &ws)
	wantReady(t, &ws, v1alpha1.ReasonServerUnreachable)
}

type failing struct{}

func (failing) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
}

func TestConflictKeepsCondition(t *testing.T) {
	ws := workspace("ops")
	ws.Status.Conditions = []metav1.Condition{{Type: v1alpha1.ConditionReady, Status: metav1.ConditionTrue, Reason: v1alpha1.ReasonReady}}
	e := newEnv(t, ws)
	e.get("ops", ws)
	conflict := apierrors.NewConflict(schema.GroupResource{Resource: "deployments"}, "core", errors.New("modified"))
	res, err := report(t.Context(), e.c, ws.DeepCopy(), ws, conflict)
	if err != nil || res.RequeueAfter != time.Second {
		t.Fatalf("want a quiet retry, got %+v %v", res, err)
	}
	wantReady(t, ws, v1alpha1.ReasonReady)
}

func TestStaleCacheDoesNotCreateTwice(t *testing.T) {
	for _, tc := range []struct {
		kind, path string
		objs       func() []client.Object
		reconciler func(apiReconciler) reconcile.Reconciler
	}{
		{"project", "/api/projects", func() []client.Object { return []client.Object{project("x")} },
			func(b apiReconciler) reconcile.Reconciler { return &ProjectReconciler{b} }},
		{"squad", "/api/squads", func() []client.Object { return []client.Object{squadObj("x"), readyAgent("lead", "agent-lead")} },
			func(b apiReconciler) reconcile.Reconciler { return &SquadReconciler{b} }},
		{"autopilot", "/api/autopilots", func() []client.Object {
			return []client.Object{autopilotObj("x"), readyAgent("lead", "agent-lead"), signing("0123456789abcdef")}
		}, func(b apiReconciler) reconcile.Reconciler { return &AutopilotReconciler{b} }},
		{"quick action", "/api/quick-actions", func() []client.Object {
			qa := quickAction("x")
			qa.Spec.Assignee = nil
			return []client.Object{qa}
		}, func(b apiReconciler) reconcile.Reconciler { return &QuickActionReconciler{b} }},
		// Its create would be refused as a name conflict instead.
		{"MCP server", "/api/workspaces/ws-1/mcp-servers", func() []client.Object { return []client.Object{mcpServerObj("x")} },
			func(b apiReconciler) reconcile.Reconciler { return &MCPServerReconciler{b} }},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			e := newEnv(t, append(tc.objs(), readyWorkspace())...)
			e.srv.AddWorkspace("ws-1")
			e.mustReconcile(tc.reconciler(e.base()), "x")

			// A cache that has not seen the recorded ID yet.
			base := e.base()
			base.Client = newEnv(t, append(tc.objs(), readyWorkspace())...).c
			e.mustReconcile(tc.reconciler(base), "x")
			creates := 0
			for _, req := range e.srv.Requests() {
				if req.Method == http.MethodPost && req.Path == tc.path {
					creates++
				}
			}
			if creates != 1 {
				t.Fatalf("%d creates, want 1", creates)
			}
		})
	}
}
