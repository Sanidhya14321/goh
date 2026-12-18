package runtime

import (
	"context"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
	"github.com/Sanidhya14321/goh/internal/testutil"
)

// Phase review P6-6: with model_roles.escalation set, the turns after the
// first failed configured check use that profile for the rest of the run;
// without it, nothing changes.
func TestEscalationRoleAfterAFailedCheck(t *testing.T) {
	testutil.RequireUnixShell(t)
	a, _ := testAgent(t)
	strong := "strong-model"
	endpoint := "http://127.0.0.1:9/v1/chat/completions" // never dialled: RoleModelFactory serves the role
	a.Config.Profiles = map[string]core.ModelProfile{"strong": {Model: &strong, Endpoint: &endpoint}}
	a.Config.ModelRoles = map[string]string{"escalation": "strong"}
	attempts := 1
	a.Config.Verify = &core.VerifyConfig{Command: "test -f done.txt", RepairAttempts: &attempts}
	a.Grants["create_file"] = true
	baseTurns, strongTurns := 0, 0
	a.Provider = modelFunc(func(context.Context, []core.Message, []core.Tool, func(string)) (core.Reply, error) {
		baseTurns++
		if baseTurns == 1 {
			return answer(toolCall("c", "create_file", map[string]any{"path": "wrong.txt", "content": "x"})), nil
		}
		return answer(), nil
	})
	a.RoleModelFactory = func(c core.Config, role string) Model {
		if role != "escalation" || c.Model != strong {
			t.Fatalf("role %s model %s", role, c.Model)
		}
		return modelFunc(func(context.Context, []core.Message, []core.Tool, func(string)) (core.Reply, error) {
			strongTurns++
			if strongTurns == 1 {
				return answer(toolCall("d", "create_file", map[string]any{"path": "done.txt", "content": "x"})), nil
			}
			return answer(), nil
		})
	}
	status, err := a.Run(context.Background(), "make done.txt")
	if status != "completed" || baseTurns != 2 || strongTurns != 2 {
		t.Fatalf("status %s %v base %d strong %d", status, err, baseTurns, strongTurns)
	}
	if lastOutcome(t, a) != OutcomeVerified {
		t.Fatal(lastOutcome(t, a))
	}
}

// A profile that cannot be built is recorded and skipped; the base model
// keeps the run and its repair attempt.
func TestBrokenEscalationProfileKeepsBaseModel(t *testing.T) {
	testutil.RequireUnixShell(t)
	a, _ := testAgent(t)
	strong := "strong-model"
	a.Config.Profiles = map[string]core.ModelProfile{"strong": {Model: &strong}} // no endpoint
	a.Config.ModelRoles = map[string]string{"escalation": "strong"}
	attempts := 1
	a.Config.Verify = &core.VerifyConfig{Command: "test -f done.txt", RepairAttempts: &attempts}
	a.Grants["create_file"] = true
	turns := 0
	a.Provider = modelFunc(func(context.Context, []core.Message, []core.Tool, func(string)) (core.Reply, error) {
		turns++
		switch turns {
		case 1:
			return answer(toolCall("c", "create_file", map[string]any{"path": "wrong.txt", "content": "x"})), nil
		case 2:
			return answer(toolCall("d", "create_file", map[string]any{"path": "done.txt", "content": "x"})), nil
		}
		return answer(), nil
	})
	if status, err := a.Run(context.Background(), "make done.txt"); status != "completed" || lastOutcome(t, a) != OutcomeVerified {
		t.Fatal(status, err, lastOutcome(t, a))
	}
}
