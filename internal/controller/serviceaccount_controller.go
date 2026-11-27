package controller

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/provision"
	corev1 "k8s.io/api/core/v1"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	serviceAccountFinalizer = "multica-operator.dev/serviceaccount"
	// inUseRetry polls for the deletion of the account's users.
	inUseRetry = 5 * time.Second
)

// ServiceAccountReconciler reconciles a MulticaServiceAccount.
type ServiceAccountReconciler struct{ apiReconciler }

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
		return err
	}
	sa.Status.UserID, sa.Status.Email = userID, email

	role := sa.Spec.Role
	if role == "" {
		role = v1alpha1.MemberRoleMember
	}
	if err := p.SetMember(ctx, wsID, userID, wire(role)); err != nil {
		return err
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
	if err := r.claim(ctx, sa, secret, v1alpha1.ReasonSecretConflict); err != nil || secret.ResourceVersion != "" {
		return err
	}
	return r.mintSecret(ctx, sa, secret, nil, v1alpha1.SecretDataToken, p, sa.Status.UserID, "multica-operator control")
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
		return err
	}
	if sa.Status.WorkspaceID == "" {
		return nil
	}
	return p.RemoveMember(ctx, sa.Status.WorkspaceID, sa.Status.UserID)
}

// accountUser is a resource that may act as a MulticaServiceAccount.
type accountUser interface {
	client.Object
	AccountUser() *v1alpha1.MulticaAccountRef
}

// inUse reports a resource acting as the account, of any kind that can.
// Its cleanup acts as the account too, so the account must outlive it.
func (r *ServiceAccountReconciler) inUse(ctx context.Context, sa *v1alpha1.MulticaServiceAccount) error {
	types := r.Scheme.KnownTypes(v1alpha1.GroupVersion)
	for _, kind := range slices.Sorted(maps.Keys(types)) {
		typ := types[kind]
		if _, ok := reflect.TypeAssert[accountUser](reflect.New(typ)); !ok {
			continue
		}
		obj, err := r.Scheme.New(v1alpha1.GroupVersion.WithKind(kind + "List"))
		if err != nil {
			return err
		}
		list := obj.(client.ObjectList)
		if err := r.List(ctx, list, client.InNamespace(sa.Namespace)); err != nil {
			return err
		}
		items, err := apiMeta.ExtractList(list)
		if err != nil {
			return err
		}
		for _, item := range items {
			u := item.(accountUser)
			if ref := u.AccountUser(); ref != nil && ref.Name == sa.Name {
				return parked(v1alpha1.ReasonInUse, inUseRetry, "%s %q uses this account", kind, u.GetName())
			}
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
	if foreign(secret, sa) {
		return nil
	}
	if id := secret.Annotations[v1alpha1.TokenIDAnnotation]; id != "" {
		return p.RevokeToken(ctx, id)
	}
	return nil
}

// SetupWithManager registers the controller.
func (r *ServiceAccountReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaServiceAccount{}).Owns(&corev1.Secret{}).Complete(r)
}
