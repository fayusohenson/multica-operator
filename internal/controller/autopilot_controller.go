package controller

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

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

const autopilotFinalizer = "multica-operator.dev/autopilot"

// Data keys of webhook trigger Secrets, and the default signing secret key.
const (
	secretDataURL           = "url"
	secretDataPath          = "path"
	defaultSigningSecretKey = "signingSecret"
)

// AutopilotReconciler reconciles a MulticaAutopilot.
type AutopilotReconciler struct{ apiReconciler }

// NewAutopilotReconciler returns an AutopilotReconciler.
func NewAutopilotReconciler(mgr ctrl.Manager) *AutopilotReconciler {
	return &AutopilotReconciler{newAPIReconciler(mgr)}
}

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaautopilots,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaautopilots/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaautopilots/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;update

// Reconcile creates or updates the autopilot and its triggers. Autopilots
// have no unique key, so nothing is adopted; one archived out of band is
// created again.
func (r *AutopilotReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaAutopilot{}, autopilotFinalizer, r.apply, r.cleanup)
}

func (r *AutopilotReconciler) apply(ctx context.Context, ap *v1alpha1.MulticaAutopilot) error {
	api, err := r.api(ctx, ap.Namespace, ap.Spec.ServerRef)
	if err != nil {
		return err
	}
	wsID, err := r.workspaceID(ctx, ap.Namespace, ap.Spec.WorkspaceRef)
	if err != nil {
		return err
	}
	ap.Status.WorkspaceID = wsID
	desired, err := r.desired(ctx, ap)
	if err != nil {
		return err
	}

	var got multicaapi.Autopilot
	var triggers []multicaapi.AutopilotTrigger
	if ap.Status.AutopilotID != "" {
		got, triggers, err = api.GetAutopilot(ctx, wsID, ap.Status.AutopilotID)
		if multicaapi.IsNotFound(err) || err == nil && got.Status == "archived" {
			ap.Status.AutopilotID = ""
		} else if err != nil {
			return err
		}
	}
	if ap.Status.AutopilotID == "" {
		if got, err = api.CreateAutopilot(ctx, wsID, desired); err != nil {
			return err
		}
		ap.Status.AutopilotID, triggers = got.ID, nil
	}

	update := func() (multicaapi.Autopilot, error) { return api.UpdateAutopilot(ctx, wsID, got.ID, desired) }
	if desired.Subscribers != nil && !slices.Equal(subscriberIDs(*desired.Subscribers), subscriberIDs(got.Subscribers)) {
		if got, err = update(); err != nil {
			return err
		}
	}
	desired.Subscribers = nil
	// A pause the server made, e.g. for a lost runtime, is left for a person
	// to resume.
	pausedByServer := got.Status == "paused" && got.PauseReason != "" && !ap.Spec.Paused
	if !pausedByServer {
		desired.Status = "active"
		if ap.Spec.Paused {
			desired.Status = "paused"
		}
	}
	if err := converge(desired, got, update); err != nil {
		return err
	}
	if ap.Spec.Triggers != nil {
		if err := r.applyTriggers(ctx, api, ap, triggers); err != nil {
			return err
		}
	}
	if pausedByServer {
		return parked(v1alpha1.ReasonPausedByServer, resync, "the server paused the autopilot (%s); resume it in Multica", got.PauseReason)
	}
	return nil
}

func (r *AutopilotReconciler) desired(ctx context.Context, ap *v1alpha1.MulticaAutopilot) (multicaapi.AutopilotRequest, error) {
	req := multicaapi.AutopilotRequest{
		Title:              ap.Spec.Title,
		Description:        ap.Spec.Description,
		ExecutionMode:      wire(ap.Spec.ExecutionMode),
		IssueTitleTemplate: ap.Spec.IssueTitleTemplate,
	}
	var err error
	if a := ap.Spec.Assignee.Agent; a != nil {
		req.AssigneeType = "agent"
		req.AssigneeID, err = r.refID(ctx, ap.Namespace, *a, &v1alpha1.MulticaAgent{})
	} else {
		req.AssigneeType = "squad"
		req.AssigneeID, err = r.refID(ctx, ap.Namespace, *ap.Spec.Assignee.Squad, &v1alpha1.MulticaSquad{})
	}
	if err != nil {
		return req, err
	}
	if p := ap.Spec.Project; p != nil {
		if req.ProjectID, err = r.refID(ctx, ap.Namespace, *p, &v1alpha1.MulticaProject{}); err != nil {
			return req, err
		}
	}
	if subs := ap.Spec.Subscribers; subs != nil {
		out := []multicaapi.AutopilotSubscriber{}
		for _, ref := range *subs {
			id, err := r.refID(ctx, ap.Namespace, ref, &v1alpha1.MulticaMember{})
			if err != nil {
				return req, err
			}
			out = append(out, multicaapi.AutopilotSubscriber{UserType: "member", UserID: id})
		}
		req.Subscribers = &out
	}
	return req, nil
}

func subscriberIDs(subs []multicaapi.AutopilotSubscriber) []string {
	ids := []string{}
	for _, s := range subs {
		ids = append(ids, s.UserID)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// applyTriggers makes the triggers, identified by label, match the spec.
// One whose kind or provider changed is replaced.
func (r *AutopilotReconciler) applyTriggers(ctx context.Context, api *multicaapi.Client, ap *v1alpha1.MulticaAutopilot, current []multicaapi.AutopilotTrigger) error {
	wsID, id := ap.Status.WorkspaceID, ap.Status.AutopilotID
	byLabel := map[string]multicaapi.AutopilotTrigger{}
	for _, t := range current {
		_, dup := byLabel[t.Label]
		wanted := slices.ContainsFunc(*ap.Spec.Triggers, func(s v1alpha1.AutopilotTrigger) bool { return s.Name == t.Label })
		if dup || !wanted {
			if err := api.DeleteAutopilotTrigger(ctx, wsID, id, t.ID); err != nil && !multicaapi.IsNotFound(err) {
				return err
			}
			continue
		}
		byLabel[t.Label] = t
	}
	for _, spec := range *ap.Spec.Triggers {
		want := triggerRequest(spec)
		cur, ok := byLabel[spec.Name]
		if ok && (cur.Kind != want.Kind || cur.Provider != want.Provider && want.Kind == "webhook") {
			if err := api.DeleteAutopilotTrigger(ctx, wsID, id, cur.ID); err != nil && !multicaapi.IsNotFound(err) {
				return err
			}
			ok = false
		}
		var err error
		if !ok {
			create := want
			create.Enabled = nil
			if cur, err = api.CreateAutopilotTrigger(ctx, wsID, id, create); err != nil {
				return err
			}
		}
		update := want
		update.Kind, update.Label, update.Provider = "", "", ""
		if cur.EventFilters == nil {
			cur.EventFilters = []multicaapi.WebhookEventFilter{}
		}
		if len(drifted(update, cur)) > 0 {
			if cur, err = api.UpdateAutopilotTrigger(ctx, wsID, id, cur.ID, update); err != nil {
				return err
			}
		}
		if w := spec.Webhook; w != nil {
			if err := r.applyWebhook(ctx, api, ap, w, cur); err != nil {
				return err
			}
		}
	}
	return nil
}

func triggerRequest(t v1alpha1.AutopilotTrigger) multicaapi.AutopilotTriggerRequest {
	req := multicaapi.AutopilotTriggerRequest{Label: t.Name, Enabled: new(ptr.Deref(t.Enabled, true))}
	if s := t.Schedule; s != nil {
		req.Kind, req.CronExpression, req.Timezone = "schedule", s.Cron, s.Timezone
		return req
	}
	filters := []multicaapi.WebhookEventFilter{}
	for _, f := range t.Webhook.EventFilters {
		out := multicaapi.WebhookEventFilter{Event: f.Event, Actions: f.Actions}
		for _, c := range f.Conditions {
			cond := multicaapi.WebhookCondition{Path: c.Path, Op: wire(c.Op), IgnoreCase: c.IgnoreCase}
			if c.Value != nil {
				cond.Value = json.RawMessage(c.Value.Raw)
			}
			for _, v := range c.Values {
				cond.Values = append(cond.Values, json.RawMessage(v.Raw))
			}
			out.Conditions = append(out.Conditions, cond)
		}
		filters = append(filters, out)
	}
	req.Kind, req.Provider, req.EventFilters = "webhook", strings.ToLower(string(t.Webhook.Provider)), &filters
	return req
}

// applyWebhook writes the trigger's URL to its Secret and sets its signing
// secret.
func (r *AutopilotReconciler) applyWebhook(ctx context.Context, api *multicaapi.Client, ap *v1alpha1.MulticaAutopilot, w *v1alpha1.WebhookTrigger, t multicaapi.AutopilotTrigger) error {
	if ref := w.SigningSecretRef; ref != nil {
		value, err := secretKey(ctx, r.Client, ap.Namespace, *ref, defaultSigningSecretKey)
		if errors.As(err, new(missingKeyError)) {
			return parked(v1alpha1.ReasonSecretUnavailable, retryUnresolved, "signing secret: %v", err)
		} else if err != nil {
			return err
		}
		value = strings.TrimSpace(value)
		// shortcut: the server only reveals the last 4 characters, so a new
		// secret ending like the old one is not applied; rotate both ends.
		if !t.HasSigningSecret || !strings.HasSuffix(value, t.SigningSecretHint) {
			if err := api.SetAutopilotTriggerSigningSecret(ctx, ap.Status.WorkspaceID, ap.Status.AutopilotID, t.ID, value); err != nil {
				return err
			}
		}
	}

	url := t.WebhookURL
	if url == "" {
		srv, err := r.server(ctx, ap.Namespace, ap.Spec.ServerRef.Name)
		if err != nil {
			return err
		}
		if srv.Status.PublicURL != "" {
			url = srv.Status.PublicURL + t.WebhookPath
		}
	}
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: w.SecretName, Namespace: ap.Namespace}}
	if err := r.Get(ctx, client.ObjectKeyFromObject(secret), secret); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	if owner := metav1.GetControllerOf(secret); secret.ResourceVersion != "" && (owner == nil || owner.UID != ap.UID) {
		return parked(v1alpha1.ReasonSecretConflict, retryUnresolved, "Secret %q already exists and is not owned by this MulticaAutopilot", secret.Name)
	}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, secret, func() error {
		secret.Data = map[string][]byte{
			v1alpha1.SecretDataToken: []byte(t.WebhookToken),
			secretDataPath:           []byte(t.WebhookPath),
		}
		if url != "" {
			secret.Data[secretDataURL] = []byte(url)
		}
		metav1.SetMetaDataLabel(&secret.ObjectMeta, "app.kubernetes.io/managed-by", "multica-operator")
		return controllerutil.SetControllerReference(ap, secret, r.Scheme)
	})
	return err
}

func (r *AutopilotReconciler) cleanup(ctx context.Context, ap *v1alpha1.MulticaAutopilot) error {
	if ap.Spec.DeletionPolicy == v1alpha1.DeletionPolicyOrphan || ap.Status.AutopilotID == "" {
		return nil
	}
	api, err := r.api(ctx, ap.Namespace, ap.Spec.ServerRef)
	if err != nil {
		return err
	}
	if err := api.ArchiveAutopilot(ctx, ap.Status.WorkspaceID, ap.Status.AutopilotID); !multicaapi.IsNotFound(err) {
		return err
	}
	return nil
}

// SetupWithManager registers the controller.
func (r *AutopilotReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaAutopilot{}).Owns(&corev1.Secret{}).Complete(r)
}
