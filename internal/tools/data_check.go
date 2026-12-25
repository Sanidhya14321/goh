package tools

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// dataProblem says why a data file cannot be read as what its name claims, or
// "". A file the model writes by hand or with a script often breaks this way
// (an unquoted value, a column left out), and whatever reads it next then
// loses all of it.
func dataProblem(name string, b []byte) string {
	base := strings.ToLower(path.Base(filepath.ToSlash(name)))
	switch path.Ext(base) {
	case ".json":
		if strings.HasPrefix(base, "tsconfig") || strings.HasPrefix(base, "jsconfig") {
			return "" // these allow comments
		}
		return jsonProblem(b, 1)
	case ".jsonl", ".ndjson":
		for i, line := range bytes.Split(b, []byte("\n")) {
			if len(bytes.TrimSpace(line)) == 0 {
				continue
			}
			if p := jsonProblem(line, i+1); p != "" {
				return p
			}
		}
	case ".csv":
		return columnProblem(b, ',')
	case ".tsv":
		return columnProblem(b, '\t')
	}
	return ""
}

func jsonProblem(b []byte, line int) string {
	if len(bytes.TrimSpace(b)) == 0 {
		return "not valid JSON: empty"
	}
	var v json.RawMessage
	err := json.Unmarshal(b, &v)
	if err == nil {
		return ""
	}
	at := len(b)
	if s := (*json.SyntaxError)(nil); errors.As(err, &s) {
		at = min(int(s.Offset), len(b))
	}
	n := bytes.Count(b[:at], []byte("\n"))
	return fmt.Sprintf("not valid JSON: line %d: %v: %s. Do not retype the file: write it with a short script and a JSON library.", line+n, err, quoteLine(b, n))
}

// quoteLine shows line n (from 0): models rewrite a file from a line number
// alone without seeing what is wrong with it.
func quoteLine(b []byte, n int) string {
	lines := bytes.Split(b, []byte("\n"))
	return strconv.Quote(strings.ToValidUTF8(string(lines[n][:min(len(lines[n]), 200)]), ""))
}

func columnProblem(b []byte, comma rune) string {
	r := csv.NewReader(bytes.NewReader(b))
	r.Comma, r.LazyQuotes, r.FieldsPerRecord = comma, true, -1
	var header []string
	for {
		row, err := r.Read()
		if err != nil {
			if err == io.EOF {
				return ""
			}
			return err.Error()
		}
		if header == nil {
			if header = row; len(header) == 1 {
				return "" // a plain list or text, not a table
			}
		}
		if len(row) != len(header) {
			line, _ := r.FieldPos(0)
			return fmt.Sprintf("line %d has %d values for %d columns: %s", line, len(row), len(header), alignRow(header, row))
		}
	}
}

// alignRow shows each value beside its column. Told only the two counts, a
// small model rewrote the same broken line until it was stopped: it could not
// tell which value was missing or split.
func alignRow(header, row []string) string {
	short := func(s string) string {
		if r := []rune(s); len(r) > 40 {
			return string(r[:40]) + "…"
		}
		return s
	}
	var parts []string
	for i := range max(len(header), len(row)) {
		if i == 30 {
			parts = append(parts, "…")
			break
		}
		if i >= len(row) {
			parts = append(parts, short(header[i])+"=MISSING")
		} else if i >= len(header) {
			parts = append(parts, fmt.Sprintf("EXTRA=%q", short(row[i])))
		} else {
			parts = append(parts, fmt.Sprintf("%s=%q", short(header[i]), short(row[i])))
		}
	}
	fix := "Find the first value that sits under the wrong column and add the value missing before it; an empty value still needs its comma."
	if len(row) > len(header) {
		fix = "Find the first value that sits under the wrong column: put double quotes around a value that contains a comma, or remove the extra comma."
	}
	return strings.Join(parts, ", ") + ". " + fix
}

// DataProblem checks one project file; see dataProblem.
func (e *Engine) DataProblem(name string) string {
	root, err := os.OpenRoot(e.root)
	if err != nil {
		return ""
	}
	defer root.Close()
	b, _, err := read(root, name)
	if err != nil {
		return ""
	}
	return dataProblem(name, b)
}

// DataProblems checks the data files changed since then, whatever changed
// them, as "path: problem".
func (e *Engine) DataProblems(since time.Time) []string {
	root, err := os.OpenRoot(e.root)
	if err != nil {
		return nil
	}
	defer root.Close()
	filter := newIgnoreFilter(root, ".")
	var out []string
	n := 0
	filter.walk(root, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return nil
		}
		if d.IsDir() && cacheDirs[d.Name()] || filter.skip(p, d) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if n++; n > fingerprintLimit || len(out) == 10 {
			return fs.SkipAll
		}
		if !d.Type().IsRegular() || e.denied(p) {
			return nil
		}
		switch strings.ToLower(path.Ext(p)) {
		case ".json", ".jsonl", ".ndjson", ".csv", ".tsv":
		default:
			return nil
		}
		if info, err := d.Info(); err != nil || info.ModTime().Before(since) {
			return nil
		}
		b, _, err := read(root, p)
		if err != nil {
			return nil
		}
		if problem := dataProblem(p, b); problem != "" {
			out = append(out, p+": "+problem)
		}
		return nil
	})
	return out
}
