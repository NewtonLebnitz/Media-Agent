//go:build linux

package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	_ "github.com/mattn/go-sqlite3"
)

const dbName = stateDir + "/history.sqlite"
const schema = 2
const maxGrants = 8
const maxEvents = 192

var (
	invalid = errors.New("inconsistent history: inspect the original database, do not replay it")
	stale   = errors.New("stale, paused or cancelled operation")
)

type store struct {
	version      int
	root         *os.Root
	db           *sql.DB
	project      string
	beforeCommit func(string)
}
type event struct {
	BatchID  string              `json:",omitempty"`
	Budget   *budgetEvent        `json:",omitempty"`
	Repair   *repairEvent        `json:",omitempty"`
	Research *investigationEvent `json:",omitempty"`
	Kind     string
	Epoch    int
	Plan     *Plan     `json:",omitempty"`
	Proof    *Evidence `json:",omitempty"`
	Step     *step     `json:",omitempty"`
}
type state struct {
	BatchID           string         `json:",omitempty"`
	Budget            *allowance     `json:",omitempty"`
	Repair            *repairTask    `json:",omitempty"`
	Research          *investigation `json:",omitempty"`
	ID, Head, Phase   string
	Seq, Epoch        int
	Paused, Cancelled bool
	HadSyncFailure    bool
	Plan              Plan
	Proof             *Evidence
	Loop              *loopState `json:",omitempty"`
}

func (s *state) transition(e event, project string) error {
	if e.Budget != nil || s.Budget != nil {
		return s.budgetTransition(e)
	}
	if e.BatchID != "" {
		trial := e.Research != nil && e.Research.Start != nil && e.Research.Start.PublicTrial
		repair := e.Repair != nil && e.Repair.Start != nil && e.Repair.Start.Public
		if !hexID(e.BatchID, 32) || s.Seq != 0 || (!trial && !repair) || s.ID == e.BatchID {
			return invalid
		}
		s.BatchID = e.BatchID
	}
	if s.Cancelled || s.Phase == "complete" || s.Phase == "reported" || s.Phase == "stopped" || s.Seq >= maxEvents {
		return invalid
	}
	// Bound repeated control loops without spending the final receipt or cancel slots.
	if (e.Kind == "continue" || e.Kind == "pause") && s.Seq >= maxEvents-5 {
		return errors.New("control limit reached; inspect the task or cancel")
	}
	if e.Repair != nil {
		if err := s.repairTransition(e, project); err != nil {
			return err
		}
		s.Seq++
		return nil
	}
	if s.Repair != nil && (e.Step != nil || e.Research != nil || e.Kind == "grant" || (s.Plan.Run == "" && e.Kind != "pause" && e.Kind != "cancel")) {
		return invalid
	}
	if e.Research != nil {
		if err := s.investigate(e); err != nil {
			return err
		}
		s.Seq++
		return nil
	}
	if s.Research != nil && (e.Step != nil || (e.Kind != "cancel" && e.Kind != "pause")) {
		return invalid
	}
	if e.Step != nil {
		if err := s.advance(e, project); err != nil {
			return err
		}
		s.Seq++
		return nil
	}
	if (e.Kind == "plan") != (e.Plan != nil) || (e.Kind == "verified") != (e.Proof != nil) {
		return invalid
	}
	if e.Kind == "plan" {
		if s.Seq != 0 || e.Epoch != 0 || isRepair(e.Plan.Check) || !e.Plan.valid(project, s.ID) {
			return invalid
		}
		s.Plan = *e.Plan
		s.Phase = "ready"
	} else {
		if s.Seq == 0 {
			return invalid
		}
		switch e.Kind {
		case "grant":
			if (s.Phase != "ready" && s.Phase != "approved") || s.Epoch >= maxGrants || e.Epoch != s.Epoch+1 {
				return invalid
			}
			s.Epoch = e.Epoch
			s.Phase = "approved"
			s.Paused = false
		case "pause":
			if s.Paused {
				return invalid
			}
			s.Paused = true
		case "cancel":
			s.Paused = false
			s.Cancelled = true
		case "intent":
			if s.Paused || s.Phase != "approved" {
				return invalid
			}
			s.Phase = "pending"
		case "continue":
			if !s.Paused || (s.Phase != "pending" && s.Phase != "synced") {
				return invalid
			}
			s.Paused = false
		case "sync-failed":
			if s.Paused || s.Phase != "pending" || s.HadSyncFailure {
				return invalid
			}
			s.HadSyncFailure = true
		case "synced":
			if s.Paused || s.Phase != "pending" {
				return invalid
			}
			s.Phase = "synced"
		case "verified":
			if s.Paused || s.Phase != "synced" || !e.Proof.valid(s.Plan.Check, s.Plan.After, false) {
				return invalid
			}
			s.Phase = "complete"
			s.Proof = e.Proof
		default:
			return invalid
		}
		if e.Epoch != s.Epoch {
			return invalid
		}
	}
	s.Seq++
	return nil
}

func database(root *os.Root, mode string) (*sql.DB, error) {
	path, err := filepath.Abs(root.Name())
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.Join(path, dbName)}
	args := "?mode=" + mode + "&_busy_timeout=1200&_foreign_keys=on"
	if mode != "ro" {
		args += "&_txlock=immediate&_synchronous=FULL"
	} else {
		args += "&_query_only=true"
	}
	db, err := sql.Open("sqlite3", u.String()+args)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA trusted_schema=OFF; PRAGMA temp_store=MEMORY"); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
func initialize(root *os.Root) error { return initializeVersion(root, schema) }
func initializeVersion(root *os.Root, version int) error {
	if err := root.Mkdir(".runtime", 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if err := safePath(root, ".runtime", true); err != nil {
		return err
	}
	if err := root.Mkdir(stateDir, 0700); err != nil {
		return fmt.Errorf("state already exists or cannot be created, keep it for inspection: %w", err)
	}
	if err := root.Mkdir(stateDir+"/candidates", 0700); err != nil {
		return err
	}
	for _, name := range []string{dbName, stateDir + "/executor.lock"} {
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
	}
	db, err := database(root, "rw")
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`CREATE TABLE meta(version INTEGER,project TEXT,root TEXT);
 CREATE TABLE heads(run TEXT PRIMARY KEY,seq INTEGER NOT NULL,hash TEXT NOT NULL);
 CREATE TABLE events(run TEXT,seq INTEGER,body BLOB NOT NULL,hash TEXT NOT NULL,PRIMARY KEY(run,seq));`)
	if err != nil {
		return err
	}
	path, err := filepath.Abs(root.Name())
	if err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO meta VALUES(?,?,?)", version, nonce(), path); err != nil {
		return err
	}
	return tx.Commit()
}
func openStore(root *os.Root, writable bool) (*store, error) {
	return openVersion(root, writable, false)
}
func openVersion(root *os.Root, writable, explore bool) (*store, error) {
	if err := safePath(root, dbName, false); err != nil {
		return nil, err
	}
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		_, err := root.Lstat(dbName + suffix)
		if err == nil {
			if suffix != "-journal" || safePath(root, dbName+suffix, false) != nil {
				return nil, invalid
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	info, err := root.Stat(dbName)
	if err != nil || info.Size() < 100 {
		return nil, invalid
	}
	mode := "ro"
	if writable {
		mode = "rw"
	}
	db, err := database(root, mode)
	if err != nil {
		return nil, err
	}
	var project, path, journal string
	var count, version int
	current, pathErr := filepath.Abs(root.Name())
	if pathErr != nil || db.QueryRow("SELECT count(*),version,project,root FROM meta").Scan(&count, &version, &project, &path) != nil || count != 1 || ((explore && version != exploreSchema) || (!explore && version != 1 && version != schema)) ||
		!hexID(project, 32) || current != path || db.QueryRow("PRAGMA journal_mode").Scan(&journal) != nil || journal != "delete" {
		db.Close()
		return nil, errors.New("wrong project, schema, journal or incomplete initialization")
	}
	return &store{root: root, db: db, project: project, version: version}, nil
}
func (s *store) close() { s.db.Close() }
func (s *store) acquire() (func(), error) {
	const name = stateDir + "/executor.lock"
	if err := safePath(s.root, name, false); err != nil {
		return nil, err
	}
	f, err := s.root.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("executor unavailable: %w", err)
	}
	return func() { f.Close() }, nil
}
func chain(project, id, prev string, n int, b []byte) string {
	return digest(append([]byte(fmt.Sprintf("%s/%s/%d/%s/", project, id, n, prev)), b...))
}
func (s *store) replay(tx *sql.Tx, id string) (state, error) {
	v := state{ID: id}
	if !hexID(id, 32) {
		return v, errors.New("invalid task ID")
	}
	var seq int
	var head string
	if err := tx.QueryRow("SELECT seq,hash FROM heads WHERE run=?", id).Scan(&seq, &head); err != nil {
		return v, err
	}
	if seq < 1 || seq > maxEvents {
		return v, invalid
	}
	rows, err := tx.Query("SELECT seq,body,hash FROM events WHERE run=? ORDER BY seq LIMIT ?", id, maxEvents+1)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var n int
		var b []byte
		var h string
		var e event
		if err = rows.Scan(&n, &b, &h); err != nil {
			return v, err
		}
		if n != v.Seq+1 || len(b) > 64<<10 || chain(s.project, id, v.Head, n, b) != h || strict(b, &e) != nil || (s.version == 1 && (e.Step != nil || e.Research != nil || e.Repair != nil || e.Budget != nil)) || v.transition(e, s.project) != nil {
			return v, invalid
		}
		v.Head = h
	}
	if err = rows.Err(); err != nil {
		return v, err
	}
	if v.Seq != seq || v.Head != head {
		return v, invalid
	}
	return v, nil
}
func (s *store) get(id string) (state, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return state{}, err
	}
	defer tx.Rollback()
	return s.replay(tx, id)
}

// Admission is separate from replay. Preserve space for recovery and cancellation
// without invalidating already committed legacy events.
func hasRoom(seq, limit int, kind string) bool {
	need := 1
	switch kind {
	case "pause", "continue":
		need = 6
	case "grant":
		need = 5
	}
	return limit-seq >= need
}
func (s *store) append(id, head string, e event) (state, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return state{}, err
	}
	defer tx.Rollback()
	v, err := s.appendTx(tx, id, head, e)
	if err != nil {
		return v, err
	}
	return v, tx.Commit()
}
func (s *store) appendTx(tx *sql.Tx, id, head string, e event) (state, error) {
	v := state{ID: id}
	if !hexID(id, 32) {
		return v, invalid
	}
	var err error
	first := e.Kind == "plan" || e.Kind == "start" || e.Kind == "investigate" || e.Kind == "repair" || e.Kind == "batch-open"
	if (e.Research != nil || e.Repair != nil || e.Budget != nil) && s.version != schema {
		return v, invalid
	}
	if e.BatchID != "" {
		b, e2 := s.replay(tx, e.BatchID)
		if e2 != nil || b.Budget == nil || b.Budget.Closed {
			return v, errBudget
		}
	}
	if (e.Kind == "start" && (s.version != schema || e.Step == nil)) || (e.Kind == "plan" && e.Step != nil) {
		return v, invalid
	}
	if !first {
		v, err = s.replay(tx, id)
		if err != nil {
			return v, err
		}
		if e.Kind == "cancel" || e.Kind == "pause" {
			// Repeated controls return the committed receipt, even if files changed.
			if (e.Kind == "cancel" && v.Cancelled) || (e.Kind == "pause" && v.Paused && !v.Cancelled) {
				return v, nil
			}
			e.Epoch = v.Epoch
		} else if !hexID(head, 64) || head != v.Head {
			return v, stale
		}
	}
	limit := maxEvents
	if s.version == 1 {
		limit = 64
	}
	if (s.version == 1 && e.Step != nil) || !hasRoom(v.Seq, limit, e.Kind) {
		return v, invalid
	}
	if err = v.transition(e, s.project); err != nil {
		return v, fmt.Errorf("transition refused (%s): %w", e.Kind, err)
	}
	b, err := json.Marshal(e)
	if err != nil {
		return v, err
	}
	if len(b) > 64<<10 {
		return v, invalid
	}
	v.Head = chain(s.project, id, v.Head, v.Seq, b)
	if _, err = tx.Exec("INSERT INTO events VALUES(?,?,?,?)", id, v.Seq, b, v.Head); err != nil {
		return v, err
	}
	if first {
		_, err = tx.Exec("INSERT INTO heads VALUES(?,?,?)", id, v.Seq, v.Head)
	} else {
		_, err = tx.Exec("UPDATE heads SET seq=?,hash=? WHERE run=?", v.Seq, v.Head, id)
	}
	if err != nil {
		return v, err
	}
	if s.beforeCommit != nil {
		s.beforeCommit(e.Kind)
	}
	return v, nil
}
func (s *store) audit() (int, error) {
	tasks, err := s.list()
	return len(tasks), err
}

type summary struct {
	ID, File, Check, Phase, Head string
	Paused, Cancelled            bool
}

func (s *store) list() ([]summary, error) {
	var tasks = []summary{}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var integrity string
	if tx.QueryRow("PRAGMA integrity_check").Scan(&integrity) != nil || integrity != "ok" {
		return nil, invalid
	}
	rows, err := tx.Query("SELECT run FROM heads UNION SELECT run FROM events")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		v, e := s.replay(tx, id)
		if e != nil {
			return nil, fmt.Errorf("task %s: %w", strings.TrimSpace(id), e)
		}
		tasks = append(tasks, summary{v.ID, v.Plan.File, v.Plan.Check, v.Phase, v.Head, v.Paused, v.Cancelled})
	}
	return tasks, nil
}
