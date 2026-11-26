package controller

import (
	"context"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const tokenFinalizer = "multica-operator.dev/token"

// TokenReconciler reconciles a MulticaToken.
type TokenReconciler struct{ apiReconciler }

// NewTokenReconciler returns a TokenReconciler.
func NewTokenReconciler(mgr ctrl.Manager) *TokenReconciler {
	return &TokenReconciler{newAPIReconciler(mgr)}
}

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicatokens,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicatokens/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicatokens/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;update

// Reconcile creates the token once and keeps its Secret up to date.
func (r *TokenReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaToken{}, tokenFinalizer, r.apply, r.cleanup)
}

// issuer creates and revokes tokens for the account a MulticaToken names.
type issuer struct {
	create      func(context.Context) (multicaapi.Token, error)
	revoke      func(context.Context, string) error
	workspaceID string
}

func (r *TokenReconciler) issuer(ctx context.Context, tok *v1alpha1.MulticaToken) (issuer, error) {
	days := int(ptr.Deref(tok.Spec.ExpiresInDays, 0))
	if ref := tok.Spec.AccountRef; ref != nil {
		sa, err := r.account(ctx, tok.Namespace, ref.Name)
		if err != nil {
			return issuer{}, err
		}
		p, err := r.provisioner(ctx, tok.Namespace, sa.Spec.ServerRef.Name)
		if err != nil {
			return issuer{}, err
		}
		return issuer{
			create: func(ctx context.Context) (multicaapi.Token, error) {
				t, err := p.CreateToken(ctx, sa.Status.UserID, tok.Spec.Name, days)
				return multicaapi.Token{ID: t.ID, Token: t.Value, ExpiresAt: t.ExpiresAt}, provisionError(err)
			},
			revoke:      p.RevokeToken,
			workspaceID: sa.Status.WorkspaceID,
		}, nil
	}
	api, err := r.api(ctx, tok.Namespace, *tok.Spec.ServerRef)
	if err != nil {
		return issuer{}, err
	}
	return issuer{
		create: func(ctx context.Context) (multicaapi.Token, error) {
			return api.CreateToken(ctx, multicaapi.TokenRequest{Name: tok.Spec.Name, ExpiresInDays: days})
		},
		revoke: api.RevokeToken,
	}, nil
}

func (r *TokenReconciler) apply(ctx context.Context, tok *v1alpha1.MulticaToken) error {
	iss, err := r.issuer(ctx, tok)
	if err != nil {
		return err
	}
	workspaceID := iss.workspaceID
	if ref := tok.Spec.WorkspaceRef; ref != nil {
		if workspaceID, err = r.workspaceID(ctx, tok.Namespace, *ref); err != nil {
			return err
		}
	}

	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: tok.Spec.SecretName, Namespace: tok.Namespace}}
	if err := r.Get(ctx, client.ObjectKeyFromObject(secret), secret); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	if foreign(secret, tok) {
		return parked(v1alpha1.ReasonSecretConflict, retryUnresolved, "Secret %q already exists and is not owned by this MulticaToken", secret.Name)
	}
	value := secret.Data[v1alpha1.SecretDataToken]

	minted := false
	switch {
	case tok.Status.TokenID != "" && len(value) == 0:
		return parked(v1alpha1.ReasonTokenValueLost, 0,
			"Secret %q lost the token value, which cannot be read back; recreate the MulticaToken to rotate", secret.Name)
	case tok.Status.TokenID == "" && len(value) > 0 && secret.Annotations[v1alpha1.TokenIDAnnotation] != "":
		// The token was created but recording its ID in status failed.
		tok.Status.TokenID = secret.Annotations[v1alpha1.TokenIDAnnotation]
	case tok.Status.TokenID == "":
		created, err := iss.create(ctx)
		if err != nil {
			return err
		}
		tok.Status.TokenID, value, minted = created.ID, []byte(created.Token), true
		if created.ExpiresAt != nil {
			tok.Status.ExpiresAt = &metav1.Time{Time: *created.ExpiresAt}
		}
	}

	_, err = controllerutil.CreateOrUpdate(ctx, r.Client, secret, func() error {
		if secret.Data == nil {
			secret.Data = map[string][]byte{}
		}
		secret.Data[v1alpha1.SecretDataToken] = value
		if workspaceID != "" {
			secret.Data[v1alpha1.SecretDataWorkspaceID] = []byte(workspaceID)
		} else {
			delete(secret.Data, v1alpha1.SecretDataWorkspaceID)
		}
		applyTemplate(&secret.ObjectMeta, tok.Spec.SecretTemplate)
		metav1.SetMetaDataAnnotation(&secret.ObjectMeta, v1alpha1.TokenIDAnnotation, tok.Status.TokenID)
		metav1.SetMetaDataLabel(&secret.ObjectMeta, "app.kubernetes.io/managed-by", "multica-operator")
		return controllerutil.SetControllerReference(tok, secret, r.Scheme)
	})
	if err != nil && minted {
		// The value exists only in memory, so start over.
		if rerr := iss.revoke(ctx, tok.Status.TokenID); rerr == nil {
			tok.Status.TokenID, tok.Status.ExpiresAt = "", nil
		}
	}
	return err
}

func (r *TokenReconciler) cleanup(ctx context.Context, tok *v1alpha1.MulticaToken) error {
	if tok.Status.TokenID == "" {
		return nil
	}
	if tok.Spec.DeletionPolicy == v1alpha1.DeletionPolicyOrphan {
		return r.release(ctx, tok)
	}
	iss, err := r.issuer(ctx, tok)
	if err != nil {
		return err
	}
	return iss.revoke(ctx, tok.Status.TokenID)
}

// release drops the MulticaToken's ownership of its Secret, so the Secret
// and the still valid token outlive it.
func (r *TokenReconciler) release(ctx context.Context, tok *v1alpha1.MulticaToken) error {
	secret := &corev1.Secret{}
	if err := r.Get(ctx, client.ObjectKey{Namespace: tok.Namespace, Name: tok.Spec.SecretName}, secret); err != nil {
		return client.IgnoreNotFound(err)
	}
	if owner := metav1.GetControllerOf(secret); owner == nil || owner.UID != tok.UID {
		return nil
	}
	if err := controllerutil.RemoveControllerReference(tok, secret, r.Scheme); err != nil {
		return err
	}
	return r.Update(ctx, secret)
}

// forWorkspace returns the MulticaTokens whose workspaceRef names ws.
func (r *TokenReconciler) forWorkspace(ctx context.Context, ws client.Object) []reconcile.Request {
	var list v1alpha1.MulticaTokenList
	if err := r.List(ctx, &list, client.InNamespace(ws.GetNamespace())); err != nil {
		ctrl.LoggerFrom(ctx).Error(err, "listing MulticaTokens for a MulticaWorkspace")
		return nil
	}
	var reqs []reconcile.Request
	for _, t := range list.Items {
		if ref := t.Spec.WorkspaceRef; ref != nil && ref.Name == ws.GetName() {
			reqs = append(reqs, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&t)})
		}
	}
	return reqs
}

// workspaceIDChanged passes MulticaWorkspace updates that change
// status.workspaceID, the only workspace field a token apply reads.
var workspaceIDChanged = predicate.Funcs{UpdateFunc: func(e event.UpdateEvent) bool {
	o, ok1 := e.ObjectOld.(*v1alpha1.MulticaWorkspace)
	n, ok2 := e.ObjectNew.(*v1alpha1.MulticaWorkspace)
	if !ok1 || !ok2 {
		return true
	}
	return o.Status.WorkspaceID != n.Status.WorkspaceID
}}

// SetupWithManager registers the controller.
func (r *TokenReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaToken{}).Owns(&corev1.Secret{}).
		Watches(&v1alpha1.MulticaWorkspace{}, handler.EnqueueRequestsFromMapFunc(r.forWorkspace),
			builder.WithPredicates(workspaceIDChanged)).
		Complete(r)
}
