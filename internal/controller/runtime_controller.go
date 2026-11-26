package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const runtimeFinalizer = "multica-operator.dev/runtime"

// RuntimeReconciler reconciles a MulticaRuntime.
type RuntimeReconciler struct{ apiReconciler }

// NewRuntimeReconciler returns a RuntimeReconciler.
func NewRuntimeReconciler(mgr ctrl.Manager) *RuntimeReconciler {
	return &RuntimeReconciler{newAPIReconciler(mgr)}
}

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaruntimes,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaruntimes/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaruntimes/finalizers,verbs=update

// Reconcile binds to the runtime a daemon registered and keeps its settings.
// It never creates a runtime.
func (r *RuntimeReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaRuntime{}, runtimeFinalizer, r.apply, r.cleanup)
}

// target returns the client and workspace the runtime is managed with.
func (r *RuntimeReconciler) target(ctx context.Context, rt *v1alpha1.MulticaRuntime) (*multicaapi.Client, string, error) {
	return r.actAs(ctx, rt.Namespace, rt.Spec.AccountRef, rt.Spec.ServerRef, rt.Spec.WorkspaceRef)
}

func (r *RuntimeReconciler) apply(ctx context.Context, rt *v1alpha1.MulticaRuntime) error {
	api, wsID, err := r.target(ctx, rt)
	if err != nil {
		return err
	}
	rt.Status.WorkspaceID = wsID
	runtimes, err := api.ListRuntimes(ctx, wsID)
	if err != nil {
		return err
	}
	got, err := r.find(ctx, rt, runtimes)
	if err != nil {
		rt.Status.Online = false
		return err
	}
	if prev := rt.Status.RuntimeID; prev != "" && prev != got.ID {
		r.Recorder.Eventf(rt, nil, corev1.EventTypeNormal, "Reregistered", "Bind",
			"the daemon registered the runtime again: following %s instead of %s", got.ID, prev)
	}
	rt.Status.RuntimeID, rt.Status.DaemonID, rt.Status.Provider, rt.Status.Name = got.ID, got.DaemonID, got.Provider, got.Name
	rt.Status.Online, rt.Status.LastSeenAt = got.Status == "online", nil
	if got.LastSeenAt != nil {
		if t, err := time.Parse(time.RFC3339, *got.LastSeenAt); err == nil {
			rt.Status.LastSeenAt = &metav1.Time{Time: t}
		}
	}

	peers, err := r.peers(ctx, rt)
	if err != nil {
		return err
	}
	for i := range peers {
		if older(&peers[i], rt) {
			return parked(v1alpha1.ReasonConflict, retryUnresolved, "MulticaRuntime %q already selects runtime %s", peers[i].Name, got.ID)
		}
	}

	desired := multicaapi.RuntimeRequest{MaxConcurrentTasks: rt.Spec.MaxConcurrentTasks}
	// Trimmed, as the server stores it.
	if n := rt.Spec.CustomName; n != nil {
		desired.CustomName = new(strings.TrimSpace(*n))
	}
	// Sent only to change it, since sending visibility resets shared_with.
	if v := wire(rt.Spec.Visibility); v != got.Visibility {
		desired.Visibility = v
	}
	if refs := rt.Spec.SharedWith; refs != nil {
		// As the server stores it: canonical lower-case IDs, without the owner.
		ids := []string{}
		for _, ref := range *refs {
			id, err := r.refID(ctx, rt.Namespace, ref, &v1alpha1.MulticaMember{})
			if err != nil {
				return err
			}
			if id = strings.ToLower(id); id != strings.ToLower(got.OwnerID) {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		ids = slices.Compact(ids)
		if len(ids) > 0 && rt.Spec.Visibility == "" && got.Visibility == "public" {
			return parked(v1alpha1.ReasonInvalidSpec, retryUnresolved,
				"the runtime is Public, and sharedWith needs visibility Private; set visibility: Private")
		}
		desired.SharedWith = &ids
	}
	err = converge(desired, got, func() (multicaapi.Runtime, error) { return api.UpdateRuntime(ctx, wsID, got.ID, desired) })
	switch {
	case multicaapi.HasCode(err, "runtime_has_nonowner_dependents"):
		return parked(v1alpha1.ReasonInUse, retryUnresolved,
			"others' agents or runs use the runtime; move them, or confirm restricting it in Multica: %v", err)
	case multicaapi.HasCode(err, "runtime_access_revocation_busy"):
		return parked(v1alpha1.ReasonInUse, retryUnresolved, "work on the runtime is changing: %v", err)
	}
	return err
}

// find returns the registered runtime the spec selects.
func (r *RuntimeReconciler) find(ctx context.Context, rt *v1alpha1.MulticaRuntime, runtimes []multicaapi.Runtime) (multicaapi.Runtime, error) {
	var match func(multicaapi.Runtime) bool
	var what string
	if m := rt.Spec.Match; m != nil {
		match = func(x multicaapi.Runtime) bool {
			return x.DaemonID == m.DaemonID && x.Provider == m.Provider && x.ProfileID == ""
		}
		what = fmt.Sprintf("no %s runtime of daemon %q is", m.Provider, m.DaemonID)
	} else {
		id := rt.Spec.RuntimeID
		if from := rt.Spec.RuntimeIDFrom; from != nil {
			var err error
			if id, err = r.runtimeIDFrom(ctx, rt.Namespace, from); err != nil {
				return multicaapi.Runtime{}, err
			}
		}
		match = func(x multicaapi.Runtime) bool { return x.ID == id }
		what = fmt.Sprintf("runtime %s is not", id)
	}
	i := slices.IndexFunc(runtimes, match)
	if i < 0 {
		return multicaapi.Runtime{}, parked(v1alpha1.ReasonRuntimeNotRegistered, retryUnresolved, "%s registered in the workspace", what)
	}
	return runtimes[i], nil
}

// peers returns the other live MulticaRuntimes in the namespace that
// selected the same runtime.
func (r *RuntimeReconciler) peers(ctx context.Context, rt *v1alpha1.MulticaRuntime) ([]v1alpha1.MulticaRuntime, error) {
	var list v1alpha1.MulticaRuntimeList
	if err := r.List(ctx, &list, client.InNamespace(rt.Namespace)); err != nil {
		return nil, err
	}
	var peers []v1alpha1.MulticaRuntime
	for _, p := range list.Items {
		if p.UID != rt.UID && p.DeletionTimestamp.IsZero() && p.Status.RuntimeID == rt.Status.RuntimeID {
			peers = append(peers, p)
		}
	}
	return peers, nil
}

func (r *RuntimeReconciler) cleanup(ctx context.Context, rt *v1alpha1.MulticaRuntime) error {
	if rt.Spec.DeletionPolicy != v1alpha1.DeletionPolicyDelete || rt.Status.RuntimeID == "" {
		return nil
	}
	// Another MulticaRuntime that selects the runtime keeps it.
	if peers, err := r.peers(ctx, rt); err != nil || len(peers) > 0 {
		return err
	}
	api, _, err := r.target(ctx, rt)
	if err != nil {
		return err
	}
	err = api.DeleteRuntime(ctx, rt.Status.WorkspaceID, rt.Status.RuntimeID)
	switch {
	case multicaapi.IsNotFound(err):
		return nil
	case multicaapi.HasCode(err, "runtime_has_active_agents"):
		return parked(v1alpha1.ReasonInUse, retryUnresolved, "agents are bound to the runtime; archive or rebind them: %v", err)
	case multicaapi.HasCode(err, "runtime_delete_not_drained"):
		return parked(v1alpha1.ReasonInUse, retryUnresolved, "tasks are still in flight on the runtime: %v", err)
	case multicaapi.IsForbidden(err), multicaapi.HasCode(err, "runtime_profile_instance_delete_unsupported"),
		multicaapi.HasCode(err, "runtime_managed_by_connection"):
		r.Recorder.Eventf(rt, nil, corev1.EventTypeWarning, "Orphaned", "Delete",
			"Multica refused to delete runtime %s, so it was left in place: %s", rt.Status.RuntimeID, refusal(err))
		return nil
	}
	return err
}

// refusal names the server's reason for refusing a request.
func refusal(err error) string {
	ae, ok := errors.AsType[*multicaapi.APIError](err)
	if !ok || ae.Code == "" {
		return err.Error()
	}
	return ae.Code + ": " + err.Error()
}

// SetupWithManager registers the controller.
func (r *RuntimeReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaRuntime{}).Complete(r)
}
