// Package tools implements bounded project operations. Permissions are enforced by
// the caller before Execute; Prepare is a side-effect-free admission check.
package tools

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Sanidhya14321/goh/internal/platform"
	"github.com/Sanidhya14321/goh/internal/sandbox"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

const MaxFile = 4 << 20
const MaxInline = 64 << 10
const maxFiles = 10000

type Definition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"parameters"`
}
type Result struct {
	Content string `json:"content"`
	Error   bool   `json:"error,omitempty"`
	// Budget is a run-budget note the runtime adds to the newest result of
	// a batch (see runtime/budget.go); tools never set it.
	Budget string `json:"budget,omitempty"`
}
type Engine struct {
	root, artifacts string
	// AllowGeneratedEdits is set from user configuration before the engine is used.
	AllowGeneratedEdits bool
	// LineEdits lets edit_file replace a numbered line range (start_line,
	// end_line) instead of matching old_text. Off unless configured, for A/B
	// comparison; the whole-file expected_sha256 guard still applies.
	LineEdits bool
	// KeepJobs leaves background jobs running after GoHarness exits (goh run
	// --keep-jobs, for a task that asks for a service left running). Their
	// output then goes to a log file in the session artifacts, so a job that
	// writes after GoHarness is gone does not die on a closed pipe.
	KeepJobs bool
	// RelatedExpansion (the retrieval-expansion experiment) makes repo_map
	// add, for query matches, the files that reference those symbols.
	RelatedExpansion bool
	// RankedMap (the ranked-map experiment) orders repo_map's files by
	// PageRank over who-references-whose-definitions, so its caps and limit
	// drop the least-referenced code first.
	RankedMap bool
	refMu     sync.Mutex
	refCache  map[string]refEntry
	// DenyPath reports project-relative paths (slash-separated) that the
	// user's file_rules deny. Denied files are not read, searched, listed or
	// mapped, as well as not edited. fold asks for a comparison that ignores
	// case and Unicode normalization, set when the project's filesystem
	// treats such spellings as one file.
	DenyPath func(rel string, fold bool) bool
	// StateDirs are absolute folders holding GoHarness's own state (session
	// storage); Fingerprint ignores them when they sit inside the project.
	StateDirs []string
	// Sandbox, when set, confines shell commands and background jobs.
	Sandbox  *sandbox.Policy
	mapMu    sync.Mutex
	mapCache map[string]mapCacheEntry
	mapOrder []string
	jobs     *jobTable // shared with an engine that takes over (ShareJobs)
	// seen is the hash of each file as this engine last read or wrote it, for
	// an edit that gives no expected_sha256.
	seenMu sync.Mutex
	seen   map[string]string
}
type args struct {
	Path     string `json:"path,omitempty"`
	Pattern  string `json:"pattern,omitempty"`
	Include  string `json:"include,omitempty"`
	Content  string `json:"content,omitempty"`
	Expected string `json:"expected_sha256,omitempty"`
	Old      string `json:"old_text,omitempty"`
	New      string `json:"new_text,omitempty"`
	All      bool   `json:"replace_all,omitempty"`
	Start    int    `json:"start_line,omitempty"`
	End      int    `json:"end_line,omitempty"`
	Limit    int    `json:"limit,omitempty"`
	Command  string `json:"command,omitempty"`
	Cwd      string `json:"cwd,omitempty"`
	Timeout  int    `json:"timeout_seconds,omitempty"`
}

func New(root, artifactDir string) (*Engine, error) {
	p, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	p, err = filepath.EvalSymlinks(p)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, errors.New("project must be a directory")
	}
	if artifactDir == "" {
		artifactDir = filepath.Join(os.TempDir(), "harness-output")
	}
	artifactDir, err = filepath.Abs(artifactDir)
	if err != nil {
		return nil, err
	}
	return &Engine{root: p, artifacts: artifactDir, jobs: &jobTable{}}, nil
}
func Definitions() []Definition { return (*Engine)(nil).Definitions() }
func (e *Engine) Definitions() []Definition {
	defs := baseDefinitions()
	if e != nil && e.LineEdits {
		for i, d := range defs {
			if d.Name != "edit_file" {
				continue
			}
			props := map[string]any{}
			for k, v := range d.Schema["properties"].(map[string]any) {
				props[k] = v
			}
			props["start_line"] = map[string]any{"type": "integer", "minimum": 1}
			props["end_line"] = map[string]any{"type": "integer", "minimum": 1}
			defs[i].Schema = map[string]any{"type": "object", "properties": props,
				"required": []string{"path", "new_text"}, "additionalProperties": false}
			defs[i].Description = "Edit a file you have read; refused if it changed since (expected_sha256 is optional). Either replace exact old_text (one occurrence unless replace_all), or replace lines start_line..end_line inclusive, numbered as read_file shows them, with new_text (empty new_text deletes the lines). With both, old_text must equal those lines."
		}
	}
	if e != nil && e.KeepJobs {
		for i, d := range defs {
			if d.Name == "job_start" {
				defs[i].Description = strings.Replace(d.Description, "Jobs stop when GoHarness exits", "Jobs keep running after GoHarness exits, for a server or service the task needs left running; stop the others with job_stop", 1)
			}
		}
	}
	if e != nil && e.Sandbox != nil {
		for i, d := range defs {
			if d.Name == "shell" || d.Name == "job_start" {
				defs[i].Description = strings.Replace(d.Description, "This is not sandboxed.", "Runs inside the configured OS sandbox: writes outside the project and temporary folders fail, and network access may be blocked.", 1)
			}
		}
	}
	return defs
}

// widestDefinitions indexes the tool schemas once; decode runs several
// times per tool call and the definitions never change.
var widestDefinitions = sync.OnceValue(func() map[string]*Definition {
	m := map[string]*Definition{}
	for _, d := range (&Engine{LineEdits: true}).Definitions() {
		v := d
		m[d.Name] = &v
	}
	return m
})

func baseDefinitions() []Definition {
	s := func(properties map[string]any, required ...string) map[string]any {
		if required == nil {
			required = []string{}
		}
		return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
	}
	str := func() map[string]any { return map[string]any{"type": "string"} }
	number := func(min, max int) map[string]any {
		return map[string]any{"type": "integer", "minimum": min, "maximum": max}
	}
	path := func() map[string]any { return map[string]any{"path": str()} }
	read := path()
	read["start_line"] = number(1, MaxFile)
	read["end_line"] = number(1, MaxFile)
	search := path()
	search["pattern"] = str()
	search["limit"] = number(1, 1000)
	list := path()
	list["limit"] = number(1, maxFiles)
	write := path()
	write["content"] = str()
	write["expected_sha256"] = str()
	edit := path()
	edit["old_text"] = str()
	edit["new_text"] = str()
	edit["expected_sha256"] = str()
	edit["replace_all"] = map[string]any{"type": "boolean"}
	return append([]Definition{
		{"repo_map", "List declarations (functions, types, methods) without bodies, with line numbers. Exact for Go; pattern-based for Python, JS/TS, Rust, Java/Kotlin/C#/Scala, C/C++ and Ruby. Filter by path or query; up to 500 symbols.", s(map[string]any{"path": str(), "query": str(), "limit": number(1, 500)})},
		{"read_artifact", "Read a retained artifact (long command output or fetched page) by artifact_id: a byte range (offset or tail, up to 8192 bytes) or the lines matching pattern.", s(map[string]any{"id": str(), "offset": map[string]any{"type": "integer", "minimum": 0}, "limit": number(1, 8192), "tail": map[string]any{"type": "boolean"}, "encoding": map[string]any{"type": "string", "enum": []string{"text", "base64"}}, "pattern": map[string]any{"type": "string", "description": "RE2 regex: list matching lines with their byte offsets instead of a byte range"}}, "id")},
		{"list_files", "List project files (skips .git, node_modules and symlinks).", s(list)},
		{"read_file", "Read a text file (optionally a line range). Read a file before you edit it.", s(read, "path")},
		{"grep", "Search project files with a Go regular expression, optionally under path and filtered by an include glob. Returns up to 100 lines as path:line: text.", s(map[string]any{"pattern": str(), "path": str(), "include": str()}, "pattern")},
		{"search", "Search project text with a Go regular expression; return bounded matching lines.", s(search, "pattern")},
		{"glob", "Find files by glob pattern (*, ?, [..], **, {a,b}), optionally under path. Returns up to 100 sorted paths.", s(map[string]any{"pattern": str(), "path": str()}, "pattern")},
		{"apply_patch", "Apply a multi-file patch with Add/Update/Delete/Move file headers. expected_sha256 maps each existing file it changes to its sha256 from read_file. Each file is written atomically; the patch as a whole is not.", s(map[string]any{"patchText": str(), "patch": map[string]any{"type": "string", "description": "Same as patchText (for models trained on that name); give exactly one of them."}, "expected_sha256": map[string]any{"type": "object", "additionalProperties": str()}})},
		{"create_file", "Create a new UTF-8 file; fail if it exists. Parent directory must exist.", s(map[string]any{"path": str(), "content": str()}, "path", "content")},
		{"write_file", "Create a file, or replace all of an existing one you have read; to change part of a file use edit_file. Refused if the file changed since; expected_sha256 is optional.", s(write, "path", "content")},
		{"edit_file", "Replace exact old_text with new_text in a file you have read; one occurrence unless replace_all. Refused if the file changed since; expected_sha256 is optional.", s(edit, "path", "old_text", "new_text")},
		{"shell", "Run a shell command in the project. This is not sandboxed.", s(map[string]any{"command": str(), "cwd": str(), "timeout_seconds": number(1, 600)}, "command")},
	}, jobDefinitions(s, str, number)...)
}
func decode(name string, raw json.RawMessage) (args, error) {
	var a args
	if len(raw) > 1<<20 {
		return a, errors.New("arguments exceed 1MiB")
	}
	// Use each tool's exact property list even when callers bypass JSON Schema.
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return a, errors.New("arguments must be a JSON object")
	}
	// Decode against the widest schema; edit_file rejects a line range
	// itself when line edits are not enabled.
	def := widestDefinitions()[name]
	if def == nil {
		return a, fmt.Errorf("unknown tool %q", name)
	}
	props := def.Schema["properties"].(map[string]any)
	for k, v := range obj {
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return a, fmt.Errorf("null argument %q", k)
		}
		if _, ok := props[k]; !ok {
			return a, fmt.Errorf("unknown argument %q", k)
		}
	}
	for _, k := range def.Schema["required"].([]string) {
		if _, ok := obj[k]; !ok {
			return a, fmt.Errorf("missing argument %q", k)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		return a, err
	}
	for _, k := range []string{"start_line", "end_line", "limit", "timeout_seconds"} {
		if rawNumber, ok := obj[k]; ok {
			var n int
			if err := json.Unmarshal(rawNumber, &n); err != nil || n < 1 {
				return a, fmt.Errorf("%s must be a positive integer", k)
			}
		}
	}
	if a.Start > MaxFile || a.End > MaxFile {
		return a, errors.New("line number exceeds file limit")
	}
	if name == "shell" {
		if strings.TrimSpace(a.Command) == "" {
			return a, errors.New("command is empty")
		}
		if a.Timeout == 0 {
			a.Timeout = 120
		}
		if a.Timeout < 1 || a.Timeout > 600 {
			return a, errors.New("timeout_seconds must be 1..600")
		}
		if a.Timeout < minPackageTimeout && runsPackageManager(a.Command) {
			a.Timeout = minPackageTimeout
		}
	}
	if a.Start < 0 || a.End < 0 || a.Limit < 0 || a.Limit > maxFiles {
		return a, errors.New("invalid line or result limit")
	}
	if name == "search" && a.Limit > 1000 {
		return a, errors.New("search limit exceeds 1000")
	}
	if a.End > 0 && a.Start > a.End {
		return a, errors.New("end_line precedes start_line")
	}
	return a, nil
}

// clean is the package clean for a path given to this engine: an absolute
// path inside the project is taken as its project-relative form (benchmark
// and user prompts name files as /app/x.py; refusing them cost a request).
func (e *Engine) clean(path string, allowRoot bool) (string, error) {
	return cleanIn(e.root, path, allowRoot)
}

// cleanIn is clean with absolute paths inside root made relative to it.
func cleanIn(root, path string, allowRoot bool) (string, error) {
	if root != "" && filepath.IsAbs(path) {
		rel, err := projectRelative(root, path)
		if err != nil {
			return "", err
		}
		path = rel
	}
	return clean(path, allowRoot)
}

// projectRelative maps an absolute path inside root (absolute, symlinks
// resolved) to a relative one. The path's longest existing ancestor is
// resolved too, so /tmp/p/a.go matches a root under /private/tmp.
func projectRelative(root, path string) (string, error) {
	path = filepath.Clean(path)
	inside := func(p string) (string, bool) {
		rel, err := filepath.Rel(root, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
			return "", false
		}
		return rel, true
	}
	if rel, ok := inside(path); ok {
		return rel, nil
	}
	existing, rest := path, ""
	for {
		if resolved, err := filepath.EvalSymlinks(existing); err == nil {
			if rel, ok := inside(filepath.Join(resolved, rest)); ok {
				return rel, nil
			}
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		rest = filepath.Join(filepath.Base(existing), rest)
		existing = parent
	}
	return "", fmt.Errorf("%s is outside the project (%s); file tools work only inside it", path, root)
}

func clean(path string, allowRoot bool) (string, error) {
	if path == "" {
		if allowRoot {
			return ".", nil
		}
		return "", errors.New("path is required")
	}
	if filepath.IsAbs(path) {
		return "", errors.New("absolute paths are forbidden")
	}
	p := filepath.Clean(path)
	if p == ".." || strings.HasPrefix(p, ".."+string(os.PathSeparator)) {
		return "", errors.New("path escapes project")
	}
	if p == "." && !allowRoot {
		return "", errors.New("file path required")
	}
	return p, nil
}
func checked(r *os.Root, path string, allowMissing bool) error {
	parts := strings.Split(filepath.Clean(path), string(os.PathSeparator))
	p := ""
	for i, c := range parts {
		p = filepath.Join(p, c)
		st, err := r.Lstat(p)
		if err != nil {
			if allowMissing && i == len(parts)-1 && os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return errors.New("symlink paths are unsupported")
		}
		if i < len(parts)-1 && !st.IsDir() {
			return errors.New("parent is not a directory")
		}
	}
	return nil
}
func read(r *os.Root, p string) ([]byte, fs.FileMode, error) {
	if err := checked(r, p, false); err != nil {
		return nil, 0, err
	}
	lst, err := r.Lstat(p)
	if err != nil {
		return nil, 0, err
	}
	if !lst.Mode().IsRegular() {
		return nil, 0, errors.New("only regular files supported")
	}
	return readOpen(r, p, 0)
}

// readWalked reads a file a project walk just listed. The walk followed no
// symlinks, so the per-component check in read (one lookup per folder of
// the path, each resolved from the root again: most of a grep's time) is
// skipped; a file swapped for a symlink since is refused, and the root
// still keeps every open inside the project.
func readWalked(r *os.Root, p string) ([]byte, fs.FileMode, error) {
	return readOpen(r, p, platform.NoFollow)
}

// lineMatch is one matching line of a scanned file.
type lineMatch struct {
	line int
	text string
}

// fileScan is one file's matches, ready once done is closed.
type fileScan struct {
	found []lineMatch
	ok    bool // false when the file could not be read as text
	done  chan struct{}
}

// fileScanner reads and matches files on a few goroutines, each taking a run
// of files from one folder.
type fileScanner struct {
	ctx    context.Context
	files  []fileScan
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func scanFiles(ctx context.Context, r *os.Root, paths []string, re *regexp.Regexp, limit int) *fileScanner {
	ctx, cancel := context.WithCancel(ctx)
	s := &fileScanner{ctx: ctx, files: make([]fileScan, len(paths)), cancel: cancel}
	for i := range s.files {
		s.files[i].done = make(chan struct{})
	}
	type span struct{ from, to int }
	spans := make(chan span, 64)
	go func() {
		defer close(spans)
		for from := 0; from < len(paths); {
			to, dir := from+1, path.Dir(paths[from])
			for to < len(paths) && to-from < 32 && path.Dir(paths[to]) == dir {
				to++
			}
			select {
			case spans <- span{from, to}:
			case <-ctx.Done():
				return
			}
			from = to
		}
	}()
	workers := min(max(runtime.GOMAXPROCS(0), 1), 8)
	for range workers {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			folders := &walkedFolders{root: r}
			defer folders.close()
			for sp := range spans {
				for i := sp.from; i < sp.to; i++ {
					f := &s.files[i]
					if ctx.Err() == nil {
						if b, _, err := folders.read(paths[i]); err == nil {
							f.ok = true
							n := 0
							for l := range strings.SplitSeq(string(b), "\n") {
								n++
								if re.MatchString(l) {
									f.found = append(f.found, lineMatch{n, l})
									if len(f.found) >= limit+1 {
										break // the loop takes at most limit
									}
								}
							}
						}
					}
					close(f.done)
				}
			}
		}()
	}
	return s
}

// result waits for file i; err is set when the caller's context ended.
func (s *fileScanner) result(i int) ([]lineMatch, bool, error) {
	select {
	case <-s.files[i].done:
		if !s.files[i].ok {
			if err := s.ctx.Err(); err != nil {
				return nil, false, err
			}
		}
		return s.files[i].found, s.files[i].ok, nil
	case <-s.ctx.Done():
		return nil, false, s.ctx.Err()
	}
}

// stop ends the scan and waits for its workers.
func (s *fileScanner) stop() {
	s.cancel()
	s.wg.Wait()
}

// walkedFolders reads walked files in listing order, keeping the current
// file's folder open so each file is one open from it.
type walkedFolders struct {
	root *os.Root
	dir  string
	open *os.Root
}

func (w *walkedFolders) read(p string) ([]byte, fs.FileMode, error) {
	dir, base := path.Split(p)
	if dir == "" {
		return readWalked(w.root, p)
	}
	if dir != w.dir || w.open == nil {
		w.close()
		sub, err := w.root.OpenRoot(dir)
		if err != nil {
			return nil, 0, err
		}
		w.dir, w.open = dir, sub
	}
	return readWalked(w.open, base)
}

func (w *walkedFolders) close() {
	if w.open != nil {
		w.open.Close()
		w.open, w.dir = nil, ""
	}
}

func readOpen(r *os.Root, p string, flags int) ([]byte, fs.FileMode, error) {
	f, err := r.OpenFile(p, os.O_RDONLY|platform.NonBlock|flags, 0)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	if !st.Mode().IsRegular() {
		return nil, 0, errors.New("only regular files supported")
	}
	if st.Size() > MaxFile {
		return nil, 0, errors.New("file exceeds 4MiB")
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err != nil {
		return nil, 0, err
	}
	if len(b) > MaxFile {
		return nil, 0, errors.New("file exceeds 4MiB")
	}
	if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil, 0, errors.New("file is not UTF-8 text")
	}
	return b, st.Mode().Perm(), nil
}
func hash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func (e *Engine) remember(path string, b []byte) {
	e.seenMu.Lock()
	defer e.seenMu.Unlock()
	if e.seen == nil {
		e.seen = map[string]string{}
	}
	e.seen[path] = hash(b)
}

func (e *Engine) lastSeen(path string) string {
	if e == nil {
		return ""
	}
	e.seenMu.Lock()
	defer e.seenMu.Unlock()
	return e.seen[path]
}

func contentCheck(s string) error {
	if len(s) > MaxFile {
		return errors.New("file exceeds 4MiB")
	}
	if !utf8.ValidString(s) || strings.IndexByte(s, 0) >= 0 {
		return errors.New("content must be UTF-8 text without NUL")
	}
	return nil
}
func (e *Engine) mutation(r *os.Root, name string, a args) (before, after []byte, mode fs.FileMode, create bool, err error) {
	if err = contentCheck(a.Content); err != nil {
		return
	}
	if err = contentCheck(a.New); err != nil {
		return
	}
	if err = checked(r, a.Path, true); err != nil {
		return
	}
	_, statErr := r.Lstat(a.Path)
	missing := os.IsNotExist(statErr)
	if name == "create_file" || a.Expected == "" && name == "write_file" && missing {
		if !missing {
			err = errors.New("destination already exists or cannot be inspected")
			return
		}
		create = true
		after = []byte(a.Content)
		mode = 0644
		return
	}
	before, mode, err = read(r, a.Path)
	if err != nil {
		return
	}
	if err = e.protectGenerated(a.Path, before); err != nil {
		return
	}
	if a.Expected == "" {
		if a.Expected = e.lastSeen(a.Path); a.Expected == "" {
			err = fmt.Errorf("%s exists and was not read in this session: call read_file on it first, then repeat this call", a.Path)
			return
		}
	}
	if hash(before) != a.Expected {
		err = errors.New("stale file: expected_sha256 does not match the file now; read_file it again, then repeat this call without expected_sha256")
		return
	}
	if name == "edit_file" && (a.Start > 0 || a.End > 0) {
		after, err = lineEdit(before, a, e != nil && e.LineEdits)
		return
	}
	if name == "edit_file" {
		if a.Old == "" {
			err = errors.New("old_text must not be empty")
			return
		}
		n := bytes.Count(before, []byte(a.Old))
		if n == 0 && !a.All {
			// Exact text not found: accept a whitespace-tolerant match only
			// when it is unique (ambiguity is refused, never guessed).
			if replaced, ok, why := flexibleReplace(string(before), a.Old, a.New); ok {
				after = []byte(replaced)
				if len(after) > MaxFile {
					err = errors.New("result exceeds 4MiB")
				}
				return
			} else {
				err = errors.New(why)
				return
			}
		}
		if n == 0 || n > 1 && !a.All {
			err = fmt.Errorf("old_text has %d matches; expected exactly one (add surrounding lines to make it unique, or set replace_all)%s", n, matchLines(string(before), a.Old))
			return
		}
		count := 1
		if a.All {
			count = -1
		}
		replaced := 1
		if a.All {
			replaced = n
		}
		// Check the result's size before building it: replace_all of a short
		// text with a long one can expand a file far past the limit.
		if growth := len(a.New) - len(a.Old); growth > 0 && replaced > (MaxFile-len(before))/growth {
			err = errors.New("result exceeds 4MiB")
			return
		}
		after = bytes.Replace(before, []byte(a.Old), []byte(a.New), count)
	} else {
		after = []byte(a.Content)
	}
	if len(after) > MaxFile {
		err = errors.New("result exceeds 4MiB")
	}
	return
}
func (e *Engine) Prepare(name string, raw json.RawMessage) (string, bool, error) {
	if isJobTool(name) {
		return e.prepareJob(name, raw)
	}
	if name == "read_artifact" {
		return e.prepareArtifact(raw)
	}
	if name == "repo_map" {
		return e.prepareRepoMap(raw)
	}
	if name == "apply_patch" {
		return e.preparePatch(raw)
	}
	a, err := decode(name, raw)
	if err != nil {
		return "", false, err
	}
	side := name == "shell" || fileMutation(name)
	r, err := os.OpenRoot(e.root)
	if err != nil {
		return "", side, err
	}
	defer r.Close()
	if name == "shell" {
		a.Cwd, err = e.clean(a.Cwd, true)
		if err == nil {
			err = checked(r, a.Cwd, false)
		}
		if err != nil {
			return "", side, err
		}
		st, err := r.Stat(a.Cwd)
		if err != nil || !st.IsDir() {
			return "", side, errors.New("cwd must be a project directory")
		}
		return fmt.Sprintf("Command: %s\nDirectory: %s\nTimeout: %ds", a.Command, filepath.Join(e.root, a.Cwd), a.Timeout), true, nil
	}
	a.Path, err = e.clean(a.Path, name == "list_files" || name == "search" || name == "grep" || name == "glob")
	if err != nil {
		return "", side, err
	}
	if side {
		before, after, _, create, err := e.mutation(r, name, a)
		if err != nil {
			return "", true, err
		}
		return diffPreview(filepath.Join(e.root, a.Path), before, after, create), true, nil
	}
	if err = checked(r, a.Path, false); err != nil {
		return "", false, err
	}
	if name == "search" || name == "grep" {
		if name == "grep" && a.Pattern == "" {
			return "", false, errors.New("grep pattern is required")
		}
		_, err = regexp.Compile(a.Pattern)
		if err == nil && name == "grep" && a.Include != "" {
			_, err = compileGlob(a.Include)
		}
	}
	if name == "glob" {
		_, err = compileGlob(a.Pattern)
		if err == nil {
			var info fs.FileInfo
			info, err = r.Stat(a.Path)
			if err == nil && !info.IsDir() {
				err = errors.New("glob path must be a directory")
			}
		}
	}
	return filepath.Join(e.root, a.Path), false, err
}
func failure(err error) Result { return Result{Content: err.Error(), Error: true} }
func result(v any) Result {
	b, err := json.Marshal(v)
	if err != nil {
		return failure(err)
	}
	if len(b) > MaxInline {
		return failure(errors.New("tool result exceeds 64KiB; narrow the query"))
	}
	return Result{Content: string(b)}
}

// readWindowBytes is how much of a file read_file returns when the whole
// requested range does not fit in one result.
const readWindowBytes = 32 << 10

// readWindow returns the first whole lines of b[from:to] (from is the start
// of line start) that fit, with the file's length and how to read on.
func readWindow(b []byte, path string, start, from, to, total int) Result {
	for budget := readWindowBytes; budget >= 1024; budget /= 2 {
		cut := min(to, from+budget)
		lines := 0
		if cut < to {
			if i := bytes.LastIndexByte(b[from:cut], '\n'); i >= 0 {
				cut = from + i // end before the newline of the last whole line
			} else {
				// One line longer than the window: show its start.
				for cut > from && !utf8.RuneStart(b[cut]) {
					cut--
				}
			}
		}
		lines = bytes.Count(b[from:cut], []byte("\n"))
		end := start + lines
		note := fmt.Sprintf("Showing lines %d-%d of %d. Read further with start_line=%d, or grep for what you need.", start, end, total, end+1)
		if bytes.IndexByte(b[from:cut], '\n') < 0 && cut < to {
			note = fmt.Sprintf("Line %d is longer than one result; showing its first %d bytes.", start, cut-from)
		}
		r := result(map[string]any{"path": path, "content": string(b[from:cut]), "sha256": hash(b), "start_line": start, "end_line": end,
			"total_lines": total, "truncated": true, "next_start_line": end + 1, "note": note})
		if !r.Error {
			return r
		}
	}
	return failure(errors.New("file content is too large to show; read a smaller line range"))
}

func fileMutation(name string) bool {
	return name == "create_file" || name == "write_file" || name == "edit_file"
}

func (e *Engine) Execute(ctx context.Context, name string, raw json.RawMessage) Result {
	res := e.execute(ctx, name, raw)
	if res.Error && (name == "read_file" || name == "grep" || name == "search" || name == "glob" || name == "list_files") {
		// Models pass artifact IDs (fetch-123.log) as file paths; say
		// where that content is instead of only "no such file".
		var args struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(raw, &args) == nil && artifactName.MatchString(filepath.Base(args.Path)) {
			res.Content += "\n" + filepath.Base(args.Path) + " is an output artifact, not a project file: use read_artifact with id (and pattern to search it)."
		}
	}
	return res
}
func (e *Engine) execute(ctx context.Context, name string, raw json.RawMessage) Result {
	if fileMutation(name) || name == "apply_patch" {
		if paths, err := e.MutationPaths(name, raw); err == nil {
			if err := e.CheckWritable(paths); err != nil {
				return failure(err)
			}
		}
	}
	if isJobTool(name) {
		return e.executeJob(ctx, name, raw)
	}
	if name == "read_artifact" {
		return e.readArtifact(ctx, raw)
	}
	if name == "repo_map" {
		return e.repoMap(ctx, raw)
	}
	if name == "apply_patch" {
		return e.executePatch(ctx, raw)
	}
	if err := ctx.Err(); err != nil {
		return failure(err)
	}
	// File mutations validate their freshly read inputs below. Preparing here
	// would read the file and build a permission preview that nobody consumes.
	if !fileMutation(name) {
		if _, _, err := e.Prepare(name, raw); err != nil {
			return failure(err)
		}
	}
	if err := ctx.Err(); err != nil {
		return failure(err)
	}
	a, err := decode(name, raw)
	if err != nil {
		return failure(err)
	}
	if name == "shell" {
		return e.shell(ctx, a)
	}
	a.Path, err = e.clean(a.Path, name == "list_files" || name == "search" || name == "grep" || name == "glob")
	if err != nil {
		return failure(err)
	}
	r, err := os.OpenRoot(e.root)
	if err != nil {
		return failure(err)
	}
	defer r.Close()
	switch name {
	case "read_file":
		if e.denied(a.Path) {
			return failure(errDenied)
		}
		b, _, err := read(r, a.Path)
		if err != nil {
			return failure(err)
		}
		e.remember(a.Path, b)
		// A final newline ends the last line; it does not start another.
		total := bytes.Count(b, []byte("\n"))
		if len(b) > 0 && b[len(b)-1] != '\n' {
			total++
		}
		whole := a.Start == 0 && a.End == 0
		if total == 0 && whole {
			return result(map[string]any{"path": a.Path, "content": "", "sha256": hash(b), "total_lines": 0})
		}
		if a.Start == 0 {
			a.Start = 1
		}
		if a.End == 0 || a.End > total {
			a.End = total
		}
		if a.Start > total {
			return failure(errors.New("start_line exceeds file length"))
		}
		startOffset, endOffset, line := 0, len(b), 1
		for i, c := range b {
			if c == '\n' {
				if line < a.Start {
					startOffset = i + 1
				}
				if line == a.End {
					endOffset = i
					break
				}
				line++
			}
		}
		if a.End == total {
			endOffset = len(b) // through the end, final newline included
		}
		out := map[string]any{"path": a.Path, "content": string(b[startOffset:endOffset]), "sha256": hash(b), "start_line": a.Start, "end_line": a.End, "total_lines": total}
		if r := result(out); !r.Error {
			return r
		}
		if whole {
			// A whole-file read of a file this large is answered with its
			// size, not its first screens: measured on large-file tasks, a
			// window of the start stayed in the conversation and was resent
			// with every later request (5.7x the input tokens), while models
			// told the length went to grep and a short line range.
			return failure(fmt.Errorf("%s has %d lines (%d KB), more than one result holds; read a line range with start_line and end_line, or grep for what you need", a.Path, total, len(b)>>10))
		}
		// An explicit range that is too large: the lines from start_line
		// that fit, whole lines only, and how to continue.
		return readWindow(b, a.Path, a.Start, startOffset, endOffset, total)
	case "glob":
		return globFiles(ctx, r, a, e.denied)
	case "list_files", "search", "grep":
		return inventory(ctx, r, name, a, e.denied)
	case "edit_file", "write_file", "create_file":
		before, after, mode, create, err := e.mutation(r, name, a)
		if err != nil {
			return failure(err)
		}
		nonce := make([]byte, 12)
		if _, err = rand.Read(nonce); err != nil {
			return failure(err)
		}
		temp := filepath.Join(filepath.Dir(a.Path), ".harness-"+hex.EncodeToString(nonce))
		f, err := r.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return failure(err)
		}
		defer r.Remove(temp)
		_, err = f.Write(after)
		if err == nil {
			err = f.Chmod(mode)
		}
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return failure(err)
		}
		// Recheck after staging. External writers are not a universal compare-and-swap transaction.
		if err = checked(r, a.Path, true); err != nil {
			return failure(err)
		}
		if err := ctx.Err(); err != nil {
			return failure(err)
		}
		if create {
			err = r.Link(temp, a.Path)
		} else {
			current, _, readErr := read(r, a.Path)
			if readErr != nil {
				return failure(readErr)
			}
			if hash(current) != hash(before) {
				return failure(errors.New("stale file changed during publication"))
			}
			if err := ctx.Err(); err != nil {
				return failure(err)
			}
			err = r.Rename(temp, a.Path)
		}
		if err != nil {
			return failure(err)
		}
		parent, syncErr := r.Open(filepath.Dir(a.Path))
		if syncErr != nil {
			return failure(fmt.Errorf("file published but parent directory could not be opened for synchronization: %w", syncErr))
		}
		syncErr = platform.SyncDir(parent)
		parent.Close()
		if syncErr != nil {
			return failure(fmt.Errorf("file published but parent directory synchronization failed: %w", syncErr))
		}
		e.remember(a.Path, after)
		out := map[string]any{"path": a.Path, "sha256": hash(after), "bytes": len(after), "created": create}
		if name == "write_file" && !create {
			if note := rewriteNote(before, after); note != "" {
				out["note"] = note
			}
		}
		return result(out)
	}
	return failure(errors.New("unknown tool"))
}

// rewriteNote says when replacing a whole file changed little of it. Small
// models retype long files for each small fix, which costs most of their time
// and output; a file under 20 lines is cheap to retype.
func rewriteNote(before, after []byte) string {
	if bytes.Equal(before, after) {
		return "The file already had exactly this content: nothing changed."
	}
	a, _ := diffLines(string(before))
	b, _ := diffLines(string(after))
	same := 0
	for _, o := range lineDiff(a, b) {
		if o.kind == ' ' {
			same++
		}
	}
	if len(b) < 20 || same*5 < len(b)*4 {
		return ""
	}
	return fmt.Sprintf("%d of its %d lines were already there. For the next small fix use edit_file with only the lines that change: it is much faster than writing the whole file again.", same, len(b))
}

func inventory(ctx context.Context, r *os.Root, name string, a args, deny func(string) bool) Result {
	limit := a.Limit
	if limit == 0 {
		if name == "search" || name == "grep" {
			limit = 100
		} else {
			limit = 1000
		}
	}
	var files []string
	visited := 0
	truncated := false
	ignored := newIgnoreFilter(r, filepath.ToSlash(a.Path))
	err := ignored.walk(r, filepath.ToSlash(a.Path), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		visited++
		if visited > maxFiles*2 {
			truncated = true
			return fs.SkipAll
		}
		if deny(p) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if p != filepath.ToSlash(a.Path) && (d.Name() == ".git" || d.Name() == "node_modules" || d.Name() == ".harness") {
				return fs.SkipDir
			}
			if ignored.skip(p, d) {
				return fs.SkipDir
			}
			return nil
		}
		if ignored.skip(p, d) {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		files = append(files, p)
		if name == "list_files" && len(files) > limit {
			// The walk is in directory order, so the first files found are
			// the ones shown; walking further would only be cut off.
			truncated = true
			return fs.SkipAll
		}
		if len(files) >= maxFiles {
			truncated = true
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return failure(err)
	}
	sort.Strings(files)
	if name == "list_files" {
		if len(files) > limit {
			files = files[:limit]
			truncated = true
		}
		return result(map[string]any{"files": files, "truncated": truncated})
	}
	re, err := regexp.Compile(a.Pattern)
	if err != nil {
		return failure(err)
	}
	type match struct {
		Path string `json:"path"`
		Line int    `json:"line"`
		Text string `json:"text"`
	}
	var include globProgram
	if name == "grep" && a.Include != "" {
		include, err = compileGlob(a.Include)
		if err != nil {
			return failure(err)
		}
	}
	var candidates []string
	for _, p := range files {
		if name == "grep" && a.Include != "" {
			relative := p
			if a.Path != "." {
				base := filepath.ToSlash(a.Path) // walk paths use '/' on every system
				relative = strings.TrimPrefix(p, base+"/")
				if p == base {
					relative = filepath.Base(p)
				}
			}
			if !include.matches(relative) {
				continue
			}
		}
		candidates = append(candidates, p)
	}
	// Files are read and matched ahead by a few workers; the loop below
	// takes their results in listing order, so the matches, the limit and
	// the size budget are exactly those of reading one file at a time.
	scan := scanFiles(ctx, r, candidates, re, limit)
	defer scan.stop()
	matches := []match{}
	bytesUsed := 0
	skipped := 0
	for i, p := range candidates {
		found, ok, err := scan.result(i)
		if err != nil {
			return failure(err)
		}
		if !ok {
			skipped++
			continue
		}
		for _, f := range found {
			l := f.text
			if len(matches) >= limit || bytesUsed+len(l)+len(p)+100 > MaxInline/2 {
				truncated = true
				break
			}
			matches = append(matches, match{p, f.line, l})
			bytesUsed += len(l) + len(p) + 100
		}
		if truncated && len(matches) >= limit {
			break
		}
	}
	return result(map[string]any{"matches": matches, "truncated": truncated, "skipped_files": skipped})
}

// denied reports whether a project-relative path is denied by file_rules.
func (e *Engine) denied(rel string) bool {
	if e == nil {
		return false
	}
	return DeniedPath(e.root, rel, e.DenyPath)
}

// Denied reports whether a project-relative path is denied by file_rules now.
func (e *Engine) Denied(rel string) bool { return e.denied(rel) }

// errDenied is returned for direct access to a denied path.
var errDenied = errors.New("access to this path is denied by the user's file_rules")

// CheckWritable refuses mutations of Git metadata in any folder (a planted
// hook or config runs code on the next git command) and paths the user's
// file_rules deny. It applies whatever the grants or checkpoint mode.
func (e *Engine) CheckWritable(paths []string) error {
	for _, p := range paths {
		for _, part := range strings.Split(filepath.ToSlash(p), "/") {
			if strings.EqualFold(part, ".git") {
				return fmt.Errorf("refusing to change Git metadata (%s); edit the repository with git commands instead", p)
			}
		}
		if e.denied(p) {
			return fmt.Errorf("%w: %s", errDenied, p)
		}
	}
	return nil
}

type sandboxKey struct{}

// WithSandbox confines the shell commands and jobs started with ctx to p,
// in place of the configured sandbox (a container sandbox is kept). The
// runtime uses it for commands an access level runs without asking.
func WithSandbox(ctx context.Context, p *sandbox.Policy) context.Context {
	return context.WithValue(ctx, sandboxKey{}, p)
}

// sandboxPolicy adds files the user's file_rules deny to the sandbox policy,
// so a shell command cannot read them either (enforced where the sandbox can
// hide single files; see sandbox.Policy.DenyFiles).
func (e *Engine) sandboxPolicy(ctx context.Context) *sandbox.Policy {
	base := e.Sandbox
	if p, ok := ctx.Value(sandboxKey{}).(*sandbox.Policy); ok && p != nil && (base == nil || base.Container == "") {
		base = p // the call's own confinement (an access level's folder)
	}
	if base == nil || e.DenyPath == nil {
		return base
	}
	p := *base
	p.DenyFiles = append([]string(nil), p.DenyFiles...)
	visited := 0
	_ = filepath.WalkDir(e.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if visited++; visited > 20000 {
			return fs.SkipAll
		}
		rel, rerr := filepath.Rel(e.root, path)
		if rerr != nil || rel == "." {
			return nil
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
			return fs.SkipDir
		}
		if !d.IsDir() && e.denied(rel) {
			p.DenyFiles = append(p.DenyFiles, path)
		}
		return nil
	})
	return &p
}
