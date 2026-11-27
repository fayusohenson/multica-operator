package controller

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/provision"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

// The label on every object the operator writes. The manager caches, and so
// watches, only the Secrets that carry it.
const (
	managedByLabel = "app.kubernetes.io/managed-by"
	managedByValue = "multica-operator"
)

// Annotations recording which user-declared annotation and label keys the
// operator manages on an object it writes.
const (
	managedAnnotationsAnnotation = "multica-operator.dev/managed-annotations"
	managedLabelsAnnotation      = "multica-operator.dev/managed-labels"
)

// foreign reports an existing object that owner does not control.
func foreign(obj, owner client.Object) bool {
	ref := metav1.GetControllerOf(obj)
	return obj.GetResourceVersion() != "" && (ref == nil || ref.UID != owner.GetUID())
}

// claim reads obj if it exists, reporting reason if owner does not control it.
func (r *apiReconciler) claim(ctx context.Context, owner, obj client.Object, reason string) error {
	if err := r.Get(ctx, client.ObjectKeyFromObject(obj), obj); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	if foreign(obj, owner) {
		return conflictError(owner, obj, reason)
	}
	return nil
}

// conflictError reports obj, which owner does not control, with reason.
func conflictError(owner, obj client.Object, reason string) error {
	return parked(reason, retryUnresolved, "%s %q already exists and is not owned by this %s", kindOf(obj), obj.GetName(), kindOf(owner))
}

func kindOf(obj client.Object) string { return reflect.TypeOf(obj).Elem().Name() }

// writeOwned creates or updates obj, owned by owner with template stamped
// on, as mutate sets it. An existing obj owner does not control is left
// alone and reported with reason.
func (r *apiReconciler) writeOwned(ctx context.Context, owner, obj client.Object, template *v1alpha1.MetadataTemplate, reason string, mutate func()) error {
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, obj, func() error {
		if foreign(obj, owner) {
			return conflictError(owner, obj, reason)
		}
		if err := r.own(owner, obj, template); err != nil {
			return err
		}
		mutate()
		return nil
	})
	return err
}

// mintSecret creates a non-expiring token named name for userID, and the
// Secret holding it under key, owned by owner. The token is revoked if the
// Secret cannot be created, as nothing else would hold it.
func (r *apiReconciler) mintSecret(ctx context.Context, owner client.Object, secret *corev1.Secret, template *v1alpha1.MetadataTemplate,
	key string, p provision.Provisioner, userID, name string,
) error {
	t, err := p.CreateToken(ctx, userID, name, 0)
	if err != nil {
		return err
	}
	secret.Annotations = map[string]string{v1alpha1.TokenIDAnnotation: t.ID}
	secret.Data = map[string][]byte{key: []byte(t.Value)}
	if err := r.own(owner, secret, template); err != nil {
		return errors.Join(err, p.RevokeToken(ctx, t.ID))
	}
	if err := r.Create(ctx, secret); err != nil {
		return errors.Join(err, p.RevokeToken(ctx, t.ID))
	}
	return nil
}

// own stamps template and the managed-by label on obj, and makes owner its
// controller.
func (r *apiReconciler) own(owner, obj client.Object, template *v1alpha1.MetadataTemplate) error {
	applyTemplate(obj, template)
	labels := obj.GetLabels()
	labels[managedByLabel] = managedByValue
	obj.SetLabels(labels)
	return controllerutil.SetControllerReference(owner, obj, r.Scheme)
}

// applyTemplate stamps t's annotations and labels on obj, removing keys it
// stamped before that t no longer declares; nil removes them all. Keys
// others wrote are left alone.
func applyTemplate(obj metav1.Object, t *v1alpha1.MetadataTemplate) {
	if t == nil {
		t = &v1alpha1.MetadataTemplate{}
	}
	annotations, labels := obj.GetAnnotations(), obj.GetLabels()
	if annotations == nil {
		annotations = map[string]string{}
	}
	if labels == nil {
		labels = map[string]string{}
	}
	previousLabels := annotations[managedLabelsAnnotation]
	mergeManaged(annotations, t.Annotations, annotations[managedAnnotationsAnnotation])
	recordManaged(annotations, managedAnnotationsAnnotation, t.Annotations)
	mergeManaged(labels, t.Labels, previousLabels)
	recordManaged(annotations, managedLabelsAnnotation, t.Labels)
	obj.SetAnnotations(annotations)
	obj.SetLabels(labels)
}

// mergeManaged copies desired into current after deleting the previously
// managed keys, a comma-separated record, that desired drops.
func mergeManaged(current, desired map[string]string, previous string) {
	for key := range strings.SplitSeq(previous, ",") {
		if _, ok := desired[key]; !ok {
			delete(current, key)
		}
	}
	maps.Copy(current, desired)
}

func recordManaged(annotations map[string]string, record string, desired map[string]string) {
	if len(desired) == 0 {
		delete(annotations, record)
		return
	}
	annotations[record] = strings.Join(slices.Sorted(maps.Keys(desired)), ",")
}
