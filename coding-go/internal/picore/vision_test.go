package picore

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixtureImage(t *testing.T, dir string) {
	t.Helper()
	var data bytes.Buffer
	if png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 9, 7))) != nil {
		t.Fatal("png")
	}
	data.WriteString("trailing-data")
	if os.WriteFile(filepath.Join(dir, "图 1.png"), data.Bytes(), 0600) != nil {
		t.Fatal("file")
	}
}
func TestFlashImageTurn(t *testing.T) {
	w, d, _ := fixture(t)
	fixtureImage(t, d)
	input := "explain @\"图 1.png\" @\"图 1.png\""
	if _, err := w.prepareInput(input); err == nil {
		t.Fatal("no opt-in")
	}
	w.images = true
	w.selectedModel = proModel
	if _, err := w.prepareInput(input); err == nil {
		t.Fatal("text-only model")
	}
	w.selectedModel = model
	s, e := w.prepareInput(input)
	if e != nil || !strings.Contains(w.imageNotice(), "9 × 7") || len(w.pendingImage.items) != 1 {
		t.Fatal(e, w.imageNotice())
	}
	if e := os.Remove(filepath.Join(d, "图 1.png")); e != nil {
		t.Fatal(e)
	}
	var request []byte
	provider := func(ctx context.Context, b []byte, emit func(string)) (answer, error) {
		request = append([]byte{}, b...)
		return answer{Message{Role: "assistant", Content: "ok"}, 20, 4}, nil
	}
	task := turn{w, Permit{}, provider, func(string) {}, nil}
	if err := task.runInput(context.Background(), s, input); err != nil {
		t.Fatal(err)
	}
	var msg struct{ Messages []struct{ Content any } }
	if json.Unmarshal(request, &msg) != nil {
		t.Fatal("request")
	}
	parts := msg.Messages[len(msg.Messages)-1].Content.([]any)
	url := parts[2].(record)["image_url"].(record)["url"].(string)
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(url, "data:image/png;base64,"))
	if err != nil || bytes.Contains(data, []byte("trailing-data")) {
		t.Fatal("metadata")
	}
	if _, err = png.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	saved, _ := json.Marshal(w.Session)
	if bytes.Contains(saved, []byte("base64")) || w.activeImage != nil || w.pendingImage != nil {
		t.Fatal("image retained")
	}
	if e := task.run(context.Background(), "next"); e != nil || bytes.Contains(request, []byte("image_url")) {
		t.Fatal("replayed", e)
	}
}
func TestImageRefusal(t *testing.T) {
	w, d, _ := fixture(t)
	w.images = true
	fixtureImage(t, d)
	if e := os.WriteFile(filepath.Join(d, "bad.jpg"), []byte("bad"), 0600); e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{"@../bad.png", "@.private/p.png", "@bad.jpg", "@missing.png", "@\"图 1.png\" @bad.jpg", "@https://domain.com/a.jpg"} {
		if _, e := w.prepareInput(s); e == nil || w.pendingImage != nil {
			t.Fatal(s)
		}
	}
	if _, e := w.expand("@\"图 1.png\""); e == nil {
		t.Fatal("/expand fetched image")
	}
}
