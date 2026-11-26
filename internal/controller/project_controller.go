package controller

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime"
)

const (
	projectFinalizer = "multica-operator.dev/project"
	githubRepo       = "github_repo"
)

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
		Visibility:  wire(prj.Spec.Visibility),
	}
	if l := prj.Spec.Lead; l != nil {
		desired.LeadType, desired.LeadID = wire(l.Type), l.ID
	}

	if prj.Status.ProjectID, err = r.liveID(ctx, prj); err != nil {
		return err
	}
	var got multicaapi.Project
	if id := prj.Status.ProjectID; id != "" {
		got, err = api.GetProject(ctx, wsID, id)
		// A private project hides from an account removed from it; a
		// workspace owner can rejoin.
		if multicaapi.IsNotFound(err) && prj.Spec.Visibility == v1alpha1.ProjectVisibilityPrivate {
			switch jerr := api.JoinProject(ctx, wsID, id); {
			case jerr == nil:
				got, err = api.GetProject(ctx, wsID, id)
			case !rejected(jerr):
				return jerr
			case !multicaapi.IsNotFound(jerr):
				return parked(v1alpha1.ReasonConflict, retryUnresolved,
					"the admin account was removed from private project %s and cannot rejoin it: %v", id, jerr)
			}
		}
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
	if prj.Spec.Members != nil {
		lead := ""
		if l := prj.Spec.Lead; l != nil && l.Type == v1alpha1.ProjectLeadTypeMember {
			lead = l.ID
		} else if l == nil && got.LeadType == "member" {
			lead = got.LeadID
		}
		if merr := r.applyMembers(ctx, api, prj, lead); merr != nil {
			return merr
		}
	}
	if repos := prj.Spec.Repositories; repos != nil {
		if rerr := applyRepositories(ctx, api, wsID, got.ID, *repos); rerr != nil {
			return rerr
		}
	}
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

// applyMembers makes the project's members spec.members, keeping the
// operator's account and the member lead.
func (r *ProjectReconciler) applyMembers(ctx context.Context, api *multicaapi.Client, prj *v1alpha1.MulticaProject, lead string) error {
	wsID, id := prj.Status.WorkspaceID, prj.Status.ProjectID
	var want []string
	for _, ref := range *prj.Spec.Members {
		userID, err := r.refID(ctx, prj.Namespace, ref, &v1alpha1.MulticaMember{})
		if err != nil {
			return err
		}
		want = append(want, userID)
	}
	got, err := api.ListProjectMembers(ctx, wsID, id)
	if err != nil {
		return err
	}
	isMember := func(userID string) bool {
		return slices.ContainsFunc(got, func(m multicaapi.ProjectMember) bool { return m.UserID == userID })
	}
	var add []string
	for _, userID := range want {
		if !isMember(userID) && !slices.Contains(add, userID) {
			add = append(add, userID)
		}
	}
	if len(add) > 0 {
		if err := api.AddProjectMembers(ctx, wsID, id, add); err != nil {
			return err
		}
	}
	var me string
	for _, m := range got {
		if m.UserID == lead || slices.Contains(want, m.UserID) {
			continue
		}
		if me == "" {
			u, err := api.Me(ctx)
			if err != nil {
				return err
			}
			me = u.ID
		}
		if m.UserID == me {
			continue
		}
		if err := api.RemoveProjectMember(ctx, wsID, id, m.UserID); err != nil && !multicaapi.IsNotFound(err) {
			return err
		}
	}
	return nil
}

// applyRepositories makes the project's github_repo resources repos, in
// order, leaving other resources alone.
func applyRepositories(ctx context.Context, api *multicaapi.Client, wsID, id string, repos []v1alpha1.ProjectRepository) error {
	got, err := api.ListProjectResources(ctx, wsID, id)
	if err != nil {
		return err
	}
	byURL := map[string]multicaapi.ProjectResource{}
	refs := map[string]multicaapi.GitRepoRef{}
	for _, res := range got {
		if res.ResourceType != githubRepo {
			continue
		}
		var ref multicaapi.GitRepoRef
		_ = json.Unmarshal(res.ResourceRef, &ref)
		_, dup := byURL[ref.URL]
		if dup || !slices.ContainsFunc(repos, func(r v1alpha1.ProjectRepository) bool { return r.URL == ref.URL }) {
			if err := api.DeleteProjectResource(ctx, wsID, id, res.ID); err != nil && !multicaapi.IsNotFound(err) {
				return err
			}
			continue
		}
		byURL[ref.URL], refs[ref.URL] = res, ref
	}
	for i, repo := range repos {
		// The spec has no branch hint, so the one set in Multica is kept.
		ref := multicaapi.GitRepoRef{URL: repo.URL, DefaultBranchHint: refs[repo.URL].DefaultBranchHint, Ref: repo.Ref}
		raw, err := json.Marshal(ref)
		if err != nil {
			return err
		}
		req := multicaapi.ProjectResourceRequest{ResourceRef: raw, Label: repo.Label, Position: int32(i)}
		cur, ok := byURL[repo.URL]
		switch {
		case !ok:
			req.ResourceType = githubRepo
			_, err = api.CreateProjectResource(ctx, wsID, id, req)
		case refs[repo.URL] != ref || cur.Label != repo.Label || cur.Position != req.Position:
			_, err = api.UpdateProjectResource(ctx, wsID, id, cur.ID, req)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *ProjectReconciler) cleanup(ctx context.Context, prj *v1alpha1.MulticaProject) error {
	if prj.Spec.DeletionPolicy != v1alpha1.DeletionPolicyDelete || prj.Status.ProjectID == "" {
		return nil
	}
	api, err := r.api(ctx, prj.Namespace, prj.Spec.ServerRef)
	if err != nil {
		return err
	}
	err = api.DeleteProject(ctx, prj.Status.WorkspaceID, prj.Status.ProjectID)
	if multicaapi.IsForbidden(err) {
		r.Recorder.Eventf(prj, nil, corev1.EventTypeWarning, "Orphaned", "Delete",
			"the admin account may not delete project %s, so it was left in place", prj.Status.ProjectID)
		return nil
	}
	if !multicaapi.IsNotFound(err) {
		return err
	}
	return nil
}

// SetupWithManager registers the controller.
func (r *ProjectReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaProject{}).Complete(r)
}
