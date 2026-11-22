// Package controller hosts the multica-operator.dev reconcilers.
package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/recorder"
)

// resync rechecks Ready objects for remote drift and changed references.
const resync = 10 * time.Minute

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

// reconcileObject runs the lifecycle shared by every kind. An empty finalizer
// leaves deletion to garbage collection.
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
		if err := cleanup(ctx, obj); err != nil && !unreachable(err) {
			return report(ctx, c, orig, obj, err)
		} else if err != nil {
			rec.Eventf(obj, nil, corev1.EventTypeWarning, "Orphaned", "Delete",
				"the remote object was left in place: %v", err)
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

// unreachable reports a MulticaServer, service account, or Secret that is
// gone, or a database the operator cannot write to.
func unreachable(err error) bool {
	var p *parkedError
	if !errors.As(err, &p) {
		return false
	}
	switch p.reason {
	case v1alpha1.ReasonServerUnavailable, v1alpha1.ReasonAccountUnavailable, v1alpha1.ReasonAccountUnresolved,
		v1alpha1.ReasonAdminTokenUnavailable, v1alpha1.ReasonSecretUnavailable, v1alpha1.ReasonProvisioningUnsupported:
		return true
	}
	return false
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
	var p *parkedError
	switch {
	case err == nil:
	case errors.As(err, &p):
		cond.Status, cond.Reason, cond.Message = metav1.ConditionFalse, p.reason, p.msg
		if p.ready {
			cond.Status = metav1.ConditionTrue
		}
		res.RequeueAfter = p.retry
		err = nil
	case rejected(err):
		cond.Status, cond.Reason, cond.Message = metav1.ConditionFalse, v1alpha1.ReasonRejected, err.Error()
		res.RequeueAfter, err = retryUnresolved, nil
	case errors.Is(err, multicaapi.ErrUnreachable):
		cond.Status, cond.Reason, cond.Message = metav1.ConditionFalse, v1alpha1.ReasonServerUnreachable, err.Error()
		res.RequeueAfter, err = retryUnresolved, nil
	case apierrors.IsConflict(err):
		// Another write won a race: retry shortly, keeping the condition.
		cond.Status, cond.Reason, cond.Message = metav1.ConditionFalse, v1alpha1.ReasonPending, err.Error()
		if prev := apiMeta.FindStatusCondition(*obj.StatusConditions(), v1alpha1.ConditionReady); prev != nil {
			cond = *prev
		}
		res, err = ctrl.Result{RequeueAfter: time.Second}, nil
	default:
		cond.Status, cond.Reason, cond.Message = metav1.ConditionFalse, v1alpha1.ReasonRemoteError, err.Error()
		res = ctrl.Result{}
	}
	apiMeta.SetStatusCondition(obj.StatusConditions(), cond)
	if uerr := c.Status().Patch(ctx, obj, client.MergeFrom(orig)); uerr != nil && err == nil {
		return ctrl.Result{}, uerr
	}
	return res, err
}

// rejected reports an HTTP 4xx response that retrying will not change.
func rejected(err error) bool {
	ae, ok := errors.AsType[*multicaapi.APIError](err)
	return ok && ae.Status >= 400 && ae.Status < 500 && ae.Status != http.StatusRequestTimeout && ae.Status != http.StatusTooManyRequests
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

// adoptByName returns the listed object with the name, preferring an exact
// match to one ignoring case, after a create was refused with HTTP 409. It
// reports Conflict unless policy is Adopt.
func adoptByName[T any](policy v1alpha1.AdoptionPolicy, kind, name string, list func() ([]T, error), nameOf func(T) string) (T, error) {
	var zero T
	items, err := list()
	if err != nil {
		return zero, err
	}
	i := slices.IndexFunc(items, func(it T) bool { return nameOf(it) == name })
	if i < 0 {
		i = slices.IndexFunc(items, func(it T) bool { return strings.EqualFold(nameOf(it), name) })
	}
	switch {
	case i < 0:
		return zero, parked(v1alpha1.ReasonConflict, retryUnresolved, "%s %q is taken by one the admin account cannot see", kind, name)
	case policy != v1alpha1.AdoptionPolicyAdopt:
		return zero, parked(v1alpha1.ReasonConflict, retryUnresolved,
			"%s %q exists and was not created by this resource; set adoptionPolicy: Adopt to manage it", kind, name)
	}
	return items[i], nil
}
