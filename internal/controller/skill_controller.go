package controller

import (
	"context"
	"slices"
	"strings"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	ctrl "sigs.k8s.io/controller-runtime"
)

const skillFinalizer = "multica-operator.dev/skill"

// SkillReconciler reconciles a MulticaSkill.
type SkillReconciler struct{ apiReconciler }

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaskills,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaskills/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaskills/finalizers,verbs=update

// Reconcile creates, adopts, or updates the skill.
func (r *SkillReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaSkill{}, skillFinalizer, r.apply, r.cleanup)
}

func (r *SkillReconciler) apply(ctx context.Context, sk *v1alpha1.MulticaSkill) error {
	api, wsID, err := r.workspaceAPI(ctx, sk.Namespace, sk.Spec.ServerRef, sk.Spec.WorkspaceRef)
	if err != nil {
		return err
	}
	sk.Status.WorkspaceID = wsID

	desired := multicaapi.SkillRequest{Name: sk.Spec.Name, Description: sk.Spec.Description, Content: sk.Spec.Content}
	if sk.Spec.Files != nil {
		files := []multicaapi.SkillFile{}
		for _, f := range *sk.Spec.Files {
			files = append(files, multicaapi.SkillFile(f))
		}
		slices.SortFunc(files, byPath)
		desired.Files = &files
	}
	get := func(id string) (multicaapi.Skill, error) { return sortedFiles(api.GetSkill(ctx, wsID, id)) }
	got, created, err := ensureRemote(ctx, &r.apiReconciler, sk, remoteOps[multicaapi.Skill]{
		get:    get,
		create: func() (multicaapi.Skill, error) { return api.CreateSkill(ctx, wsID, desired) },
		adopt: &adoption[multicaapi.Skill]{
			policy: sk.Spec.AdoptionPolicy, adopted: &sk.Status.Adopted, kind: "skill", key: sk.Spec.Name,
			list:  func() ([]multicaapi.Skill, error) { return api.ListSkills(ctx, wsID) },
			keyOf: func(o multicaapi.Skill) string { return o.Name }, caseInsensitive: true,
		},
	})
	if created && err == nil {
		got, err = get(got.ID)
	}
	if err != nil {
		return err
	}
	return converge(desired, got, func() (multicaapi.Skill, error) {
		return sortedFiles(api.UpdateSkill(ctx, wsID, got.ID, desired))
	})
}

// sortedFiles orders a skill's files by path, as desired does.
func sortedFiles(s multicaapi.Skill, err error) (multicaapi.Skill, error) {
	if s.Files == nil {
		s.Files = []multicaapi.SkillFile{}
	}
	slices.SortFunc(s.Files, byPath)
	return s, err
}

func byPath(a, b multicaapi.SkillFile) int { return strings.Compare(a.Path, b.Path) }

func (r *SkillReconciler) cleanup(ctx context.Context, sk *v1alpha1.MulticaSkill) error {
	if sk.Spec.DeletionPolicy != v1alpha1.DeletionPolicyDelete || sk.Status.SkillID == "" {
		return nil
	}
	api, err := r.api(ctx, sk.Namespace, sk.Spec.ServerRef)
	if err != nil {
		return err
	}
	return api.DeleteSkill(ctx, sk.Status.WorkspaceID, sk.Status.SkillID)
}

// SetupWithManager registers the controller.
func (r *SkillReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaSkill{}).Complete(r)
}
