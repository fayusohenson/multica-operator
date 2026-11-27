package controller

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	"github.com/fayusohenson/multica-operator/internal/multicaapi/fake"
	"github.com/fayusohenson/multica-operator/internal/provision"
	corev1 "k8s.io/api/core/v1"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	kfake "sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const ns = "default"

var testScheme = func() *runtime.Scheme {
	s := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(s)
	_ = v1alpha1.AddToScheme(s)
	return s
}()

type env struct {
	t      *testing.T
	c      client.Client
	srv    *fake.Server
	events *events.FakeRecorder
}

func (e *env) provisioner(string) provision.Provisioner { return e.srv }

// newEnv returns a cluster holding objs, an admin token Secret "admin", and
// the external MulticaServer "multica" that serverRef names, using it.
func newEnv(t *testing.T, objs ...client.Object) *env {
	t.Helper()
	mapper := apiMeta.NewDefaultRESTMapper(nil)
	admin := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "admin", Namespace: ns},
		Data:       map[string][]byte{v1alpha1.SecretDataToken: []byte("mul_admin")},
	}
	c := kfake.NewClientBuilder().
		WithScheme(testScheme).
		WithRESTMapper(mapper).
		WithStatusSubresource(kinds()...).
		WithObjects(append(objs, admin, externalServer())...).
		Build()
	return &env{t: t, c: c, srv: fake.New(), events: events.NewFakeRecorder(10)}
}

// kinds returns one of each multica-operator.dev kind.
func kinds() []client.Object {
	var out []client.Object
	for _, typ := range testScheme.KnownTypes(v1alpha1.GroupVersion) {
		if obj, ok := reflect.TypeAssert[object](reflect.New(typ)); ok {
			out = append(out, obj)
		}
	}
	return out
}

func (e *env) base() apiReconciler {
	return apiReconciler{Client: e.c, APIReader: e.c, Scheme: testScheme, Recorder: e.events, NewProvisioner: e.provisioner, NewClient: func(cfg multicaapi.Config) *multicaapi.Client {
		cfg.HTTPClient = e.srv.Client()
		return multicaapi.New(cfg)
	}}
}

func (e *env) api() *multicaapi.Client {
	return multicaapi.New(multicaapi.Config{BaseURL: fake.URL, Token: "mul_admin", HTTPClient: e.srv.Client()})
}

func (e *env) reconcile(r reconcile.Reconciler, name string) (ctrl.Result, error) {
	return r.Reconcile(e.t.Context(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: ns, Name: name}})
}

func (e *env) mustReconcile(r reconcile.Reconciler, name string) {
	e.t.Helper()
	if _, err := e.reconcile(r, name); err != nil {
		e.t.Fatalf("reconcile %s: %v", name, err)
	}
}

func (e *env) get(name string, obj client.Object) {
	e.t.Helper()
	if err := e.c.Get(e.t.Context(), types.NamespacedName{Namespace: ns, Name: name}, obj); err != nil {
		e.t.Fatalf("get %s: %v", name, err)
	}
}

func (e *env) exists(name string, obj client.Object) bool {
	return e.c.Get(e.t.Context(), types.NamespacedName{Namespace: ns, Name: name}, obj) == nil
}

func (e *env) update(obj client.Object) {
	e.t.Helper()
	if err := e.c.Update(e.t.Context(), obj); err != nil {
		e.t.Fatalf("update: %v", err)
	}
}

func (e *env) delete(obj client.Object) {
	e.t.Helper()
	if err := e.c.Delete(e.t.Context(), obj); err != nil {
		e.t.Fatalf("delete: %v", err)
	}
}

// drainEvents returns the events recorded so far.
func (e *env) drainEvents() []string {
	var out []string
	for {
		select {
		case ev := <-e.events.Events:
			out = append(out, ev)
		default:
			return out
		}
	}
}

// wantEvent fails unless exactly one recorded event contains every substring.
func (e *env) wantEvent(substrs ...string) {
	e.t.Helper()
	events := e.drainEvents()
	n := 0
	for _, ev := range events {
		if !slices.ContainsFunc(substrs, func(s string) bool { return !strings.Contains(ev, s) }) {
			n++
		}
	}
	if n != 1 {
		e.t.Fatalf("%d events contain %q, want 1, among %q", n, substrs, events)
	}
}

func (e *env) count(method, path string) int {
	n := 0
	for _, r := range e.srv.Requests() {
		if r.Method == method && strings.HasPrefix(r.Path, path) {
			n++
		}
	}
	return n
}

func wantReady(t *testing.T, obj object, reason string) {
	t.Helper()
	cond := apiMeta.FindStatusCondition(*obj.StatusConditions(), v1alpha1.ConditionReady)
	if cond == nil || cond.Reason != reason {
		t.Fatalf("Ready reason = %+v, want %s", cond, reason)
	}
	if want := reason == v1alpha1.ReasonReady || reason == v1alpha1.ReasonInvited; (cond.Status == metav1.ConditionTrue) != want {
		t.Fatalf("Ready status = %s with reason %s", cond.Status, reason)
	}
}

func meta(name string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Name: name, Namespace: ns, UID: types.UID("uid-" + name)}
}

func wsRef() v1alpha1.MulticaWorkspaceRef { return v1alpha1.MulticaWorkspaceRef{Name: "ops"} }

// readyAgent is a MulticaAgent with an agent ID, for references.
func readyAgent(name, id string) *v1alpha1.MulticaAgent {
	a := agent(name)
	a.Status.AgentID = id
	return a
}

func serverRef() v1alpha1.MulticaServerRef {
	return v1alpha1.MulticaServerRef{Name: "multica"}
}

// externalServer is a connected external MulticaServer for the fake API.
func externalServer() *v1alpha1.MulticaServer {
	return &v1alpha1.MulticaServer{
		ObjectMeta: meta("multica"),
		Spec: v1alpha1.MulticaServerSpec{External: &v1alpha1.MulticaExternalServerSpec{
			URL: fake.URL, AdminTokenSecretRef: v1alpha1.KeySelector{Name: "admin"},
		}},
		Status: v1alpha1.MulticaServerStatus{ServiceURL: fake.URL},
	}
}
