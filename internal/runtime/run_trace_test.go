package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
)

// Phase review P8-1: every record a run writes carries that run's id, model
// calls carry their latency and tool results their duration, so a journal
// can be grouped and timed per run without the live event stream.
func TestRunRecordsCarryRunIDAndTimings(t *testing.T) {
	a, root := testAgent(t)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o600)
	turn := 0
	a.Provider = modelFunc(func(context.Context, []core.Message, []core.Tool, func(string)) (core.Reply, error) {
		turn++
		r := answer()
		if turn == 1 {
			r = answer(toolCall("1", "read_file", map[string]any{"path": "a.txt"}))
		}
		r.Usage = &core.Usage{Prompt: 10, Completion: 2, Total: 12}
		return r, nil
	})
	for range 2 {
		turn = 0
		if status, err := a.Run(context.Background(), "read it"); status != "completed" {
			t.Fatal(status, err)
		}
	}
	runs := map[string]bool{}
	inRun, sawUsage, sawTool := false, false, false
	for _, r := range a.Store.Records() {
		switch r.Type {
		case "user":
			inRun = true
		case "run_finished":
			inRun = false
		}
		if inRun || r.Type == "run_finished" {
			if r.RunID == "" {
				t.Fatalf("%s record has no run_id", r.Type)
			}
			runs[r.RunID] = true
		}
		var d map[string]any
		json.Unmarshal(r.Data, &d)
		if r.Type == "usage" {
			_, sawUsage = d["latency_ms"]
		}
		if r.Type == "tool_result" {
			_, sawTool = d["duration_ms"]
		}
	}
	if len(runs) != 2 || !sawUsage || !sawTool {
		t.Fatalf("runs %v, usage latency %v, tool duration %v", runs, sawUsage, sawTool)
	}
}

// Phase review P8-4: with prices set, a run reports its cost even without a
// cost cap, per model call and in run_finished.
func TestRunCostWithoutACap(t *testing.T) {
	a, _ := testAgent(t)
	a.Config.Prices = map[string]core.ModelPrice{a.Config.Model: {Input: 1, Output: 10}}
	a.Provider = modelFunc(func(context.Context, []core.Message, []core.Tool, func(string)) (core.Reply, error) {
		r := answer()
		r.Usage = &core.Usage{Prompt: 1_000_000, Completion: 100_000, Total: 1_100_000}
		return r, nil
	})
	a.Run(context.Background(), "hi")
	var usageCost, runCost float64
	for _, r := range a.Store.Records() {
		var d map[string]any
		json.Unmarshal(r.Data, &d)
		if r.Type == "usage" {
			usageCost, _ = d["cost_usd"].(float64)
		}
		if r.Type == "run_finished" {
			runCost, _ = d["cost_usd"].(float64)
		}
	}
	if usageCost != 2 || runCost != 2 { // $1 input + $1 output
		t.Fatalf("usage %v run %v", usageCost, runCost)
	}
}

// Phase review P1-1: with an output schema, run_finished carries the final
// reply checked against it, or the reason it does not conform.
func TestRunOutputSchema(t *testing.T) {
	for reply, wantOK := range map[string]bool{`{"answer": 42}`: true, `the answer is 42`: false, `{"answer": "x"}`: false} {
		a, _ := testAgent(t)
		a.Config.OutputSchema = json.RawMessage(`{"type":"object","properties":{"answer":{"type":"integer"}},"required":["answer"],"additionalProperties":false}`)
		a.Provider = modelFunc(func(context.Context, []core.Message, []core.Tool, func(string)) (core.Reply, error) {
			return core.Reply{Message: core.Message{Role: "assistant", Content: reply}, Finish: "stop"}, nil
		})
		var finished map[string]any
		a.Emit = func(e core.Event) {
			if e.Type == "run_finished" {
				finished, _ = e.Data.(map[string]any)
			}
		}
		a.Run(context.Background(), "answer")
		_, hasOut := finished["structured_output"]
		_, hasErr := finished["output_error"]
		if hasOut != wantOK || hasErr == wantOK {
			t.Fatalf("%q: %v", reply, finished)
		}
	}
}
