package controller

import (
	"net/http"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
)

func property(name string) *v1alpha1.MulticaProperty {
	return &v1alpha1.MulticaProperty{
		ObjectMeta: meta(name),
		Spec: v1alpha1.MulticaPropertySpec{
			ServerRef: serverRef(), WorkspaceRef: wsRef(), Name: "Severity", Type: v1alpha1.PropertyTypeSelect,
			Options: []v1alpha1.PropertyOption{{Name: "Low", Color: "#00ff00"}, {Name: "High", Color: "#ff0000"}},
		},
	}
}

func TestPropertyOptionsKeepIDs(t *testing.T) {
	e := newEnv(t, property("severity"), readyWorkspace())
	r := &PropertyReconciler{e.base()}
	e.mustReconcile(r, "severity")
	e.mustReconcile(r, "severity")

	var p v1alpha1.MulticaProperty
	e.get("severity", &p)
	wantReady(t, &p, v1alpha1.ReasonReady)
	before, _ := e.srv.Property(p.Status.PropertyID)
	if before.Type != "select" || len(before.Config.Options) != 2 {
		t.Fatalf("remote %+v", before)
	}
	if n := e.count(http.MethodPatch, "/api/properties"); n != 0 {
		t.Fatalf("%d updates without drift", n)
	}

	// Recoloring keeps the option, so issue values stay attached.
	p.Spec.Options[1].Color = "#aa0000"
	e.update(&p)
	e.mustReconcile(r, "severity")
	after, _ := e.srv.Property(p.Status.PropertyID)
	if after.Config.Options[1].ID != before.Config.Options[1].ID || after.Config.Options[1].Color != "#aa0000" {
		t.Fatalf("options %+v, before %+v", after.Config.Options, before.Config.Options)
	}

	// An option in use cannot be removed.
	e.srv.MarkInUse(after.Config.Options[0].ID)
	e.get("severity", &p)
	p.Spec.Options = p.Spec.Options[1:]
	e.update(&p)
	e.mustReconcile(r, "severity")
	e.get("severity", &p)
	wantReady(t, &p, v1alpha1.ReasonInUse)
}

func TestPropertyRestoredAndArchived(t *testing.T) {
	obj := property("severity")
	obj.Spec.DeletionPolicy = v1alpha1.DeletionPolicyArchive
	e := newEnv(t, obj, readyWorkspace())
	r := &PropertyReconciler{e.base()}
	e.mustReconcile(r, "severity")
	var p v1alpha1.MulticaProperty
	e.get("severity", &p)

	if _, err := e.api().UpdateProperty(t.Context(), "ws-1", p.Status.PropertyID, propertyArchive(true)); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "severity")
	if remote, _ := e.srv.Property(p.Status.PropertyID); remote.Archived {
		t.Fatal("archived property not restored")
	}

	e.delete(&p)
	e.mustReconcile(r, "severity")
	if remote, _ := e.srv.Property(p.Status.PropertyID); !remote.Archived {
		t.Fatal("property not archived on delete")
	}
}

func propertyArchive(v bool) multicaapi.PropertyRequest {
	return multicaapi.PropertyRequest{Archived: &v}
}
