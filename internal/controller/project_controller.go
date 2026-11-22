package controller

import (
	"context"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	ctrl "sigs.k8s.io/controller-runtime"
)

const projectFinalizer = "multica-operator.dev/project"

// ProjectReconciler reconciles a MulticaProject.
type ProjectReconciler struct{ apiReconciler }

// NewProjectReconciler returns a ProjectReconciler.
func NewProjectReconciler(mgr ctrl.Manager) *ProjectReconciler {
	return &ProjectReconciler{newAPIReconciler(mgr)}
}

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaprojects,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaprojects/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaprojects/finalizers,verbs=update

// Reconcile creates or updates the project. Projects have no unique key, so
// nothing is adopted, and a lost status.projectID creates a second project.
func (r *ProjectReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaProject{}, projectFinalizer, r.apply, r.cleanup)
}

func (r *ProjectReconciler) apply(ctx context.Context, prj *v1alpha1.MulticaProject) error {
	api, err := r.api(ctx, prj.Namespace, prj.Spec.ServerRef)
	if err != nil {
		return err
	}
	wsID, err := r.workspaceID(ctx, prj.Namespace, prj.Spec.WorkspaceRef)
	if err != nil {
		return err
	}
	prj.Status.WorkspaceID = wsID

	desired := multicaapi.ProjectRequest{
		Title:       prj.Spec.Title,
		Description: prj.Spec.Description,
		Status:      wire(prj.Spec.Status),
		Priority:    wire(prj.Spec.Priority),
		Icon:        prj.Spec.Icon,
		StartDate:   prj.Spec.StartDate,
		DueDate:     prj.Spec.DueDate,
	}
	if l := prj.Spec.Lead; l != nil {
		desired.LeadType, desired.LeadID = wire(l.Type), l.ID
	}

	var got multicaapi.Project
	if prj.Status.ProjectID != "" {
		got, err = api.GetProject(ctx, wsID, prj.Status.ProjectID)
		if multicaapi.IsNotFound(err) {
			prj.Status.ProjectID = ""
		} else if err != nil {
			return err
		}
	}
	if prj.Status.ProjectID == "" {
		if got, err = api.CreateProject(ctx, wsID, desired); err != nil {
			return err
		}
		prj.Status.ProjectID = got.ID
	}
	err = converge(desired, got, func() (multicaapi.Project, error) { return api.UpdateProject(ctx, wsID, got.ID, desired) })
	if ref := prj.Spec.WorkflowRef; ref != nil {
		var wf v1alpha1.MulticaIssueWorkflow
		id, werr := r.refID(ctx, prj.Namespace, *ref, &wf)
		if werr == nil && got.WorkflowID != id {
			werr = mappingRequired(api.SetProjectWorkflow(ctx, wsID, got.ID, id, wf.Spec.StatusMapping))
		}
		if werr != nil {
			return werr
		}
	}
	return err
}

func (r *ProjectReconciler) cleanup(ctx context.Context, prj *v1alpha1.MulticaProject) error {
	if prj.Spec.DeletionPolicy != v1alpha1.DeletionPolicyDelete || prj.Status.ProjectID == "" {
		return nil
	}
	api, err := r.api(ctx, prj.Namespace, prj.Spec.ServerRef)
	if err != nil {
		return err
	}
	if err := api.DeleteProject(ctx, prj.Status.WorkspaceID, prj.Status.ProjectID); !multicaapi.IsNotFound(err) {
		return err
	}
	return nil
}

// SetupWithManager registers the controller.
func (r *ProjectReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaProject{}).Complete(r)
}
