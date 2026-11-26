package v1alpha1_test

import (
	"os"
	"testing"

	apiextensions "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	structuralschema "k8s.io/apiextensions-apiserver/pkg/apiserver/schema"
	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema/cel"
	"k8s.io/apimachinery/pkg/util/validation/field"
	celconfig "k8s.io/apiserver/pkg/apis/cel"
	"sigs.k8s.io/yaml"
)

// validator compiles the CEL rules of a generated CRD as the API server does.
func validator(t *testing.T, file string) (*cel.Validator, *structuralschema.Structural) {
	t.Helper()
	b, err := os.ReadFile("../../chart/templates/crds/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.Unmarshal(b, &crd); err != nil {
		t.Fatal(err)
	}
	var props apiextensions.JSONSchemaProps
	if err := apiextensionsv1.Convert_v1_JSONSchemaProps_To_apiextensions_JSONSchemaProps(crd.Spec.Versions[0].Schema.OpenAPIV3Schema, &props, nil); err != nil {
		t.Fatal(err)
	}
	s, err := structuralschema.NewStructural(&props)
	if err != nil {
		t.Fatal(err)
	}
	return cel.NewValidator(s, true, celconfig.PerCallLimit), s
}

func TestAgentEnvValueSentinel(t *testing.T) {
	v, s := validator(t, "multica-operator.dev_multicaagents.yaml")
	for value, valid := range map[string]bool{"****": false, "secret": true, "*****": true} {
		obj := map[string]any{
			"apiVersion": "multica-operator.dev/v1alpha1", "kind": "MulticaAgent",
			"metadata": map[string]any{"name": "reviewer"},
			"spec": map[string]any{
				"serverRef": map[string]any{"name": "multica"}, "workspaceRef": map[string]any{"name": "ops"},
				"name": "Reviewer", "runtimeID": "rt-1",
				"env": []any{map[string]any{"name": "TOKEN", "value": value}},
			},
		}
		errs, _ := v.Validate(t.Context(), field.NewPath("root"), s, obj, nil, celconfig.RuntimeCELCostBudget)
		if (len(errs) == 0) != valid {
			t.Errorf("value %q: errors %v, want valid %v", value, errs, valid)
		}
	}
}
