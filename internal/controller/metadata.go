package controller

import (
	"maps"
	"slices"
	"strings"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Annotations recording which user-declared annotation and label keys the
// operator manages on an object it writes.
const (
	managedAnnotationsAnnotation = "multica-operator.dev/managed-annotations"
	managedLabelsAnnotation      = "multica-operator.dev/managed-labels"
)

// applyTemplate stamps t on meta; nil removes what was stamped before.
func applyTemplate(meta *metav1.ObjectMeta, t *v1alpha1.MetadataTemplate) {
	if t == nil {
		t = &v1alpha1.MetadataTemplate{}
	}
	applyManagedMetadata(meta, t.Annotations, t.Labels)
}

// applyManagedMetadata stamps the declared annotations and labels on meta,
// removing keys it stamped before that are no longer declared. Keys others
// wrote are left alone.
func applyManagedMetadata(meta *metav1.ObjectMeta, annotations, labels map[string]string) {
	if meta.Annotations == nil {
		meta.Annotations = map[string]string{}
	}
	if meta.Labels == nil {
		meta.Labels = map[string]string{}
	}
	previousLabels := meta.Annotations[managedLabelsAnnotation]
	mergeManaged(meta.Annotations, annotations, meta.Annotations[managedAnnotationsAnnotation])
	recordManaged(meta.Annotations, managedAnnotationsAnnotation, annotations)
	mergeManaged(meta.Labels, labels, previousLabels)
	recordManaged(meta.Annotations, managedLabelsAnnotation, labels)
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
