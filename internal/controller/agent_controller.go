package controller

import (
	"context"
	"errors"
	"slices"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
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
	return r.actAs(ctx, agt.Namespace, agt.Spec.AccountRef, agt.Spec.ServerRef, agt.Spec.WorkspaceRef)
}

func (r *AgentReconciler) apply(ctx context.Context, agt *v1alpha1.MulticaAgent) error {
	api, wsID, err := r.target(ctx, agt)
	if err != nil {
		return err
	}
	runtimeID := agt.Spec.RuntimeID
	switch {
	case agt.Spec.RuntimeIDFrom != nil:
		runtimeID, err = r.runtimeIDFrom(ctx, agt.Namespace, agt.Spec.RuntimeIDFrom)
	case agt.Spec.RuntimeRef != nil:
		runtimeID, err = r.runtimeRef(ctx, agt.Namespace, agt.Spec.RuntimeRef.Name, wsID)
	}
	if err != nil {
		return err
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

	skills, err := r.refIDs(ctx, agt.Namespace, agt.Spec.SkillIDs, agt.Spec.SkillRefs, func() remote { return &v1alpha1.MulticaSkill{} })
	if err != nil {
		return err
	}
	mcpServers, err := r.refIDs(ctx, agt.Namespace, agt.Spec.MCPServerIDs, agt.Spec.MCPServerRefs, func() remote { return &v1alpha1.MulticaMCPServer{} })
	if err != nil {
		return err
	}
	env, envFingerprint, err := r.env(ctx, agt)
	if err != nil {
		return err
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
	if mcpServers != nil {
		if err := applyAgentMCPServers(ctx, api, wsID, got.ID, *mcpServers); err != nil {
			return err
		}
	}
	if env == nil {
		agt.Status.EnvHash = ""
	} else if hash := hashOf(got.ID, envFingerprint); hash != agt.Status.EnvHash || got.CustomEnvKeyCount != len(env) {
		if err := api.SetAgentEnv(ctx, wsID, got.ID, env); err != nil {
			return err
		}
		agt.Status.EnvHash = hash
	}
	return converge(desired, got, func() (multicaapi.Agent, error) { return api.UpdateAgent(ctx, wsID, got.ID, desired) })
}

// env resolves spec.env, reading valueFrom Secret keys, or returns nil if
// it is unset. fingerprint changes with spec.env and the Secrets it reads.
func (r *AgentReconciler) env(ctx context.Context, agt *v1alpha1.MulticaAgent) (env map[string]string, fingerprint string, err error) {
	if agt.Spec.Env == nil {
		return nil, "", nil
	}
	env, secrets := map[string]string{}, map[string]string{}
	for _, v := range *agt.Spec.Env {
		if v.ValueFrom == nil {
			env[v.Name] = v.Value
			continue
		}
		val, rv, err := secretValue(ctx, r.Client, agt.Namespace, v.ValueFrom.SecretKeyRef, v.Name)
		if errors.As(err, new(missingKeyError)) {
			return nil, "", parked(v1alpha1.ReasonSecretUnavailable, retryUnresolved, "env %s: %v", v.Name, err)
		}
		if err != nil {
			return nil, "", err
		}
		env[v.Name], secrets[v.ValueFrom.SecretKeyRef.Name] = val, rv
	}
	return env, hashOf(*agt.Spec.Env, secrets), nil
}

// applyAgentMCPServers attaches exactly the MCP servers in want, enabled.
func applyAgentMCPServers(ctx context.Context, api *multicaapi.Client, wsID, agentID string, want []string) error {
	got, err := api.ListAgentMCPServers(ctx, wsID, agentID)
	if err != nil {
		return err
	}
	for _, s := range got {
		switch {
		case !slices.Contains(want, s.ID):
			err = api.RemoveAgentMCPServer(ctx, wsID, agentID, s.ID)
		case !s.Enabled:
			err = api.SetAgentMCPServerEnabled(ctx, wsID, agentID, s.ID, true)
		}
		if err != nil && !multicaapi.IsNotFound(err) {
			return err
		}
	}
	for _, id := range want {
		if !slices.ContainsFunc(got, func(s multicaapi.MCPServer) bool { return s.ID == id }) {
			if err := api.AddAgentMCPServer(ctx, wsID, agentID, id); err != nil {
				return err
			}
		}
	}
	return nil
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

// runtimeRef returns the runtime ID of the named MulticaRuntime once it has
// bound to one in workspace wsID. Settings that have not converged do not
// hold agents back, but a Conflict resource does not manage the runtime, and
// a RuntimeNotRegistered one still reports the ID of a runtime that is gone.
func (r *AgentReconciler) runtimeRef(ctx context.Context, namespace, name, wsID string) (string, error) {
	var rt v1alpha1.MulticaRuntime
	id, err := r.refID(ctx, namespace, v1alpha1.MulticaRef{Name: name}, &rt)
	if err != nil {
		return "", err
	}
	if rt.Status.WorkspaceID != wsID {
		return "", parked(v1alpha1.ReasonReferenceUnresolved, retryUnresolved,
			"MulticaRuntime %q is in workspace %q, not the agent's workspace %q", name, rt.Status.WorkspaceID, wsID)
	}
	if c := apiMeta.FindStatusCondition(rt.Status.Conditions, v1alpha1.ConditionReady); c != nil &&
		(c.Reason == v1alpha1.ReasonConflict || c.Reason == v1alpha1.ReasonRuntimeNotRegistered) {
		return "", parked(v1alpha1.ReasonReferenceUnresolved, retryUnresolved, "MulticaRuntime %q is %s", name, c.Reason)
	}
	return id, nil
}

// forRuntime returns the MulticaAgents whose runtimeRef names rt.
func (r *AgentReconciler) forRuntime(ctx context.Context, rt client.Object) []reconcile.Request {
	var list v1alpha1.MulticaAgentList
	if err := r.List(ctx, &list, client.InNamespace(rt.GetNamespace())); err != nil {
		ctrl.LoggerFrom(ctx).Error(err, "listing MulticaAgents for a MulticaRuntime")
		return nil
	}
	var reqs []reconcile.Request
	for _, a := range list.Items {
		if ref := a.Spec.RuntimeRef; ref != nil && ref.Name == rt.GetName() {
			reqs = append(reqs, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&a)})
		}
	}
	return reqs
}

// runtimeBindingChanged passes MulticaRuntime updates that change what a
// runtimeRef resolves to, skipping the status writes that follow a daemon's
// heartbeat.
var runtimeBindingChanged = predicate.Funcs{UpdateFunc: func(e event.UpdateEvent) bool {
	o, ok1 := e.ObjectOld.(*v1alpha1.MulticaRuntime)
	n, ok2 := e.ObjectNew.(*v1alpha1.MulticaRuntime)
	if !ok1 || !ok2 {
		return true
	}
	reason := func(rt *v1alpha1.MulticaRuntime) string {
		if c := apiMeta.FindStatusCondition(rt.Status.Conditions, v1alpha1.ConditionReady); c != nil {
			return c.Reason
		}
		return ""
	}
	return o.Status.RuntimeID != n.Status.RuntimeID || o.Status.WorkspaceID != n.Status.WorkspaceID || reason(o) != reason(n)
}}

// SetupWithManager registers the controller.
func (r *AgentReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaAgent{}).
		Watches(&v1alpha1.MulticaRuntime{}, handler.EnqueueRequestsFromMapFunc(r.forRuntime),
			builder.WithPredicates(runtimeBindingChanged)).
		Complete(r)
}
