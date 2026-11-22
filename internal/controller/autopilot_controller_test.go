package controller

import (
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func autopilotObj(name string) *v1alpha1.MulticaAutopilot {
	return &v1alpha1.MulticaAutopilot{
		ObjectMeta: meta(name),
		Spec: v1alpha1.MulticaAutopilotSpec{
			ServerRef: serverRef(), WorkspaceRef: wsRef(), Title: "Nightly triage", Description: "Triage new issues.",
			Assignee:      v1alpha1.AutopilotAssignee{Agent: &v1alpha1.MulticaRef{Name: "lead"}},
			ExecutionMode: v1alpha1.AutopilotExecutionModeCreateIssue,
			Subscribers:   &[]v1alpha1.MulticaRef{{ID: "user-1"}},
			Triggers: &[]v1alpha1.AutopilotTrigger{
				{Name: "nightly", Schedule: &v1alpha1.ScheduleTrigger{Cron: "0 2 * * *"}},
				{Name: "github", Webhook: &v1alpha1.WebhookTrigger{
					Provider: v1alpha1.WebhookProviderGitHub, SecretName: "hook",
					SecretTemplate:   &v1alpha1.MetadataTemplate{Annotations: map[string]string{"mirror": "yes"}},
					SigningSecretRef: &v1alpha1.KeySelector{Name: "signing"},
					EventFilters:     []v1alpha1.WebhookEventFilter{{Event: "issues", Actions: []string{"opened"}}},
				}},
			},
		},
	}
}

func signing(value string) *corev1.Secret {
	return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "signing", Namespace: ns}, Data: map[string][]byte{"signingSecret": []byte(value)}}
}

func newAutopilotEnv(t *testing.T, obj *v1alpha1.MulticaAutopilot) *env {
	t.Helper()
	return newEnv(t, obj, readyAgent("lead", "agent-lead"), readyWorkspace(), signing("0123456789abcdef"))
}

func TestAutopilotCreatesTriggers(t *testing.T) {
	e := newAutopilotEnv(t, autopilotObj("triage"))
	r := &AutopilotReconciler{e.base()}
	e.mustReconcile(r, "triage")
	e.mustReconcile(r, "triage")

	var ap v1alpha1.MulticaAutopilot
	e.get("triage", &ap)
	wantReady(t, &ap, v1alpha1.ReasonReady)
	remote, triggers, secrets, _ := e.srv.Autopilot(ap.Status.AutopilotID)
	if remote.AssigneeID != "agent-lead" || remote.ExecutionMode != "create_issue" || remote.Status != "active" ||
		len(remote.Subscribers) != 1 || len(triggers) != 2 {
		t.Fatalf("remote %+v, triggers %+v", remote, triggers)
	}
	hook := triggers[1]
	if hook.Provider != "github" || len(hook.EventFilters) != 1 || secrets[hook.ID] != "0123456789abcdef" {
		t.Fatalf("webhook %+v", hook)
	}
	var secret corev1.Secret
	e.get("hook", &secret)
	if string(secret.Data["token"]) != hook.WebhookToken || string(secret.Data["path"]) != hook.WebhookPath || secret.Annotations["mirror"] != "yes" {
		t.Fatalf("secret %v", secret.Data)
	}
	if n := e.count("PATCH", "/api/autopilots"); n != 0 {
		t.Fatalf("%d updates without drift", n)
	}
	if n := e.count("PUT", "/api/autopilots"); n != 1 {
		t.Fatalf("%d signing secret writes, want 1", n)
	}

	// Disabling one trigger and dropping the other.
	ap.Spec.Triggers = &[]v1alpha1.AutopilotTrigger{{Name: "nightly", Enabled: new(false), Schedule: &v1alpha1.ScheduleTrigger{Cron: "0 3 * * *"}}}
	e.update(&ap)
	e.mustReconcile(r, "triage")
	if _, triggers, _, _ = e.srv.Autopilot(ap.Status.AutopilotID); len(triggers) != 1 || triggers[0].Enabled || triggers[0].CronExpression != "0 3 * * *" {
		t.Fatalf("triggers %+v", triggers)
	}
}

func TestAutopilotPausedByServerIsNotResumed(t *testing.T) {
	e := newAutopilotEnv(t, autopilotObj("triage"))
	r := &AutopilotReconciler{e.base()}
	e.mustReconcile(r, "triage")
	var ap v1alpha1.MulticaAutopilot
	e.get("triage", &ap)

	e.srv.PauseAutopilot(ap.Status.AutopilotID, "agent_runtime_required")
	e.mustReconcile(r, "triage")
	e.get("triage", &ap)
	wantReady(t, &ap, v1alpha1.ReasonPausedByServer)
	if remote, _, _, _ := e.srv.Autopilot(ap.Status.AutopilotID); remote.Status != "paused" {
		t.Fatal("server pause was undone")
	}

	ap.Spec.Paused = true
	e.update(&ap)
	e.mustReconcile(r, "triage")
	e.get("triage", &ap)
	wantReady(t, &ap, v1alpha1.ReasonReady)
}

func TestAutopilotArchivedOnDelete(t *testing.T) {
	obj := autopilotObj("triage")
	obj.Spec.DeletionPolicy = v1alpha1.DeletionPolicyArchive
	e := newAutopilotEnv(t, obj)
	r := &AutopilotReconciler{e.base()}
	e.mustReconcile(r, "triage")
	var ap v1alpha1.MulticaAutopilot
	e.get("triage", &ap)
	e.delete(&ap)
	e.mustReconcile(r, "triage")
	if remote, _, _, _ := e.srv.Autopilot(ap.Status.AutopilotID); remote.Status != "archived" {
		t.Fatalf("status %q", remote.Status)
	}
}

func TestAutopilotWebhookSecretConflict(t *testing.T) {
	e := newEnv(t, autopilotObj("triage"), readyAgent("lead", "agent-lead"), readyWorkspace(), signing("0123456789abcdef"),
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "hook", Namespace: ns}})
	e.mustReconcile(&AutopilotReconciler{e.base()}, "triage")
	var ap v1alpha1.MulticaAutopilot
	e.get("triage", &ap)
	wantReady(t, &ap, v1alpha1.ReasonSecretConflict)
}
