package controller

import (
	"context"
	"slices"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const agentFinalizer = "multica-operator.dev/agent"

// AgentReconciler reconciles a MulticaAgent.
type AgentReconciler struct{ apiReconciler }

// NewAgentReconciler returns an AgentReconciler.
func NewAgentReconciler(mgr ctrl.Manager) *AgentReconciler {
	return &AgentReconciler{newAPIReconciler(mgr)}
}

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaagents,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaagents/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaagents/finalizers,verbs=update

// Reconcile creates, adopts, or updates the agent. An agent lost from status
// (deleted remotely) is recreated; one with its name that this resource did
// not create is adopted only with adoptionPolicy Adopt.
func (r *AgentReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaAgent{}, agentFinalizer, r.apply, r.cleanup)
}

// target returns the client and workspace the agent is managed with.
func (r *AgentReconciler) target(ctx context.Context, agt *v1alpha1.MulticaAgent) (*multicaapi.Client, string, error) {
	if ref := agt.Spec.AccountRef; ref != nil {
		return r.accountAPI(ctx, agt.Namespace, ref.Name)
	}
	api, err := r.api(ctx, agt.Namespace, *agt.Spec.ServerRef)
	if err != nil {
		return nil, "", err
	}
	wsID, err := r.workspaceID(ctx, agt.Namespace, *agt.Spec.WorkspaceRef)
	return api, wsID, err
}

func (r *AgentReconciler) apply(ctx context.Context, agt *v1alpha1.MulticaAgent) error {
	api, wsID, err := r.target(ctx, agt)
	if err != nil {
		return err
	}
	runtimeID := agt.Spec.RuntimeID
	if from := agt.Spec.RuntimeIDFrom; from != nil {
		if runtimeID, err = r.runtimeIDFrom(ctx, agt.Namespace, from); err != nil {
			return err
		}
	}
	agt.Status.WorkspaceID, agt.Status.RuntimeID = wsID, runtimeID

	desired := multicaapi.AgentRequest{
		Name:               agt.Spec.Name,
		RuntimeID:          runtimeID,
		Description:        agt.Spec.Description,
		Instructions:       agt.Spec.Instructions,
		Model:              agt.Spec.Model,
		ThinkingLevel:      agt.Spec.ThinkingLevel,
		MaxConcurrentTasks: agt.Spec.MaxConcurrentTasks,
		CustomArgs:         agt.Spec.CustomArgs,
		PermissionMode:     wire(agt.Spec.PermissionMode),
	}
	for _, s := range agt.Spec.ConversationStarters {
		desired.ConversationStarters = append(desired.ConversationStarters, multicaapi.ConversationStarter(s))
	}

	var skills *[]string
	if agt.Spec.SkillIDs != nil || agt.Spec.SkillRefs != nil {
		ids := slices.Clone(ptr.Deref(agt.Spec.SkillIDs, []string{}))
		for _, ref := range agt.Spec.SkillRefs {
			id, err := r.refID(ctx, agt.Namespace, v1alpha1.MulticaRef{Name: ref.Name}, &v1alpha1.MulticaSkill{})
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		slices.Sort(ids)
		ids = slices.Compact(ids)
		skills = &ids
	}

	var got multicaapi.Agent
	if agt.Status.AgentID != "" {
		got, err = api.GetAgent(ctx, wsID, agt.Status.AgentID)
		if multicaapi.IsNotFound(err) {
			agt.Status.AgentID = ""
		} else if err != nil {
			return err
		}
	}
	if agt.Status.AgentID == "" {
		create := desired
		if skills != nil {
			create.SkillIDs = *skills
		}
		var adopted bool
		if got, adopted, err = createAgent(ctx, api, wsID, create, agt.Spec.AdoptionPolicy); err != nil {
			return err
		}
		agt.Status.AgentID, agt.Status.Adopted = got.ID, adopted
	}

	if err := r.publishID(ctx, agt); err != nil {
		return err
	}
	if got.ArchivedAt != nil {
		if err := api.RestoreAgent(ctx, wsID, got.ID); err != nil && !multicaapi.IsConflict(err) {
			return err
		}
	}
	if want := skills; want != nil && !slices.Equal(skillIDs(got), *want) {
		if err := api.SetAgentSkills(ctx, wsID, got.ID, *want); err != nil {
			return err
		}
	}
	return converge(desired, got, func() (multicaapi.Agent, error) { return api.UpdateAgent(ctx, wsID, got.ID, desired) })
}

// publishID writes the agent ID to spec.agentIDConfigMap.
func (r *AgentReconciler) publishID(ctx context.Context, agt *v1alpha1.MulticaAgent) error {
	ref := agt.Spec.AgentIDConfigMap
	if ref == nil {
		return nil
	}
	cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: ref.Name, Namespace: agt.Namespace}}
	if err := r.Get(ctx, client.ObjectKeyFromObject(cm), cm); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	if foreign(cm, agt) {
		return parked(v1alpha1.ReasonConfigMapConflict, retryUnresolved, "ConfigMap %q already exists and is not owned by this MulticaAgent", cm.Name)
	}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, cm, func() error {
		cm.Data = map[string]string{v1alpha1.AgentIDKey: agt.Status.AgentID}
		applyTemplate(&cm.ObjectMeta, ref.Template)
		metav1.SetMetaDataLabel(&cm.ObjectMeta, "app.kubernetes.io/managed-by", "multica-operator")
		return controllerutil.SetControllerReference(agt, cm, r.Scheme)
	})
	return err
}

// createAgent creates the agent, or with policy Adopt returns the
// unarchived agent holding its name, reporting whether it adopted one.
func createAgent(ctx context.Context, api *multicaapi.Client, wsID string, req multicaapi.AgentRequest, policy v1alpha1.AdoptionPolicy) (multicaapi.Agent, bool, error) {
	created, err := api.CreateAgent(ctx, wsID, req)
	if !multicaapi.IsConflict(err) {
		return created, false, err
	}
	list, err := api.ListAgents(ctx, wsID)
	if err != nil {
		return multicaapi.Agent{}, false, err
	}
	for _, a := range list {
		if a.Name != req.Name {
			continue
		}
		if policy != v1alpha1.AdoptionPolicyAdopt {
			return multicaapi.Agent{}, false, parked(v1alpha1.ReasonConflict, retryUnresolved,
				"agent %q exists and was not created by this resource; set adoptionPolicy: Adopt to manage it", req.Name)
		}
		return a, true, nil
	}
	return multicaapi.Agent{}, false, parked(v1alpha1.ReasonConflict, retryUnresolved,
		"agent name %q is held by an archived agent; restore or rename it", req.Name)
}

func skillIDs(a multicaapi.Agent) []string {
	ids := make([]string, len(a.Skills))
	for i, s := range a.Skills {
		ids[i] = s.ID
	}
	slices.Sort(ids)
	return ids
}

func (r *AgentReconciler) cleanup(ctx context.Context, agt *v1alpha1.MulticaAgent) error {
	if agt.Spec.DeletionPolicy == v1alpha1.DeletionPolicyOrphan || agt.Status.AgentID == "" {
		return nil
	}
	api, _, err := r.target(ctx, agt)
	if err != nil {
		return err
	}
	err = api.ArchiveAgent(ctx, agt.Status.WorkspaceID, agt.Status.AgentID)
	if multicaapi.IsNotFound(err) || multicaapi.IsConflict(err) {
		return nil
	}
	return err
}

// SetupWithManager registers the controller.
func (r *AgentReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaAgent{}).Complete(r)
}
