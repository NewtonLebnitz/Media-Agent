package picore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

type Message struct {
	Reasoning string `json:"reasoning_content,omitempty"`
	Role      string `json:"role"`
	Content   string `json:"content,omitempty"`
	Calls     []Call `json:"tool_calls,omitempty"`
	ID        string `json:"tool_call_id,omitempty"`
}
type Function struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}
type Call struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function Function `json:"function"`
}
type Session struct {
	IndexID     string   `json:",omitempty"`
	ObservedRed []string `json:",omitempty"`
	StartDelta  files    `json:",omitempty"`
	StartDigest string   `json:",omitempty"`
	// Keys are stable node IDs. Never put original editor input into provider messages.
	Inputs       map[int]string `json:",omitempty"`
	EstimatedUSD float64        `json:",omitempty"`

	Name                             string      `json:",omitempty"`
	Path                             []int       `json:",omitempty"`
	Other                            []Entry     `json:",omitempty"`
	LastApply                        string      `json:",omitempty"`
	BackupDigest                     string      `json:",omitempty"`
	Memory                           *Checkpoint `json:",omitempty"`
	Usage                            *UsageMark  `json:",omitempty"`
	Task                             *TaskState  `json:",omitempty"`
	NeedsReplay                      bool        `json:",omitempty"`
	NeedsNewTest                     bool        `json:",omitempty"`
	SourceChanged                    bool        `json:",omitempty"`
	Checks                           []CheckRecord
	ID, Project                      string
	Base, View                       files
	History                          []Message
	Requests, Input, Output, Unknown int
	Pending                          bool
	Test, Tested                     string
	Omissions                        GoOmissions `json:",omitzero"`
	When                             int64
}
type Workspace struct {
	independent                                       bool
	indexed                                           bool
	index                                             *manifest
	remote                                            *sshProfile
	runTheme, initialID                               string
	userCommands                                      []Command
	panel                                             Panel
	beforeTool                                        func(context.Context, Call) error
	launch                                            launchOptions
	imageNames                                        []string
	images                                            bool
	pendingImage, activeImage                         *imageTurn
	rpcShell, steerAll, followAll, noCompact, noRetry bool
	retryWait                                         atomic.Pointer[chan struct{}]
	plain, online, managedLogin                       bool
	allowed                                           map[string]bool

	selectedModel string
	modelLocked   bool
	scoped        []string

	extra  []Tool
	events func(record)

	verbose   atomic.Bool
	resources catalog
	options   preferences
	pinEffort bool

	draft        string
	initialInput string

	previewUndo   string
	follow        <-chan string
	effort        string
	trialProfile  bool
	window        int
	runner        commandRunner
	runnerBlocked error
	recovering    bool
	requireNew    bool
	requireReplay bool
	currentPass   string
	passScope     string
	turnChecks    int
	ledReview     bool
	outputLimit   int
	challenge     bool
	stream        bool
	requestLimit  int
	*Session
	dir, folder string
	lockFile    *os.File
	skip        int
	seen        map[string]string
	selected    files
	reviewed    string
}

var conflict = errors.New("source changed since the snapshot; nothing else will be written. Inspect /diff and start a fresh session")

func nonce() string { var b [12]byte; _, _ = rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func resolve(dir string) (string, error) {
	a, e := filepath.Abs(dir)
	if e != nil {
		return "", e
	}
	return filepath.EvalSymlinks(a)
}
func openWorkspace(dir, home string) (*Workspace, error) {
	root, e := resolve(dir)
	if e != nil {
		return nil, e
	}
	if home == "" {
		return nil, errors.New("set a private session directory outside the project")
	}
	if e = os.MkdirAll(home, 0700); e != nil {
		return nil, e
	}
	home, e = resolve(home)
	if e != nil {
		return nil, e
	}
	for _, pair := range [][2]string{{root, home}, {home, root}} {
		s, err := filepath.Rel(pair[0], pair[1])
		if err == nil && (s == "." || filepath.IsLocal(s)) {
			return nil, errors.New("keep session storage and source directories separate")
		}
	}
	key := hash([]byte(strings.ToLower(filepath.Clean(root))))
	folder := filepath.Join(home, key)
	if e = os.MkdirAll(folder, 0700); e != nil {
		return nil, e
	}
	f, e := os.OpenFile(filepath.Join(folder, "active.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if lock(f) != nil {
		f.Close()
		return nil, errors.New("project in use or file locks unavailable")
	}
	w := &Workspace{dir: root, folder: folder, lockFile: f}
	return w, nil
}
func (w *Workspace) close() { w.endCommands(); w.lockFile.Close() }
func (w *Workspace) start(id string, once bool) error {
	if id != "" && w.launch.noSession {
		return errScope
	}
	if id == "latest" {
		list := w.list()
		if len(list) == 0 {
			return errors.New("no saved interactive session in this project")
		}
		id = list[0]
	}
	var gaps GoOmissions
	var base files
	var idx *manifest
	var skip int
	var e error
	if w.indexed {
		idx, base, skip, e = w.index.scan(context.Background(), w.dir, &gaps)
	} else {
		base, skip, e = scanSnapshot(w.dir, &gaps)
	}
	if e != nil {
		return e
	}
	s := &Session{Project: w.dir, ID: nonce(), Base: base, View: base.clone()}
	if idx != nil {
		s.IndexID = idx.id
	}
	if w.initialID != "" {
		s.ID = w.initialID
	}
	if once {
		s.ID = "print-" + s.ID
	}
	if id != "" {
		if !validID(id) {
			return errors.New("invalid session ID")
		}
		s = &Session{} // Never unmarshal into the live snapshot maps.
		if e = loadState(filepath.Join(w.folder, id+".json"), s); e != nil {
			return e
		}
		if s.ID != id || s.Project != w.dir || s.Base == nil || s.View == nil || s.Base.validate() != nil || s.View.validate() != nil {
			return errors.New("inconsistent session")
		}
		if s.StartDigest != "" || len(s.StartDelta) > 0 {
			if _, err := s.regressionBase(); err != nil && !s.SourceChanged {
				return err
			}
		}
		for n := range s.Base {
			if _, ok := s.View[n]; !ok {
				return errScope
			}
		}
		// Keep external edits, but never merge conflicting edits silently.
		closeCalls(s)
		if !s.validContext() || !s.validTree() {
			return errors.New("invalid saved context boundary")
		}
		if s.Task != nil {
			if s.Task.Start < 0 || s.Task.Start >= len(s.History) || s.History[s.Task.Start].Role != "user" {
				return errors.New("invalid task boundary")
			}
			if s.Task.Status == "running" {
				s.Task.Status = "interrupted"
			}
		}
		if e := idx.checkSparse(s); e != nil {
			return e
		}
		if idx == nil && fingerprint(base) != fingerprint(s.Base) {
			merged := base.clone()
			for _, n := range changes(s.Base, s.View) {
				if !equalAt(base, s.Base, n) && !equalAt(base, s.View, n) {
					return conflict
				}
				merged[n] = s.View[n]
			}
			if e = merged.validate(); e != nil {
				return e
			}
			s.Base = base
			s.View = merged
			s.Tested = ""
			s.SourceChanged = true
		}
		if s.Pending {
			s.Pending = false
			s.Unknown++
		}
	}
	// A saved pass cannot be upgraded by removing a filtered file or
	// reused when the newly opened project has an incomplete inventory.
	if s.Omissions != gaps || gaps != (GoOmissions{}) {
		s.Tested = ""
	}
	s.Omissions = gaps
	w.panel = Panel{}
	w.draft = ""
	old, oldOptions, oldResources, oldSkip := w.Session, w.options, w.resources, w.skip
	oldIndex := w.index
	w.index = idx
	w.skip = skip
	w.previewUndo = ""
	w.Session = s
	w.currentPass = ""
	w.seen = map[string]string{}
	w.clearSelection()
	restore := func() {
		w.Session = old
		w.options = oldOptions
		w.resources = oldResources
		w.skip = oldSkip
		w.index = oldIndex
	}
	if e := w.configure(); e != nil {
		restore()
		return e
	}
	if e := w.save(); e != nil {
		restore()
		return e
	}
	return nil
}
func closeCalls(s *Session) {
	// Pair any calls left unfinished by interruption, without replaying them.
	i := len(s.History) - 1
	done := map[string]bool{}
	for i >= 0 && s.History[i].Role == "tool" {
		done[s.History[i].ID] = true
		i--
	}
	if i >= 0 {
		for _, c := range s.History[i].Calls {
			if !done[c.ID] {
				s.History = append(s.History, Message{Role: "tool", ID: c.ID, Content: "Interrupted. Inspect current state before retrying."})
			}
		}
	}
}
func (w *Workspace) clearSelection() { w.selected = nil; w.reviewed = "" }
func (w *Workspace) list() []string {
	type item struct {
		id   string
		when time.Time
	}
	var entries []item
	list, _ := os.ReadDir(w.folder)
	for _, a := range list {
		n := a.Name()
		id := strings.TrimSuffix(n, ".json")
		if n == id || !validID(id) {
			continue
		}
		if fi, e := a.Info(); e == nil {
			entries = append(entries, item{id, fi.ModTime()})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].when.After(entries[j].when) })
	var ids []string
	for _, e := range entries {
		ids = append(ids, e.id)
	}
	return ids
}

type envelope struct {
	Version int
	Sum     string
	Data    json.RawMessage
}

func loadState(name string, v any) error {
	f, e := os.Open(name)
	if e != nil {
		return e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, maxState+1))
	var env envelope
	if e != nil || len(b) > maxState || json.Unmarshal(b, &env) != nil || env.Version != 1 || hash(env.Data) != env.Sum || json.Unmarshal(env.Data, v) != nil {
		return errors.New("damaged record; keep the original and inspect it")
	}
	return nil
}
func persist(name string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	raw, e := json.Marshal(envelope{1, hash(b), b})
	if e != nil || len(raw) > maxState {
		return errors.New("session full; no further action")
	}
	f, e := os.CreateTemp(filepath.Dir(name), ".pending-")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, e = f.Write(raw); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return publishState(tmp, name)
}
func (w *Workspace) save() error {
	if !w.number() {
		return errors.New("invalid history path")
	}
	w.When = time.Now().UnixNano()
	if w.launch.noSession {
		if w.Requests > 0 {
			return persist(filepath.Join(w.folder, "usage-"+w.ID+".json"), record{"requests": w.Requests, "input": w.Input, "output": w.Output, "pending": w.Pending, "unknown": w.Unknown, "estimatedUSD": w.EstimatedUSD})
		}
		return nil
	}
	return persist(filepath.Join(w.folder, w.ID+".json"), w.Session)
}
func equalAt(a, b files, n string) bool {
	x, ok := a[n]
	y, exists := b[n]
	return ok == exists && x == y
}
func (w *Workspace) diff(choices []int) (string, error) {
	w.clearSelection()
	names := changes(w.Base, w.View)
	if len(names) == 0 {
		return "No changes.", nil
	}
	subset := w.Base.clone()
	if len(choices) == 0 {
		for i := range names {
			choices = append(choices, i+1)
		}
	}
	var b strings.Builder
	for _, v := range choices {
		if v < 1 || v > len(names) {
			return "", errors.New("select file numbers shown by /diff")
		}
		n := names[v-1]
		if !equalAt(subset, w.Base, n) {
			return "", errors.New("duplicate file")
		}
		subset[n] = w.View[n]
		fileDiff(&b, v, n, w.Base[n], w.View[n])
	}
	if cmd := w.pendingBuild(w.version(subset)); cmd != "" {
		fmt.Fprintln(&b, "Selection needs a successful retry:", cmd)
	} else if msg := w.Omissions.notice(); msg != "" && w.requiresInventory(subset) {
		fmt.Fprintln(&b, msg)
	} else if w.Test != "" && w.Tested == w.version(subset) {
		fmt.Fprintln(&b, "Tests passed on selection:", w.Test)
	} else if w.Test != "" {
		fmt.Fprintln(&b, "Selection needs /test before apply.")
	} else {
		fmt.Fprintln(&b, "No passing project test on record. /apply checks selected Go and JSON syntax only.")
	}
	w.selected = subset
	w.reviewed = fingerprint([]files{w.Base, w.View, subset})
	return b.String(), nil
}

func validID(id string) bool {
	if len(id) == 36 && id[8] == '-' && id[13] == '-' && id[18] == '-' && id[23] == '-' {
		id = strings.ReplaceAll(id, "-", "")
		if len(id) != 32 {
			return false
		}
	} else if len(id) != 24 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil && strings.ToLower(id) == id
}

func fileDiff(b *strings.Builder, v int, n, before, after string) {
	fmt.Fprintf(b, "\n[%d] %s\n", v, n)
	a, z := strings.Split(before, "\n"), strings.Split(after, "\n")
	first := 0
	for first < min(len(a), len(z)) && a[first] == z[first] {
		first++
	}
	for min(len(a), len(z)) > first && a[len(a)-1] == z[len(z)-1] {
		a = a[:len(a)-1]
		z = z[:len(z)-1]
	}
	// For aligned edits, omit unchanged runs without introducing an
	// expensive diff algorithm. Insertions/deletions keep the exact fallback.
	if len(a) == len(z) && first < len(a) {
		for i := first; i < len(a); {
			if a[i] == z[i] {
				i++
				continue
			}
			begin := i
			for i < len(a) && a[i] != z[i] {
				i++
			}
			fmt.Fprintf(b, "@@ line %d @@\n", begin+1)
			for _, s := range a[begin:i] {
				fmt.Fprintf(b, "- %q\n", s)
			}
			for _, s := range z[begin:i] {
				fmt.Fprintf(b, "+ %q\n", s)
			}
		}
		return
	}
	fmt.Fprintf(b, "@@ line %d @@\n", first+1)
	for _, s := range a[first:] {
		fmt.Fprintf(b, "- %q\n", s)
	}
	for _, s := range z[first:] {
		fmt.Fprintf(b, "+ %q\n", s)
	}
}
