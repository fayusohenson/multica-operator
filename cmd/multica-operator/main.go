// Command multica-operator runs the multica-operator.dev controllers.
package main

import (
	"flag"
	"os"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/controller"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
)

// Leader election uses Leases and records core/v1 Events.
// +kubebuilder:rbac:groups=coordination.k8s.io,resources=leases,verbs=get;list;watch;create;update;patch
// +kubebuilder:rbac:groups="",resources=events,verbs=create;patch

func main() {
	var metricsAddr, probeAddr, namespace string
	var leaderElect bool
	flag.StringVar(&metricsAddr, "metrics-bind-address", ":8080", "metrics address; 0 disables it")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "health probe address")
	flag.BoolVar(&leaderElect, "leader-elect", false, "enable leader election")
	flag.StringVar(&namespace, "namespace", "", "watch only this namespace")
	opts := zap.Options{}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()

	log := zap.New(zap.UseFlagOptions(&opts))
	ctrl.SetLogger(log)

	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(v1alpha1.AddToScheme(scheme))

	options := ctrl.Options{
		Scheme: scheme,
		// Read Secrets and ConfigMaps directly; cache only the Secrets the
		// operator writes.
		Client: client.Options{Cache: &client.CacheOptions{DisableFor: []client.Object{&corev1.Secret{}, &corev1.ConfigMap{}}}},
		Cache: cache.Options{ByObject: map[client.Object]cache.ByObject{
			&corev1.Secret{}: {Label: labels.SelectorFromSet(labels.Set{"app.kubernetes.io/managed-by": "multica-operator"})},
		}},
		Metrics:                metricsserver.Options{BindAddress: metricsAddr},
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         leaderElect,
		LeaderElectionID:       "multica-operator.dev",
	}
	if namespace != "" {
		options.Cache.DefaultNamespaces = map[string]cache.Config{namespace: {}}
	}
	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), options)
	if err != nil {
		log.Error(err, "unable to create manager")
		os.Exit(1)
	}

	for name, r := range map[string]interface{ SetupWithManager(ctrl.Manager) error }{
		"MulticaServer":         controller.NewServerReconciler(mgr),
		"MulticaWorkspace":      controller.NewWorkspaceReconciler(mgr),
		"MulticaToken":          controller.NewTokenReconciler(mgr),
		"MulticaAgent":          controller.NewAgentReconciler(mgr),
		"MulticaProject":        controller.NewProjectReconciler(mgr),
		"MulticaServiceAccount": controller.NewServiceAccountReconciler(mgr),
		"MulticaMember":         controller.NewMemberReconciler(mgr),
		"MulticaSkill":          controller.NewSkillReconciler(mgr),
		"MulticaSquad":          controller.NewSquadReconciler(mgr),
		"MulticaLabel":          controller.NewLabelReconciler(mgr),
		"MulticaIssueStatus":    controller.NewIssueStatusReconciler(mgr),
		"MulticaProperty":       controller.NewPropertyReconciler(mgr),
		"MulticaAutopilot":      controller.NewAutopilotReconciler(mgr),
		"MulticaIssueWorkflow":  controller.NewIssueWorkflowReconciler(mgr),
		"MulticaMCPServer":      controller.NewMCPServerReconciler(mgr),
		"MulticaQuickAction":    controller.NewQuickActionReconciler(mgr),
		"MulticaRuntime":        controller.NewRuntimeReconciler(mgr),
	} {
		if err := r.SetupWithManager(mgr); err != nil {
			log.Error(err, "unable to set up controller", "controller", name)
			os.Exit(1)
		}
	}
	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		log.Error(err, "unable to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		log.Error(err, "unable to set up ready check")
		os.Exit(1)
	}

	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		log.Error(err, "manager exited")
		os.Exit(1)
	}
}
