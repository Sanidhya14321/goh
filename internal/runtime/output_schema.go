package runtime

import "github.com/Sanidhya14321/goh/internal/structured"

// checkOutputSchema validates the run's final reply against the configured
// output schema and records the result in run_finished: structured_output
// when it conforms, output_error when it does not.
func (a *Agent) checkOutputSchema(d map[string]any) {
	reply := ""
	for i := len(a.History) - 1; i >= 0; i-- {
		if m := a.History[i]; m.Role == "assistant" && m.Content != "" {
			reply = m.Content
			break
		}
	}
	schema, err := structured.Compile(a.Config.OutputSchema)
	if err == nil {
		var v any
		if v, err = structured.Validate(schema, reply); err == nil {
			d["structured_output"] = v
			return
		}
	}
	d["output_error"] = err.Error()
}
