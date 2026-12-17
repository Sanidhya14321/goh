package runtime

import (
	"os"
	"sort"
	"strings"

	"github.com/Sanidhya14321/goh/internal/core"
)

// redactedOutput are the tools whose results are command output (or logs of
// it), redacted before the journal and the model see them.
var redactedOutput = map[string]bool{"shell": true, "job_start": true, "job_output": true, "job_stop": true, "read_artifact": true}

// secretEnvValues are values of this process's environment variables whose
// names mark them as secrets; long enough that masking them is unambiguous.
func secretEnvValues() []string {
	var out []string
	for _, kv := range os.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(name)
		if len(value) < 16 || strings.ContainsAny(value, " \t\n") {
			continue
		}
		for _, marker := range []string{"KEY", "TOKEN", "SECRET", "PASSWORD", "CREDENTIAL"} {
			if strings.Contains(upper, marker) {
				out = append(out, value)
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) }) // longest first
	return out
}

func redactOutput(text string) string {
	for _, v := range secretEnvValues() {
		text = strings.ReplaceAll(text, v, "[redacted]")
	}
	return core.RedactSecrets(text)
}
