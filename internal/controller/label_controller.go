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

// NewLabelReconciler returns a LabelReconciler.
func NewLabelReconciler(mgr ctrl.Manager) *LabelReconciler {
	return &LabelReconciler{newAPIReconciler(mgr)}
}

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicalabels,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicalabels/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicalabels/finalizers,verbs=update

// Reconcile creates, adopts, or updates the label.
func (r *LabelReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaLabel{}, labelFinalizer, r.apply, r.cleanup)
}

func (r *LabelReconciler) apply(ctx context.Context, l *v1alpha1.MulticaLabel) error {
	api, err := r.api(ctx, l.Namespace, l.Spec.ServerRef)
	if err != nil {
		return err
	}
	wsID, err := r.workspaceID(ctx, l.Namespace, l.Spec.WorkspaceRef)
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

	var got multicaapi.Label
	if l.Status.LabelID != "" {
		got, err = api.GetLabel(ctx, wsID, l.Status.LabelID)
		if multicaapi.IsNotFound(err) {
			l.Status.LabelID = ""
		} else if err != nil {
			return err
		}
	}
	if l.Status.LabelID == "" {
		got, err = api.CreateLabel(ctx, wsID, desired)
		adopted := multicaapi.IsConflict(err)
		if adopted {
			got, err = adoptByName(l.Spec.AdoptionPolicy, "label", desired.Name,
				func() ([]multicaapi.Label, error) { return api.ListLabels(ctx, wsID, desired.ResourceType) },
				func(l multicaapi.Label) string { return l.Name })
		}
		if err != nil {
			return err
		}
		l.Status.LabelID, l.Status.Adopted = got.ID, adopted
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
	if err := api.DeleteLabel(ctx, l.Status.WorkspaceID, l.Status.LabelID); !multicaapi.IsNotFound(err) {
		return err
	}
	return nil
}

// SetupWithManager registers the controller.
func (r *LabelReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaLabel{}).Complete(r)
}
