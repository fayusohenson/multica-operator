package controller

import (
	"fmt"

	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	"github.com/fayusohenson/multica-operator/internal/provision"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// +kubebuilder:rbac:groups=events.k8s.io,resources=events,verbs=create;patch

// ClientOptions reads Secrets and ConfigMaps directly, since the cache holds
// only the Secrets the operator writes.
func ClientOptions() client.Options {
	return client.Options{Cache: &client.CacheOptions{DisableFor: []client.Object{&corev1.Secret{}, &corev1.ConfigMap{}}}}
}

// CacheOptions caches only the Secrets the operator writes, and only the
// namespace, if set.
func CacheOptions(namespace string) cache.Options {
	opts := cache.Options{ByObject: map[client.Object]cache.ByObject{
		&corev1.Secret{}: {Label: labels.SelectorFromSet(labels.Set{managedByLabel: managedByValue})},
	}}
	if namespace != "" {
		opts.DefaultNamespaces = map[string]cache.Config{namespace: {}}
	}
	return opts
}

// Setup registers every controller with mgr.
func Setup(mgr ctrl.Manager) error {
	base := apiReconciler{
		Client:    mgr.GetClient(),
		APIReader: mgr.GetAPIReader(),
		Scheme:    mgr.GetScheme(),
		NewClient: multicaapi.New,
		NewProvisioner: func(databaseURL string) provision.Provisioner {
			return provision.Postgres{URL: databaseURL}
		},
		Recorder: mgr.GetEventRecorder("multica-operator"),
	}
	for _, r := range []interface{ SetupWithManager(ctrl.Manager) error }{
		&ServerReconciler{base},
		&WorkspaceReconciler{base},
		&TokenReconciler{base},
		&AgentReconciler{base},
		&ProjectReconciler{base},
		&ServiceAccountReconciler{base},
		&MemberReconciler{base},
		&SkillReconciler{base},
		&SquadReconciler{base},
		&LabelReconciler{base},
		&IssueStatusReconciler{base},
		&PropertyReconciler{base},
		&AutopilotReconciler{base},
		&IssueWorkflowReconciler{base},
		&MCPServerReconciler{base},
		&QuickActionReconciler{base},
		&RuntimeReconciler{base},
	} {
		if err := r.SetupWithManager(mgr); err != nil {
			return fmt.Errorf("setting up %T: %w", r, err)
		}
	}
	return nil
}
