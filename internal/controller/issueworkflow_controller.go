package controller

import (
	"context"
	"slices"
	"strings"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	ctrl "sigs.k8s.io/controller-runtime"
)

const issueWorkflowFinalizer = "multica-operator.dev/issueworkflow"

const codeStatusMappingRequired = "workflow_status_mapping_required"

// IssueWorkflowReconciler reconciles a MulticaIssueWorkflow.
type IssueWorkflowReconciler struct{ apiReconciler }

// NewIssueWorkflowReconciler returns an IssueWorkflowReconciler.
func NewIssueWorkflowReconciler(mgr ctrl.Manager) *IssueWorkflowReconciler {
	return &IssueWorkflowReconciler{newAPIReconciler(mgr)}
}

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaissueworkflows,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaissueworkflows/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaissueworkflows/finalizers,verbs=update

// Reconcile creates, adopts, or updates the workflow. Issues are only moved
// as statusMapping says.
func (r *IssueWorkflowReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaIssueWorkflow{}, issueWorkflowFinalizer, r.apply, r.cleanup)
}

func (r *IssueWorkflowReconciler) apply(ctx context.Context, wf *v1alpha1.MulticaIssueWorkflow) error {
	api, err := r.api(ctx, wf.Namespace, wf.Spec.ServerRef)
	if err != nil {
		return err
	}
	wsID, err := r.workspaceID(ctx, wf.Namespace, wf.Spec.WorkspaceRef)
	if err != nil {
		return err
	}
	wf.Status.WorkspaceID = wsID
	// The server trims text, so the operator does too.
	desired := multicaapi.IssueWorkflowRequest{Name: strings.TrimSpace(wf.Spec.Name), Description: strings.TrimSpace(wf.Spec.Description)}
	if wf.Spec.Steps != nil {
		steps, err := r.steps(ctx, wf.Namespace, *wf.Spec.Steps)
		if err != nil {
			return err
		}
		desired.Steps = &steps
	}

	var got multicaapi.IssueWorkflow
	if wf.Status.WorkflowID != "" {
		got, err = api.GetIssueWorkflow(ctx, wsID, wf.Status.WorkflowID)
		if multicaapi.IsNotFound(err) {
			wf.Status.WorkflowID = ""
		} else if err != nil {
			return err
		}
	}
	if wf.Status.WorkflowID == "" {
		got, err = api.CreateIssueWorkflow(ctx, wsID, desired)
		adopted := multicaapi.IsConflict(err)
		if adopted {
			got, err = adoptByName(wf.Spec.AdoptionPolicy, "workflow", desired.Name,
				func() ([]multicaapi.IssueWorkflow, error) { return api.ListIssueWorkflows(ctx, wsID) },
				func(w multicaapi.IssueWorkflow) string { return w.Name })
		}
		if err != nil {
			return err
		}
		wf.Status.WorkflowID, wf.Status.Adopted = got.ID, adopted
	}
	err = converge(desired, got, func() (multicaapi.IssueWorkflow, error) {
		req := desired
		req.StatusMapping = wf.Spec.StatusMapping
		return api.UpdateIssueWorkflow(ctx, wsID, got.ID, req)
	})
	return mappingRequired(err)
}

// mappingRequired reports a change that would strand issues as a condition.
func mappingRequired(err error) error {
	if multicaapi.HasCode(err, codeStatusMappingRequired) {
		return parked(v1alpha1.ReasonStatusMappingRequired, resync, "%v; set the MulticaIssueWorkflow's statusMapping to move them", err)
	}
	return err
}

type fixedStatus struct {
	key      string
	head     bool
	required bool
}

// fixedStatuses take fixed places on the board, in this order around the
// others; the required ones are added when missing.
var fixedStatuses = []fixedStatus{{"backlog", true, false}, {"todo", true, true}, {"blocked", false, false}, {"done", false, true}, {"cancelled", false, true}}

// steps resolves handlers and orders the steps as the server stores them,
// so they compare equal to what it returns.
func (r *IssueWorkflowReconciler) steps(ctx context.Context, namespace string, in []v1alpha1.WorkflowStep) ([]multicaapi.WorkflowStep, error) {
	fixed := map[string]multicaapi.WorkflowStep{}
	var custom []multicaapi.WorkflowStep
	for _, s := range in {
		step := multicaapi.WorkflowStep{StatusKey: strings.TrimSpace(s.Status), Handler: multicaapi.WorkflowHandler{Type: "none"}, NextStatusKey: strings.TrimSpace(s.Next), BackStatusKey: strings.TrimSpace(s.Back)}
		if h := s.Handler; h != nil && h.Type != v1alpha1.WorkflowHandlerNone {
			step.Handler.Type, step.Instructions = wire(h.Type), strings.TrimSpace(s.Instructions)
			var obj remote
			switch h.Type {
			case v1alpha1.WorkflowHandlerAgent:
				obj = &v1alpha1.MulticaAgent{}
			case v1alpha1.WorkflowHandlerSquad:
				obj = &v1alpha1.MulticaSquad{}
			case v1alpha1.WorkflowHandlerMember:
				obj = &v1alpha1.MulticaMember{}
			}
			if obj != nil {
				id, err := r.refID(ctx, namespace, v1alpha1.MulticaRef{Name: h.Name, ID: h.ID}, obj)
				if err != nil {
					return nil, err
				}
				step.Handler.ID = id
			}
		}
		if slices.ContainsFunc(fixedStatuses, func(f fixedStatus) bool { return f.key == step.StatusKey }) {
			fixed[step.StatusKey] = step
		} else {
			custom = append(custom, step)
		}
	}
	var head, tail []multicaapi.WorkflowStep
	for _, f := range fixedStatuses {
		step, ok := fixed[f.key]
		if !ok && !f.required {
			continue
		}
		if !ok {
			step = multicaapi.WorkflowStep{StatusKey: f.key, Handler: multicaapi.WorkflowHandler{Type: "none"}}
		}
		if f.head {
			head = append(head, step)
		} else {
			tail = append(tail, step)
		}
	}
	return slices.Concat(head, custom, tail), nil
}

func (r *IssueWorkflowReconciler) cleanup(ctx context.Context, wf *v1alpha1.MulticaIssueWorkflow) error {
	if wf.Spec.DeletionPolicy != v1alpha1.DeletionPolicyDelete || wf.Status.WorkflowID == "" {
		return nil
	}
	api, err := r.api(ctx, wf.Namespace, wf.Spec.ServerRef)
	if err != nil {
		return err
	}
	err = api.DeleteIssueWorkflow(ctx, wf.Status.WorkspaceID, wf.Status.WorkflowID)
	if multicaapi.IsConflict(err) {
		return parked(v1alpha1.ReasonInUse, retryUnresolved, "%v", err)
	}
	if !multicaapi.IsNotFound(err) {
		return err
	}
	return nil
}

// SetupWithManager registers the controller.
func (r *IssueWorkflowReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaIssueWorkflow{}).Complete(r)
}
