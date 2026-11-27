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

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaproperties,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaproperties/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaproperties/finalizers,verbs=update

// Reconcile creates, adopts, or updates the property, restoring it if
// archived.
func (r *PropertyReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaProperty{}, propertyFinalizer, r.apply, r.cleanup)
}

func (r *PropertyReconciler) apply(ctx context.Context, p *v1alpha1.MulticaProperty) error {
	api, wsID, err := r.workspaceAPI(ctx, p.Namespace, p.Spec.ServerRef, p.Spec.WorkspaceRef)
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
	got, _, err := ensureRemote(ctx, &r.apiReconciler, p, remoteOps[multicaapi.Property]{
		get: func(id string) (multicaapi.Property, error) { return api.GetProperty(ctx, wsID, id) },
		create: func() (multicaapi.Property, error) {
			create := desired
			create.Type, create.Archived = wire(p.Spec.Type), nil
			create.Config = propertyConfig(p.Spec.Options, nil)
			return api.CreateProperty(ctx, wsID, create)
		},
		adopt: &adoption[multicaapi.Property]{
			policy: p.Spec.AdoptionPolicy, adopted: &p.Status.Adopted, kind: "property", key: desired.Name,
			list:  func() ([]multicaapi.Property, error) { return api.ListProperties(ctx, wsID) },
			keyOf: func(o multicaapi.Property) string { return o.Name }, caseInsensitive: true,
		},
	})
	if err != nil {
		return err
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
	return err
}

// SetupWithManager registers the controller.
func (r *PropertyReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaProperty{}).Complete(r)
}
