package core

import "testing"

func TestDefaultOutputBudgetFollowsRoute(t *testing.T) {
	claude := `"protocol":"anthropic_messages","base_url":"https://api.anthropic.com/v1","model":"claude-haiku-5-5"`
	for _, tc := range []struct {
		raw  string
		want int
	}{
		{`{` + claude + `,"context_window":1000000}`, 16000},
		{`{` + claude + `,"context_window":1000000,"output_budget":4096}`, 4096},
		{`{` + claude + `,"context_window":12000}`, 4096},
		{`{"base_url":"https://api.openai.com/v1","model":"m","context_window":400000}`, 16000},
		{`{"base_url":"https://api.groq.com/openai/v1","model":"m","context_window":128000}`, 4096},
	} {
		c, err := DecodeConfig(tc.raw)
		if err != nil || c.OutputBudget != tc.want {
			t.Errorf("%s: budget %d, want %d (%v)", tc.raw, c.OutputBudget, tc.want, err)
		}
	}
	// A profile on another route takes that route's default, both ways.
	c, err := DecodeConfig(`{` + claude + `,"context_window":1000000,"profiles":{"groq":{"protocol":"chat_completions","base_url":"https://api.groq.com/openai/v1","model":"m","context_window":128000}}}`)
	if err != nil {
		t.Fatal(err)
	}
	c.overlayProfile(c.Profiles["groq"])
	if c.OutputBudget != 4096 {
		t.Fatalf("Claude's default leaked to another provider: %d", c.OutputBudget)
	}
}
