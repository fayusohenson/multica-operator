package controller

import (
	"net/http"
	"strings"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func token(name, secretName string) *v1alpha1.MulticaToken {
	return &v1alpha1.MulticaToken{
		ObjectMeta: meta(name),
		Spec:       v1alpha1.MulticaTokenSpec{ServerRef: new(serverRef()), Name: "gitops", SecretName: secretName},
	}
}

func TestTokenWritesOwnedSecret(t *testing.T) {
	e := newEnv(t, token("ci", "ci-token"))
	r := &TokenReconciler{e.base()}
	e.mustReconcile(r, "ci")

	var tok v1alpha1.MulticaToken
	e.get("ci", &tok)
	wantReady(t, &tok, v1alpha1.ReasonReady)
	var s corev1.Secret
	e.get("ci-token", &s)
	rec, _ := e.srv.Token(tok.Status.TokenID)
	if string(s.Data[v1alpha1.SecretDataToken]) != rec.Value || rec.Value == "" {
		t.Fatalf("Secret token %q, minted %q", s.Data[v1alpha1.SecretDataToken], rec.Value)
	}
	if s.Annotations[v1alpha1.TokenIDAnnotation] != tok.Status.TokenID {
		t.Fatalf("annotations %v", s.Annotations)
	}
	if owner := metav1.GetControllerOf(&s); owner == nil || owner.UID != tok.UID {
		t.Fatal("Secret is not controlled by the MulticaToken")
	}

	rv := s.ResourceVersion
	e.mustReconcile(r, "ci")
	e.get("ci-token", &s)
	if s.ResourceVersion != rv || e.count(http.MethodPost, "/api/tokens") != 1 {
		t.Fatal("second reconcile rewrote the Secret or minted again")
	}
}

func TestTokenSecretTracksWorkspace(t *testing.T) {
	e := newEnv(t, token("ci", "ci-token"))
	r := &TokenReconciler{e.base()}
	e.mustReconcile(r, "ci")

	var tok v1alpha1.MulticaToken
	e.get("ci", &tok)
	tok.Spec.WorkspaceRef = &v1alpha1.MulticaWorkspaceRef{WorkspaceID: "ws-1"}
	e.update(&tok)
	e.mustReconcile(r, "ci")

	var s corev1.Secret
	e.get("ci-token", &s)
	if string(s.Data[v1alpha1.SecretDataWorkspaceID]) != "ws-1" || e.count(http.MethodPost, "/api/tokens") != 1 {
		t.Fatalf("workspaceId not added in place: %v", s.Data)
	}
}

func TestTokenPreservesForeignSecretContent(t *testing.T) {
	e := newEnv(t, token("ci", "ci-token"))
	r := &TokenReconciler{e.base()}
	e.mustReconcile(r, "ci")

	var s corev1.Secret
	e.get("ci-token", &s)
	s.Labels["team"] = "platform"
	s.Annotations = map[string]string{"reflector": "on"}
	s.Data["extra"] = []byte("kept")
	e.update(&s)

	var tok v1alpha1.MulticaToken
	e.get("ci", &tok)
	tok.Spec.WorkspaceRef = &v1alpha1.MulticaWorkspaceRef{WorkspaceID: "ws-1"}
	e.update(&tok)
	e.mustReconcile(r, "ci")

	e.get("ci-token", &s)
	if s.Labels["team"] != "platform" || s.Annotations["reflector"] != "on" || string(s.Data["extra"]) != "kept" {
		t.Fatalf("foreign content lost: %v %v %v", s.Labels, s.Annotations, s.Data)
	}
	if s.Annotations[v1alpha1.TokenIDAnnotation] == "" {
		t.Fatal("token-id annotation not restored")
	}
}

func TestTokenAdoptsSecretAfterLostStatus(t *testing.T) {
	e := newEnv(t, token("ci", "ci-token"))
	r := &TokenReconciler{e.base()}
	e.mustReconcile(r, "ci")

	var tok v1alpha1.MulticaToken
	e.get("ci", &tok)
	id := tok.Status.TokenID
	tok.Status = v1alpha1.MulticaTokenStatus{}
	if err := e.c.Status().Update(t.Context(), &tok); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "ci")

	e.get("ci", &tok)
	if tok.Status.TokenID != id || e.count(http.MethodPost, "/api/tokens") != 1 {
		t.Fatalf("token %q re-minted instead of adopted", id)
	}
}

func TestTokenSecretConflict(t *testing.T) {
	e := newEnv(t, token("first", "shared"), token("second", "shared"))
	r := &TokenReconciler{e.base()}
	e.mustReconcile(r, "first")
	e.mustReconcile(r, "second")

	var second v1alpha1.MulticaToken
	e.get("second", &second)
	wantReady(t, &second, v1alpha1.ReasonSecretConflict)
	if second.Status.TokenID != "" || e.count(http.MethodPost, "/api/tokens") != 1 {
		t.Fatal("second token minted into a foreign Secret")
	}
}

func TestTokenValueLost(t *testing.T) {
	e := newEnv(t, token("ci", "ci-token"))
	r := &TokenReconciler{e.base()}
	e.mustReconcile(r, "ci")

	e.delete(&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "ci-token", Namespace: ns}})
	res, err := e.reconcile(r, "ci")
	if err != nil || res.RequeueAfter != 0 {
		t.Fatalf("want a terminal condition, got %+v %v", res, err)
	}
	var tok v1alpha1.MulticaToken
	e.get("ci", &tok)
	wantReady(t, &tok, v1alpha1.ReasonTokenValueLost)
}

func TestTokenExpiry(t *testing.T) {
	obj := token("ci", "ci-token")
	obj.Spec.ExpiresInDays = new(int32(90))
	e := newEnv(t, obj)
	e.mustReconcile(&TokenReconciler{e.base()}, "ci")

	var tok v1alpha1.MulticaToken
	e.get("ci", &tok)
	if tok.Status.ExpiresAt == nil {
		t.Fatal("status.expiresAt not recorded")
	}
}

func TestTokenDeletionRevokes(t *testing.T) {
	e := newEnv(t, token("ci", "ci-token"))
	r := &TokenReconciler{e.base()}
	e.mustReconcile(r, "ci")

	var tok v1alpha1.MulticaToken
	e.get("ci", &tok)
	e.delete(&tok)
	e.mustReconcile(r, "ci")

	if rec, _ := e.srv.Token(tok.Status.TokenID); !rec.Revoked {
		t.Fatal("token not revoked")
	}
	if e.exists("ci", &v1alpha1.MulticaToken{}) {
		t.Fatal("finalizer not released")
	}
}

func TestTokenOrphan(t *testing.T) {
	obj := token("ci", "ci-token")
	obj.Spec.DeletionPolicy = v1alpha1.DeletionPolicyOrphan
	e := newEnv(t, obj)
	r := &TokenReconciler{e.base()}
	e.mustReconcile(r, "ci")

	var tok v1alpha1.MulticaToken
	e.get("ci", &tok)
	e.delete(&tok)
	e.mustReconcile(r, "ci")

	if rec, _ := e.srv.Token(tok.Status.TokenID); rec.Revoked {
		t.Fatal("Orphan revoked the token")
	}
	var s corev1.Secret
	e.get("ci-token", &s)
	if metav1.GetControllerOf(&s) != nil {
		t.Fatal("the Secret is still owned, so it would be garbage collected")
	}
	if e.exists("ci", &v1alpha1.MulticaToken{}) {
		t.Fatal("finalizer not released")
	}
}

func TestTokenRefusesUnownedSecret(t *testing.T) {
	existing := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "ci-token", Namespace: ns},
		Data:       map[string][]byte{v1alpha1.SecretDataToken: []byte("mul_handmade")},
	}
	e := newEnv(t, token("ci", "ci-token"), existing)
	e.mustReconcile(&TokenReconciler{e.base()}, "ci")

	var tok v1alpha1.MulticaToken
	e.get("ci", &tok)
	wantReady(t, &tok, v1alpha1.ReasonSecretConflict)
	var s corev1.Secret
	e.get("ci-token", &s)
	if string(s.Data[v1alpha1.SecretDataToken]) != "mul_handmade" || e.count(http.MethodPost, "/api/tokens") != 0 {
		t.Fatal("an unowned Secret was overwritten")
	}
}

func TestTokenDeletionWithoutServer(t *testing.T) {
	e := newEnv(t, token("ci", "ci-token"))
	r := &TokenReconciler{e.base()}
	e.mustReconcile(r, "ci")

	var tok v1alpha1.MulticaToken
	e.get("ci", &tok)
	// During namespace deletion the admin token Secret may go first.
	e.delete(&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "admin", Namespace: ns}})
	e.delete(&tok)
	e.mustReconcile(r, "ci")
	if e.exists("ci", &v1alpha1.MulticaToken{}) {
		t.Fatal("finalizer not released")
	}
	if ev := <-e.events.Events; !strings.Contains(ev, "Orphaned") {
		t.Fatalf("event %q", ev)
	}
}

// Declared annotations and labels are stamped on the token Secret, e.g. for
// kubernetes-reflector; keys others write survive, and dropped keys are
// removed.
func TestTokenSecretMetadata(t *testing.T) {
	obj := token("ci", "ci-token")
	obj.Spec.SecretTemplate = &v1alpha1.MetadataTemplate{
		Annotations: map[string]string{
			"reflector.v1.k8s.emberstack.com/reflection-allowed":            "true",
			"reflector.v1.k8s.emberstack.com/reflection-allowed-namespaces": "runners",
		},
		Labels: map[string]string{"team": "ops"},
	}
	e := newEnv(t, obj)
	r := &TokenReconciler{e.base()}
	e.mustReconcile(r, "ci")

	var s corev1.Secret
	e.get("ci-token", &s)
	if s.Annotations["reflector.v1.k8s.emberstack.com/reflection-allowed-namespaces"] != "runners" || s.Labels["team"] != "ops" ||
		s.Labels["app.kubernetes.io/managed-by"] != "multica-operator" || s.Annotations[v1alpha1.TokenIDAnnotation] == "" {
		t.Fatalf("metadata %v %v", s.Annotations, s.Labels)
	}

	s.Annotations["someone-else"] = "kept"
	e.update(&s)
	var tok v1alpha1.MulticaToken
	e.get("ci", &tok)
	tok.Spec.SecretTemplate = &v1alpha1.MetadataTemplate{Annotations: map[string]string{"reflector.v1.k8s.emberstack.com/reflection-allowed": "true"}}
	e.update(&tok)
	e.mustReconcile(r, "ci")

	e.get("ci-token", &s)
	if _, ok := s.Annotations["reflector.v1.k8s.emberstack.com/reflection-allowed-namespaces"]; ok {
		t.Fatal("a dropped annotation was kept")
	}
	if _, ok := s.Labels["team"]; ok {
		t.Fatal("a dropped label was kept")
	}
	if s.Annotations["someone-else"] != "kept" || s.Annotations["reflector.v1.k8s.emberstack.com/reflection-allowed"] != "true" {
		t.Fatalf("annotations %v", s.Annotations)
	}
	if _, ok := s.Annotations[managedLabelsAnnotation]; ok {
		t.Fatal("the label record outlived the labels")
	}
}
