package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
	"github.com/Sanidhya14321/goh/internal/testutil"
)

// Phase review S4: command output is redacted before the journal and the
// model see it, both credential-shaped text and the exact values of secret
// environment variables; file reads stay exact so edits cannot lose a key.
func TestCommandOutputIsRedactedBeforeJournal(t *testing.T) {
	testutil.RequireUnixShell(t)
	secret := "q9Zx7Lk2Vb8Nm4Rt6Yp1Wd3"
	t.Setenv("DEPLOY_TOKEN", secret)
	a, _ := testAgent(t)
	a.Grants["shell"] = true
	key := "sk-ant-" + strings.Repeat("A1b2", 8)
	var seen string
	turn := 0
	a.Provider = modelFunc(func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
		if turn++; turn == 1 {
			return answer(toolCall("1", "shell", map[string]any{"command": "echo " + key + " " + secret})), nil
		}
		seen = h[len(h)-1].Content
		return answer(), nil
	})
	a.Run(context.Background(), "run it")
	journal := ""
	for _, r := range a.Store.Records() {
		if r.Type == "tool_result" { // the call's own arguments are the model's text
			journal += string(r.Data)
		}
	}
	for _, leak := range []string{key, secret} {
		if strings.Contains(seen, leak) || strings.Contains(journal, leak) {
			t.Fatalf("%s leaked: model saw %q, journal %q", leak, seen, journal)
		}
	}
	if !strings.Contains(seen, "[redacted]") {
		t.Fatalf("nothing redacted: %q", seen)
	}
}
