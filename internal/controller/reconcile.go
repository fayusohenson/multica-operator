// Package controller hosts the multica-operator.dev reconcilers.
package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	"github.com/fayusohenson/multica-operator/internal/provision"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/recorder"
)

const (
	// resync rechecks Ready objects for remote drift and changed references.
	resync          = 10 * time.Minute
	retryUnresolved = time.Minute
)

type object interface {
	client.Object
	StatusConditions() *[]metav1.Condition
}

// parkedError is an expected wait, reported with its own reason and retried
// after retry (0 waits for a watch event). A ready one reports Ready=True.
type parkedError struct {
	reason string
	retry  time.Duration
	msg    string
	ready  bool
}

func (e *parkedError) Error() string { return e.msg }

func parked(reason string, retry time.Duration, format string, args ...any) error {
	return &parkedError{reason: reason, retry: retry, msg: fmt.Sprintf(format, args...)}
}

// readyAs reports Ready=True with a reason other than Ready.
func readyAs(reason, format string, args ...any) error {
	return &parkedError{reason: reason, retry: resync, msg: fmt.Sprintf(format, args...), ready: true}
}

// asParked returns the expected wait err is, if any.
func asParked(err error) (*parkedError, bool) {
	if p, ok := errors.AsType[*parkedError](err); ok {
		return p, true
	}
	switch {
	case errors.Is(err, provision.ErrUnsupported):
		return &parkedError{reason: v1alpha1.ReasonProvisioningUnsupported, retry: resync, msg: err.Error()}, true
	case multicaapi.IsRejected(err):
		return &parkedError{reason: v1alpha1.ReasonRejected, retry: retryUnresolved, msg: err.Error()}, true
	case errors.Is(err, multicaapi.ErrUnreachable):
		return &parkedError{reason: v1alpha1.ReasonServerUnreachable, retry: retryUnresolved, msg: err.Error()}, true
	}
	return nil, false
}

// orphanedError is a refusal to delete a remote object that retrying will
// not change, so the resource is deleted and the object left in place.
type orphanedError struct{ err error }

func (e orphanedError) Error() string { return e.err.Error() }
func (e orphanedError) Unwrap() error { return e.err }

func orphaned(err error) error { return orphanedError{err} }

// reconcileObject runs the lifecycle shared by every kind. An empty finalizer
// leaves deletion to garbage collection. A cleanup that finds the remote
// object gone succeeds; one refused with HTTP 403 or orphaned, or whose
// server or account is gone, leaves the object in place.
func reconcileObject[T object](ctx context.Context, c client.Client, rec recorder.EventRecorder, req ctrl.Request, obj T, finalizer string,
	apply, cleanup func(context.Context, T) error,
) (ctrl.Result, error) {
	if err := c.Get(ctx, req.NamespacedName, obj); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !obj.GetDeletionTimestamp().IsZero() {
		if !controllerutil.ContainsFinalizer(obj, finalizer) {
			return ctrl.Result{}, nil
		}
		orig := obj.DeepCopyObject().(client.Object)
		switch err := cleanup(ctx, obj); {
		case err == nil, gone(err):
		case dependencyGone(err), multicaapi.IsForbidden(err), errors.As(err, new(orphanedError)):
			rec.Eventf(obj, nil, corev1.EventTypeWarning, "Orphaned", "Delete",
				"the remote object was left in place: %s", multicaapi.Refusal(err))
		default:
			return report(ctx, c, orig, obj, err)
		}
		controllerutil.RemoveFinalizer(obj, finalizer)
		return ctrl.Result{}, client.IgnoreNotFound(c.Update(ctx, obj))
	}
	if finalizer != "" && controllerutil.AddFinalizer(obj, finalizer) {
		if err := c.Update(ctx, obj); err != nil {
			return ctrl.Result{}, err
		}
	}
	orig := obj.DeepCopyObject().(client.Object)
	return report(ctx, c, orig, obj, apply(ctx, obj))
}

// dependencyGone reports a MulticaServer, service account, or Secret that is
// gone, or a database the operator cannot write to.
func dependencyGone(err error) bool {
	p, ok := asParked(err)
	return ok && slices.Contains([]string{
		v1alpha1.ReasonServerUnavailable, v1alpha1.ReasonAccountUnavailable, v1alpha1.ReasonAccountUnresolved,
		v1alpha1.ReasonAdminTokenUnavailable, v1alpha1.ReasonSecretUnavailable, v1alpha1.ReasonProvisioningUnsupported,
	}, p.reason)
}

// report sets the Ready condition and writes the status. It merge-patches
// rather than updates, so a concurrent spec change cannot drop a remote ID
// just recorded; without it, the next reconcile would see its own object as
// one it did not create.
func report(ctx context.Context, c client.Client, orig client.Object, obj object, err error) (ctrl.Result, error) {
	cond := metav1.Condition{
		Type:               v1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             v1alpha1.ReasonReady,
		ObservedGeneration: obj.GetGeneration(),
	}
	res := ctrl.Result{RequeueAfter: resync}
	if p, ok := asParked(err); ok {
		cond.Status, cond.Reason, cond.Message = metav1.ConditionFalse, p.reason, err.Error()
		if p.ready {
			cond.Status = metav1.ConditionTrue
		}
		res.RequeueAfter, err = p.retry, nil
	} else if apierrors.IsConflict(err) {
		cond.Status, cond.Reason, cond.Message = metav1.ConditionFalse, v1alpha1.ReasonPending, err.Error()
		if prev := apiMeta.FindStatusCondition(*obj.StatusConditions(), v1alpha1.ConditionReady); prev != nil {
			cond = *prev
		}
		res, err = ctrl.Result{RequeueAfter: time.Second}, nil
	} else if err != nil {
		cond.Status, cond.Reason, cond.Message = metav1.ConditionFalse, v1alpha1.ReasonRemoteError, err.Error()
		res = ctrl.Result{}
	}
	apiMeta.SetStatusCondition(obj.StatusConditions(), cond)
	if uerr := c.Status().Patch(ctx, obj, client.MergeFrom(orig)); uerr != nil && err == nil {
		return ctrl.Result{}, uerr
	}
	return res, err
}

// tracked is a resource that records the ID of the remote object it manages.
type tracked interface {
	remote
	SetRemoteID(id string)
}

// identified is a remote object.
type identified interface{ GetID() string }

// errGone reports a remote object that exists but counts as deleted, such as
// an archived one that cannot be restored.
var errGone = errors.New("the remote object is gone")

// gone reports a remote object that was deleted, or counts as deleted.
func gone(err error) bool { return multicaapi.IsNotFound(err) || errors.Is(err, errGone) }

// remoteOps reads and creates a kind's remote objects. adopt is nil for kinds
// without a unique key, whose creates are never refused as taken.
type remoteOps[T identified] struct {
	get    func(id string) (T, error)
	create func() (T, error)
	adopt  *adoption[T]
}

// adoption finds the listed remote object holding the key, such as a name,
// that a create was refused for with HTTP 409.
type adoption[T any] struct {
	policy  v1alpha1.AdoptionPolicy
	adopted *bool
	kind    string
	key     string
	list    func() ([]T, error)
	keyOf   func(T) string
	// caseInsensitive is set for kinds whose keys the server compares
	// ignoring case; an exact match is still preferred.
	caseInsensitive bool
	// hidden explains a refusal no listed object accounts for; by default,
	// that one the admin account cannot see holds the key.
	hidden string
}

// ensureRemote returns the remote object obj records, or else creates or
// adopts one and records its ID, reporting whether it did. A recorded ID is
// read past the cache, since a cache that missed one just recorded would
// otherwise create a second object; one get reports gone is forgotten.
func ensureRemote[T identified](ctx context.Context, r *apiReconciler, obj tracked, ops remoteOps[T]) (T, bool, error) {
	var zero T
	id, err := r.liveID(ctx, obj)
	if err != nil {
		return zero, false, err
	}
	if id != "" {
		got, err := ops.get(id)
		if !gone(err) {
			obj.SetRemoteID(id)
			return got, false, err
		}
	}
	obj.SetRemoteID("")
	got, err := ops.create()
	adopted := ops.adopt != nil && multicaapi.IsConflict(err)
	if adopted {
		got, err = ops.adopt.find()
	}
	if err != nil {
		return zero, false, err
	}
	if ops.adopt != nil {
		*ops.adopt.adopted = adopted
	}
	obj.SetRemoteID(got.GetID())
	return got, true, nil
}

// find returns the listed object holding the key, reporting Conflict unless
// policy is Adopt.
func (a *adoption[T]) find() (T, error) {
	var zero T
	items, err := a.list()
	if err != nil {
		return zero, err
	}
	i := slices.IndexFunc(items, func(it T) bool { return a.keyOf(it) == a.key })
	if i < 0 && a.caseInsensitive {
		i = slices.IndexFunc(items, func(it T) bool { return strings.EqualFold(a.keyOf(it), a.key) })
	}
	switch {
	case i < 0:
		hidden := a.hidden
		if hidden == "" {
			hidden = "is taken by one the admin account cannot see"
		}
		return zero, parked(v1alpha1.ReasonConflict, retryUnresolved, "%s %q %s", a.kind, a.key, hidden)
	case a.policy != v1alpha1.AdoptionPolicyAdopt:
		return zero, notCreatedHere("%s %q exists", a.kind, a.key)
	}
	return items[i], nil
}

// notCreatedHere reports a remote object, as format describes it, that
// adoptionPolicy Never leaves alone.
func notCreatedHere(format string, args ...any) error {
	return parked(v1alpha1.ReasonConflict, retryUnresolved,
		"%s and was not created by this resource; set adoptionPolicy: Adopt to manage it", fmt.Sprintf(format, args...))
}

// findByID returns the listed object with the ID, or errGone.
func findByID[T identified](items []T, err error, id string) (T, error) {
	var zero T
	if err != nil {
		return zero, err
	}
	if i := slices.IndexFunc(items, func(it T) bool { return it.GetID() == id }); i >= 0 {
		return items[i], nil
	}
	return zero, errGone
}

// converge updates when a field set in desired differs in current, and
// reports fields the server's response still differs in.
func converge[T any](desired any, current T, update func() (T, error)) error {
	if len(drifted(desired, current)) == 0 {
		return nil
	}
	got, err := update()
	if err != nil {
		return err
	}
	if fields := drifted(desired, got); len(fields) > 0 {
		return parked(v1alpha1.ReasonNotConverged, resync, "the server changed or ignored %s", strings.Join(fields, ", "))
	}
	return nil
}

func drifted(desired, current any) []string {
	d, c := jsonFields(desired), jsonFields(current)
	var fields []string
	for k, v := range d {
		if !reflect.DeepEqual(v, c[k]) {
			fields = append(fields, k)
		}
	}
	slices.Sort(fields)
	return fields
}

func jsonFields(v any) map[string]any {
	b, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func hashOf(data ...any) string {
	b, _ := json.Marshal(data)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// wire converts a CamelCase enum value to Multica's snake_case, e.g.
// InProgress to in_progress and MultiURL to multi_url.
func wire[T ~string](v T) string {
	var b strings.Builder
	prev := ' '
	for _, r := range string(v) {
		if unicode.IsUpper(r) && unicode.IsLower(prev) {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToLower(r))
		prev = r
	}
	return b.String()
}
