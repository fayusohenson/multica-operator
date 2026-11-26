// Package v1alpha1 contains the multica-operator.dev/v1alpha1 API.
// +kubebuilder:object:generate=true
// +groupName=multica-operator.dev
package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var (
	// GroupVersion is the API group and version.
	GroupVersion = schema.GroupVersion{Group: "multica-operator.dev", Version: "v1alpha1"}

	// SchemeBuilder registers the group's types.
	SchemeBuilder = runtime.NewSchemeBuilder(addKnownTypes)

	// AddToScheme adds the group's types to a Scheme.
	AddToScheme = SchemeBuilder.AddToScheme
)

func addKnownTypes(scheme *runtime.Scheme) error {
	scheme.AddKnownTypes(GroupVersion,
		&MulticaServer{}, &MulticaServerList{},
		&MulticaWorkspace{}, &MulticaWorkspaceList{},
		&MulticaToken{}, &MulticaTokenList{},
		&MulticaAgent{}, &MulticaAgentList{},
		&MulticaProject{}, &MulticaProjectList{},
		&MulticaServiceAccount{}, &MulticaServiceAccountList{},
		&MulticaMember{}, &MulticaMemberList{},
		&MulticaSkill{}, &MulticaSkillList{},
		&MulticaSquad{}, &MulticaSquadList{},
		&MulticaLabel{}, &MulticaLabelList{},
		&MulticaIssueStatus{}, &MulticaIssueStatusList{},
		&MulticaProperty{}, &MulticaPropertyList{},
		&MulticaAutopilot{}, &MulticaAutopilotList{},
		&MulticaIssueWorkflow{}, &MulticaIssueWorkflowList{},
		&MulticaMCPServer{}, &MulticaMCPServerList{},
		&MulticaQuickAction{}, &MulticaQuickActionList{},
		&MulticaRuntime{}, &MulticaRuntimeList{},
	)
	metav1.AddToGroupVersion(scheme, GroupVersion)
	return nil
}
