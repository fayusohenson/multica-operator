package controller

import (
	"context"
	"time"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/provision"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const (
	serviceAccountFinalizer = "multica-operator.dev/serviceaccount"
	// inUseRetry polls for the deletion of the account's users.
	inUseRetry = 5 * time.Second
)

// ServiceAccountReconciler reconciles a MulticaServiceAccount.
type ServiceAccountReconciler struct{ apiReconciler }

// NewServiceAccountReconciler returns a ServiceAccountReconciler.
func NewServiceAccountReconciler(mgr ctrl.Manager) *ServiceAccountReconciler {
	return &ServiceAccountReconciler{newAPIReconciler(mgr)}
}

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaserviceaccounts,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaserviceaccounts/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaserviceaccounts/finalizers,verbs=update

// Reconcile creates the account and keeps its membership.
func (r *ServiceAccountReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaServiceAccount{}, serviceAccountFinalizer, r.apply, r.cleanup)
}

func (r *ServiceAccountReconciler) apply(ctx context.Context, sa *v1alpha1.MulticaServiceAccount) error {
	p, err := r.provisioner(ctx, sa.Namespace, sa.Spec.ServerRef.Name)
	if err != nil {
		return err
	}
	wsID, err := r.workspaceID(ctx, sa.Namespace, sa.Spec.WorkspaceRef)
	if err != nil {
		return err
	}
	name := sa.Spec.DisplayName
	if name == "" {
		name = sa.Name
	}
	// The address is unique per resource and never receives mail.
	email := "service-" + string(sa.UID) + "@multica-operator.invalid"
	userID, err := p.EnsureUser(ctx, email, name)
	if err != nil {
		return provisionError(err)
	}
	sa.Status.UserID, sa.Status.Email = userID, email

	role := sa.Spec.Role
	if role == "" {
		role = v1alpha1.MemberRoleMember
	}
	if err := p.SetMember(ctx, wsID, userID, wire(role)); err != nil {
		return provisionError(err)
	}
	sa.Status.WorkspaceID = wsID
	if err := r.controlToken(ctx, sa, p); err != nil {
		return err
	}
	sa.Status.ControlTokenSecretRef = &v1alpha1.KeySelector{Name: controlSecretName(sa), Key: v1alpha1.SecretDataToken}
	return nil
}

func controlSecretName(sa *v1alpha1.MulticaServiceAccount) string { return sa.Name + "-control" }

// controlToken ensures the token the operator acts as the account with, for
// agents created with accountRef, in the <name>-control Secret.
func (r *ServiceAccountReconciler) controlToken(ctx context.Context, sa *v1alpha1.MulticaServiceAccount, p provision.Provisioner) error {
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: controlSecretName(sa), Namespace: sa.Namespace}}
	err := r.Get(ctx, client.ObjectKeyFromObject(secret), secret)
	if err == nil {
		if owner := metav1.GetControllerOf(secret); owner == nil || owner.UID != sa.UID {
			return parked(v1alpha1.ReasonSecretConflict, retryUnresolved, "Secret %q already exists and is not owned by this MulticaServiceAccount", secret.Name)
		}
		return nil
	}
	if !apierrors.IsNotFound(err) {
		return err
	}
	t, err := p.CreateToken(ctx, sa.Status.UserID, "multica-operator control", 0)
	if err != nil {
		return provisionError(err)
	}
	secret.Labels = map[string]string{"app.kubernetes.io/managed-by": "multica-operator"}
	secret.Annotations = map[string]string{v1alpha1.TokenIDAnnotation: t.ID}
	secret.Data = map[string][]byte{v1alpha1.SecretDataToken: []byte(t.Value)}
	if err := controllerutil.SetControllerReference(sa, secret, r.Scheme); err != nil {
		return err
	}
	if err := r.Create(ctx, secret); err != nil {
		_ = p.RevokeToken(ctx, t.ID)
		return err
	}
	return nil
}

func (r *ServiceAccountReconciler) cleanup(ctx context.Context, sa *v1alpha1.MulticaServiceAccount) error {
	if sa.Status.UserID == "" {
		return nil
	}
	if err := r.inUse(ctx, sa); err != nil {
		return err
	}
	p, err := r.provisioner(ctx, sa.Namespace, sa.Spec.ServerRef.Name)
	if err != nil {
		return err
	}
	if sa.Spec.DeletionPolicy == v1alpha1.DeletionPolicyOrphan {
		return r.revokeControlToken(ctx, sa, p)
	}
	if err := p.RevokeTokens(ctx, sa.Status.UserID); err != nil {
		return provisionError(err)
	}
	if sa.Status.WorkspaceID == "" {
		return nil
	}
	return provisionError(p.RemoveMember(ctx, sa.Status.WorkspaceID, sa.Status.UserID))
}

// inUse reports a MulticaAgent or MulticaToken with accountRef naming the
// account. Their cleanup acts as the account, so it must outlive them.
func (r *ServiceAccountReconciler) inUse(ctx context.Context, sa *v1alpha1.MulticaServiceAccount) error {
	var agents v1alpha1.MulticaAgentList
	if err := r.List(ctx, &agents, client.InNamespace(sa.Namespace)); err != nil {
		return err
	}
	for _, a := range agents.Items {
		if ref := a.Spec.AccountRef; ref != nil && ref.Name == sa.Name {
			return parked(v1alpha1.ReasonInUse, inUseRetry, "MulticaAgent %q uses this account", a.Name)
		}
	}
	var tokens v1alpha1.MulticaTokenList
	if err := r.List(ctx, &tokens, client.InNamespace(sa.Namespace)); err != nil {
		return err
	}
	for _, t := range tokens.Items {
		if ref := t.Spec.AccountRef; ref != nil && ref.Name == sa.Name {
			return parked(v1alpha1.ReasonInUse, inUseRetry, "MulticaToken %q uses this account", t.Name)
		}
	}
	return nil
}

// revokeControlToken revokes the token in the <name>-control Secret, which is
// deleted with the MulticaServiceAccount.
func (r *ServiceAccountReconciler) revokeControlToken(ctx context.Context, sa *v1alpha1.MulticaServiceAccount, p provision.Provisioner) error {
	secret := &corev1.Secret{}
	if err := r.Get(ctx, client.ObjectKey{Namespace: sa.Namespace, Name: controlSecretName(sa)}, secret); err != nil {
		return client.IgnoreNotFound(err)
	}
	if owner := metav1.GetControllerOf(secret); owner == nil || owner.UID != sa.UID {
		return nil
	}
	if id := secret.Annotations[v1alpha1.TokenIDAnnotation]; id != "" {
		return provisionError(p.RevokeToken(ctx, id))
	}
	return nil
}

// SetupWithManager registers the controller.
func (r *ServiceAccountReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaServiceAccount{}).Owns(&corev1.Secret{}).Complete(r)
}
