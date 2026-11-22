package controller

import (
	"context"
	"strings"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	ctrl "sigs.k8s.io/controller-runtime"
)

const propertyFinalizer = "multica-operator.dev/property"

// PropertyReconciler reconciles a MulticaProperty.
type PropertyReconciler struct{ apiReconciler }

// NewPropertyReconciler returns a PropertyReconciler.
func NewPropertyReconciler(mgr ctrl.Manager) *PropertyReconciler {
	return &PropertyReconciler{newAPIReconciler(mgr)}
}

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaproperties,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaproperties/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaproperties/finalizers,verbs=update

// Reconcile creates, adopts, or updates the property, restoring it if
// archived.
func (r *PropertyReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaProperty{}, propertyFinalizer, r.apply, r.cleanup)
}

func (r *PropertyReconciler) apply(ctx context.Context, p *v1alpha1.MulticaProperty) error {
	api, err := r.api(ctx, p.Namespace, p.Spec.ServerRef)
	if err != nil {
		return err
	}
	wsID, err := r.workspaceID(ctx, p.Namespace, p.Spec.WorkspaceRef)
	if err != nil {
		return err
	}
	p.Status.WorkspaceID = wsID
	desired := multicaapi.PropertyRequest{
		Name:        strings.TrimSpace(p.Spec.Name),
		Description: strings.TrimSpace(p.Spec.Description),
		Icon:        strings.TrimSpace(p.Spec.Icon),
		Archived:    new(false),
	}

	var got multicaapi.Property
	if p.Status.PropertyID != "" {
		got, err = api.GetProperty(ctx, wsID, p.Status.PropertyID)
		if multicaapi.IsNotFound(err) {
			p.Status.PropertyID = ""
		} else if err != nil {
			return err
		}
	}
	if p.Status.PropertyID == "" {
		create := desired
		create.Type, create.Archived = wire(p.Spec.Type), nil
		create.Config = propertyConfig(p.Spec.Options, nil)
		got, err = api.CreateProperty(ctx, wsID, create)
		adopted := multicaapi.IsConflict(err)
		if adopted {
			got, err = adoptByName(p.Spec.AdoptionPolicy, "property", desired.Name,
				func() ([]multicaapi.Property, error) { return api.ListProperties(ctx, wsID) },
				func(p multicaapi.Property) string { return p.Name })
		}
		if err != nil {
			return err
		}
		p.Status.PropertyID, p.Status.Adopted = got.ID, adopted
	}
	if cfg := propertyConfig(p.Spec.Options, got.Config.Options); cfg != nil && !sameOptions(cfg.Options, got.Config.Options) {
		desired.Config = cfg
	}
	update := func() (multicaapi.Property, error) { return api.UpdateProperty(ctx, wsID, got.ID, desired) }
	if desired.Config != nil {
		if got, err = update(); multicaapi.IsConflict(err) {
			return parked(v1alpha1.ReasonInUse, retryUnresolved, "%v", err)
		} else if err != nil {
			return err
		}
		desired.Config = nil
	}
	return converge(desired, got, update)
}

// propertyConfig returns the desired options, keeping the IDs of current
// ones with the same name so issue values stay attached, or nil when
// options are left alone.
func propertyConfig(options []v1alpha1.PropertyOption, current []multicaapi.PropertyOption) *multicaapi.PropertyConfig {
	if options == nil {
		return nil
	}
	cfg := &multicaapi.PropertyConfig{}
	for _, o := range options {
		opt := multicaapi.PropertyOption{Name: strings.TrimSpace(o.Name), Color: o.Color}
		for _, c := range current {
			if strings.EqualFold(c.Name, opt.Name) {
				opt.ID = c.ID
			}
		}
		cfg.Options = append(cfg.Options, opt)
	}
	return cfg
}

func sameOptions(desired, current []multicaapi.PropertyOption) bool {
	if len(desired) != len(current) {
		return false
	}
	for i := range desired {
		if desired[i].ID != current[i].ID || desired[i].Name != current[i].Name || desired[i].Color != current[i].Color {
			return false
		}
	}
	return true
}

func (r *PropertyReconciler) cleanup(ctx context.Context, p *v1alpha1.MulticaProperty) error {
	if p.Spec.DeletionPolicy != v1alpha1.DeletionPolicyArchive || p.Status.PropertyID == "" {
		return nil
	}
	api, err := r.api(ctx, p.Namespace, p.Spec.ServerRef)
	if err != nil {
		return err
	}
	_, err = api.UpdateProperty(ctx, p.Status.WorkspaceID, p.Status.PropertyID, multicaapi.PropertyRequest{Archived: new(true)})
	if !multicaapi.IsNotFound(err) {
		return err
	}
	return nil
}

// SetupWithManager registers the controller.
func (r *PropertyReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaProperty{}).Complete(r)
}
