package controller

import (
	"context"
	"fmt"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi/fake"
	"github.com/fayusohenson/multica-operator/internal/provision"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func readyServer() *v1alpha1.MulticaServer {
	srv := server("core")
	srv.Spec.Postgres = &v1alpha1.MulticaPostgresSpec{}
	srv.Spec.AdminTokenSecretRef = &v1alpha1.KeySelector{Name: "admin"}
	srv.Status.ServiceURL = fake.URL
	return srv
}

func serviceAccount(name string) *v1alpha1.MulticaServiceAccount {
	return &v1alpha1.MulticaServiceAccount{
		ObjectMeta: meta(name),
		Spec: v1alpha1.MulticaServiceAccountSpec{
			ServerRef:    v1alpha1.MulticaServerRef{Name: "core"},
			WorkspaceRef: v1alpha1.MulticaWorkspaceRef{Name: "ops"},
		},
	}
}

func TestServiceAccountMembership(t *testing.T) {
	e := newEnv(t, serviceAccount("runner"), readyServer(), serverSecret(), readyWorkspace())
	r := &ServiceAccountReconciler{e.base()}
	e.mustReconcile(r, "runner")

	var sa v1alpha1.MulticaServiceAccount
	e.get("runner", &sa)
	wantReady(t, &sa, v1alpha1.ReasonReady)
	if sa.Status.Email != "service-uid-runner@multica-operator.invalid" || sa.Status.WorkspaceID != "ws-1" ||
		sa.Status.ControlTokenSecretRef == nil || sa.Status.ControlTokenSecretRef.Name != "runner-control" {
		t.Fatalf("status %+v", sa.Status)
	}
	if role, _ := e.srv.Member("ws-1", sa.Status.UserID); role != "member" {
		t.Fatalf("role %q", role)
	}

	sa.Spec.Role = v1alpha1.MemberRoleAdmin
	e.update(&sa)
	e.mustReconcile(r, "runner")
	if role, _ := e.srv.Member("ws-1", sa.Status.UserID); role != "admin" {
		t.Fatalf("role %q after update", role)
	}
}

func TestServiceAccountWaitsForServer(t *testing.T) {
	e := newEnv(t, serviceAccount("runner"), server("core"), serverSecret(), readyWorkspace())
	e.mustReconcile(&ServiceAccountReconciler{e.base()}, "runner")

	var sa v1alpha1.MulticaServiceAccount
	e.get("runner", &sa)
	wantReady(t, &sa, v1alpha1.ReasonServerUnresolved)
}

func TestServiceAccountTokens(t *testing.T) {
	tok := token("runner-token", "runner-token")
	tok.Spec.ServerRef, tok.Spec.AccountRef = nil, &v1alpha1.MulticaAccountRef{Name: "runner"}
	e := newEnv(t, serviceAccount("runner"), tok, readyServer(), serverSecret(), readyWorkspace())
	sr, tr := &ServiceAccountReconciler{e.base()}, &TokenReconciler{e.base()}
	e.mustReconcile(sr, "runner")
	e.mustReconcile(tr, "runner-token")

	var sa v1alpha1.MulticaServiceAccount
	e.get("runner", &sa)
	e.get("runner-token", tok)
	wantReady(t, tok, v1alpha1.ReasonReady)
	rec, _ := e.srv.Token(tok.Status.TokenID)
	var s corev1.Secret
	e.get("runner-token", &s)
	if rec.UserID != sa.Status.UserID || string(s.Data[v1alpha1.SecretDataToken]) != rec.Value || string(s.Data[v1alpha1.SecretDataWorkspaceID]) != "ws-1" {
		t.Fatalf("token %+v, Secret %v", rec, s.Data)
	}

	// The account outlives the MulticaToken, whose cleanup needs it.
	other, _ := e.srv.CreateToken(t.Context(), sa.Status.UserID, "manual", 0)
	e.delete(&sa)
	e.delete(tok)
	e.mustReconcile(sr, "runner")
	e.get("runner", &sa)
	wantReady(t, &sa, v1alpha1.ReasonInUse)
	e.mustReconcile(tr, "runner-token")
	if rec, _ := e.srv.Token(tok.Status.TokenID); !rec.Revoked || e.exists("runner-token", &v1alpha1.MulticaToken{}) {
		t.Fatal("token not revoked and released")
	}
	e.mustReconcile(sr, "runner")
	if rec, _ := e.srv.Token(other.ID); !rec.Revoked {
		t.Fatal("deleting the account did not revoke its tokens")
	}
	if _, ok := e.srv.Member("ws-1", sa.Status.UserID); ok {
		t.Fatal("deleting the account did not remove its membership")
	}
}

// Every kind whose cleanup acts as the account keeps it from being deleted.
func TestServiceAccountInUse(t *testing.T) {
	ref := &v1alpha1.MulticaAccountRef{Name: "runner"}
	agt := agent("bot")
	agt.Spec.AccountRef = ref
	tok := token("runner-token", "runner-token")
	tok.Spec.AccountRef = ref
	rt := runtimeObj("laptop")
	rt.Spec.AccountRef = ref
	for _, user := range []client.Object{agt, tok, rt} {
		t.Run(kindOf(user), func(t *testing.T) {
			e := newEnv(t, serviceAccount("runner"), user, readyServer(), serverSecret(), readyWorkspace())
			r := &ServiceAccountReconciler{e.base()}
			e.mustReconcile(r, "runner")
			var sa v1alpha1.MulticaServiceAccount
			e.get("runner", &sa)
			e.delete(&sa)
			e.mustReconcile(r, "runner")
			e.get("runner", &sa)
			wantReady(t, &sa, v1alpha1.ReasonInUse)
		})
	}
}

type unsupportedSchema struct{ provision.Provisioner }

func (unsupportedSchema) EnsureUser(context.Context, string, string) (string, error) {
	return "", fmt.Errorf("%w: missing user.onboarded_at", provision.ErrUnsupported)
}

func TestServiceAccountUnsupportedSchema(t *testing.T) {
	e := newEnv(t, serviceAccount("runner"), readyServer(), serverSecret(), readyWorkspace())
	base := e.base()
	base.NewProvisioner = func(string) provision.Provisioner { return unsupportedSchema{e.srv} }
	e.mustReconcile(&ServiceAccountReconciler{base}, "runner")

	var sa v1alpha1.MulticaServiceAccount
	e.get("runner", &sa)
	wantReady(t, &sa, v1alpha1.ReasonProvisioningUnsupported)
}

func TestServiceAccountOnExternalServer(t *testing.T) {
	obj := serviceAccount("runner")
	obj.Spec.ServerRef = serverRef()
	e := newEnv(t, obj, readyWorkspace())
	e.mustReconcile(&ServiceAccountReconciler{e.base()}, "runner")

	var sa v1alpha1.MulticaServiceAccount
	e.get("runner", &sa)
	wantReady(t, &sa, v1alpha1.ReasonProvisioningUnsupported)
}

func TestServiceAccountOrphan(t *testing.T) {
	obj := serviceAccount("runner")
	obj.Spec.DeletionPolicy = v1alpha1.DeletionPolicyOrphan
	e := newEnv(t, obj, readyServer(), serverSecret(), readyWorkspace())
	sr := &ServiceAccountReconciler{e.base()}
	e.mustReconcile(sr, "runner")

	var sa v1alpha1.MulticaServiceAccount
	e.get("runner", &sa)
	var control corev1.Secret
	e.get("runner-control", &control)
	tok, _ := e.srv.CreateToken(t.Context(), sa.Status.UserID, "runner", 0)
	e.delete(&sa)
	e.mustReconcile(sr, "runner")

	if rec, _ := e.srv.Token(control.Annotations[v1alpha1.TokenIDAnnotation]); !rec.Revoked {
		t.Fatal("the control token outlived the resource")
	}
	if rec, _ := e.srv.Token(tok.ID); rec.Revoked {
		t.Fatal("Orphan revoked the account's tokens")
	}
	if _, ok := e.srv.Member("ws-1", sa.Status.UserID); !ok {
		t.Fatal("Orphan removed the membership")
	}
}
