package picore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPortableV3(t *testing.T) {
	w, _, _ := fixture(t)
	for _, file := range []string{"empty.jsonl", "v1.jsonl"} {
		if file == "v1.jsonl" {
			if os.WriteFile(filepath.Join(w.folder, file), []byte(`{"type":"session","version":1,"id":"empty"}`), 0600) != nil {
				t.Fatal()
			}
		} else if _, e := w.exportSession(file); e != nil {
			t.Fatal(e)
		}
		if _, e := w.importSession(file); e != nil || len(w.History) != 0 {
			t.Fatal("empty", e)
		}
	}
	w.History = []Message{{Role: "user", Content: "question"}, {Role: "assistant", Content: "first", Reasoning: "hidden"}}
	if _, e := w.navigate("/tree", "1", true); e != nil {
		t.Fatal(e)
	}
	w.addPrompt("second", "")
	if _, e := w.exportSession("--tree both.jsonl"); e != nil {
		t.Fatal(e)
	}
	if _, e := w.importSession("both.jsonl"); e != nil || len(w.History) != 1 || len(w.Other) != 2 || w.Other[1].Message.Reasoning != "" {
		t.Fatal(e)
	}
	if _, e := w.navigate("/tree", "2", true); e != nil || w.History[1].Content != "first" {
		t.Fatal(e)
	}
	id := "d149b8cd-894a-4e91-b00e-29cf9cfdd5fc"
	header, _ := json.Marshal(record{"type": "session", "version": 3, "id": id, "cwd": w.dir})
	rows := []string{string(header), `{"type":"message","id":"a","parentId":null,"message":{"role":"user","content":"hi"}}`, `{"type":"message","id":"b","parentId":"a","message":{"role":"assistant","content":[{"type":"thinking","thinking":"secret"},{"type":"toolCall","name":"edit"},{"type":"text","text":"yes"}]}}`}
	src := strings.Join(rows, "\n")
	if e := os.WriteFile(filepath.Join(w.folder, "pi.jsonl"), []byte(src), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := w.importSession("pi.jsonl"); e != nil || w.ID != id || w.History[1].Content != "yes" || w.start(id, false) != nil {
		t.Fatal(e)
	}
	if _, e := w.importSession("pi.jsonl"); e != nil || w.ID == id {
		t.Fatal("collision", e)
	}
	for _, bad := range []string{src + "\n" + rows[1], src + "\n{", strings.Replace(src, `"parentId":"a"`, `"parentId":"bad"`, 1), strings.Replace(src, `"cwd"`, `"other"`, 1)} {
		if _, e := w.decodeLines([]byte(bad)); e == nil {
			t.Fatal("accepted invalid file")
		}
	}
}
