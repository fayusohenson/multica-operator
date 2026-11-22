package controller

import (
	"net/http"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
)

func label(name string) *v1alpha1.MulticaLabel {
	return &v1alpha1.MulticaLabel{
		ObjectMeta: meta(name),
		Spec: v1alpha1.MulticaLabelSpec{
			ServerRef: serverRef(), WorkspaceRef: wsRef(), ResourceType: v1alpha1.LabelResourceTypeAgent, Name: "Infra", Color: "#00aaff",
		},
	}
}

func TestLabelCreateAndDrift(t *testing.T) {
	e := newEnv(t, label("infra"), readyWorkspace())
	r := &LabelReconciler{e.base()}
	e.mustReconcile(r, "infra")
	e.mustReconcile(r, "infra")

	var l v1alpha1.MulticaLabel
	e.get("infra", &l)
	wantReady(t, &l, v1alpha1.ReasonReady)
	if remote, _ := e.srv.Label(l.Status.LabelID); remote.ResourceType != "agent" || remote.Color != "#00aaff" {
		t.Fatalf("remote %+v", remote)
	}
	if n := e.count(http.MethodPut, "/api/labels"); n != 0 {
		t.Fatalf("%d updates without drift", n)
	}
	l.Spec.Color = "#112233"
	e.update(&l)
	e.mustReconcile(r, "infra")
	if remote, _ := e.srv.Label(l.Status.LabelID); remote.Color != "#112233" {
		t.Fatalf("color %q", remote.Color)
	}
}

func TestLabelExistingNameConflicts(t *testing.T) {
	e := newEnv(t, label("infra"), readyWorkspace())
	if _, err := e.api().CreateLabel(t.Context(), "ws-1", multicaapi.LabelRequest{ResourceType: "agent", Name: "infra", Color: "#000000"}); err != nil {
		t.Fatal(err)
	}
	_, _ = e.reconcile(&LabelReconciler{e.base()}, "infra")
	var l v1alpha1.MulticaLabel
	e.get("infra", &l)
	wantReady(t, &l, v1alpha1.ReasonConflict)
}
