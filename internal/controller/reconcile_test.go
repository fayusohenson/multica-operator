package controller

import (
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
)

func TestWire(t *testing.T) {
	for in, want := range map[string]string{
		string(v1alpha1.ProjectStatusInProgress):     "in_progress",
		string(v1alpha1.AgentPermissionModePublicTo): "public_to",
		string(v1alpha1.MemberRoleAdmin):             "admin",
		string(v1alpha1.ProjectPriorityNone):         "none",
		"MultiURL":                                   "multi_url",
		"":                                           "",
	} {
		if got := wire(in); got != want {
			t.Errorf("wire(%q) = %q, want %q", in, got, want)
		}
	}
}
