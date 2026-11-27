package controller

import (
	"context"
	"strings"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	ctrl "sigs.k8s.io/controller-runtime"
)

const labelFinalizer = "multica-operator.dev/label"

// LabelReconciler reconciles a MulticaLabel.
type LabelReconciler struct{ apiReconciler }

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicalabels,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicalabels/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicalabels/finalizers,verbs=update

// Reconcile creates, adopts, or updates the label.
func (r *LabelReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaLabel{}, labelFinalizer, r.apply, r.cleanup)
}

func (r *LabelReconciler) apply(ctx context.Context, l *v1alpha1.MulticaLabel) error {
	api, wsID, err := r.workspaceAPI(ctx, l.Namespace, l.Spec.ServerRef, l.Spec.WorkspaceRef)
	if err != nil {
		return err
	}
	l.Status.WorkspaceID = wsID
	desired := multicaapi.LabelRequest{
		ResourceType: wire(l.Spec.ResourceType),
		Name:         strings.TrimSpace(l.Spec.Name),
		Description:  strings.TrimSpace(l.Spec.Description),
		Color:        l.Spec.Color,
	}
	got, _, err := ensureRemote(ctx, &r.apiReconciler, l, remoteOps[multicaapi.Label]{
		get:    func(id string) (multicaapi.Label, error) { return api.GetLabel(ctx, wsID, id) },
		create: func() (multicaapi.Label, error) { return api.CreateLabel(ctx, wsID, desired) },
		adopt: &adoption[multicaapi.Label]{
			policy: l.Spec.AdoptionPolicy, adopted: &l.Status.Adopted, kind: "label", key: desired.Name,
			list:  func() ([]multicaapi.Label, error) { return api.ListLabels(ctx, wsID, desired.ResourceType) },
			keyOf: func(o multicaapi.Label) string { return o.Name }, caseInsensitive: true,
		},
	})
	if err != nil {
		return err
	}
	return converge(desired, got, func() (multicaapi.Label, error) { return api.UpdateLabel(ctx, wsID, got.ID, desired) })
}

func (r *LabelReconciler) cleanup(ctx context.Context, l *v1alpha1.MulticaLabel) error {
	if l.Spec.DeletionPolicy != v1alpha1.DeletionPolicyDelete || l.Status.LabelID == "" {
		return nil
	}
	api, err := r.api(ctx, l.Namespace, l.Spec.ServerRef)
	if err != nil {
		return err
	}
	return api.DeleteLabel(ctx, l.Status.WorkspaceID, l.Status.LabelID)
}

// SetupWithManager registers the controller.
func (r *LabelReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaLabel{}).Complete(r)
}
