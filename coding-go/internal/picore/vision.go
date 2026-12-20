package picore

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
)

// Only explicit user mentions are eligible. Model read calls, resources,
// imports and resumed turns cannot fetch a picture from the source tree.
type picture struct {
	path, url     string
	width, height int
}
type imageTurn struct {
	items  []picture
	prompt string
	index  int
}

func isPicture(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg":
		return true
	}
	return false
}
func (w *Workspace) attachPicture(n string, turn *imageTurn) error {
	if !w.images || w.modelID() != model || w.trialProfile {
		return errors.New("use --images with deepseek-flash for explicit @image.png or @image.jpg attachments")
	}
	if !pathOK(n+".txt") || !isPicture(n) || len(turn.items) >= 4 {
		return errScope
	}
	r, e := os.OpenRoot(w.dir)
	if e != nil {
		return errScope
	}
	defer r.Close()
	raw, ok, e := readProjectFile(r, n, 2<<20, false)
	if e != nil || !ok {
		return errScope
	}
	return decodePicture(n, raw, "", turn)
}

// ImageContent uses Pi's image part shape. Data contains unprefixed base64.
type ImageContent struct {
	Type     string `json:"type"`
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
}

func decodePicture(n, raw, mime string, turn *imageTurn) error {
	if len(turn.items) >= 4 || len(raw) > 2<<20 {
		return errScope
	}
	c, kind, e := image.DecodeConfig(strings.NewReader(raw))
	if mime != "" && mime != "image/"+kind {
		return errScope
	}
	if e != nil || c.Width < 1 || c.Height < 1 || c.Width > 4096 || c.Height > 4096 || c.Width*c.Height > 2<<20 || (kind != "jpeg" && kind != "png") {
		return errors.New("unsupported or oversized image")
	}
	img, decoded, e := image.Decode(strings.NewReader(raw))
	if e != nil || decoded != kind || img.Bounds().Dx() != c.Width || img.Bounds().Dy() != c.Height {
		return errScope
	}
	// Re-encoding drops metadata and any trailing data. Do not rewrite the file.
	buf := &limitedPNG{}
	if png.Encode(buf, img) != nil {
		return errScope
	}
	total := base64.StdEncoding.EncodedLen(buf.Len())
	for _, item := range turn.items {
		total += len(item.url)
	}
	if total > 4<<20 {
		return errors.New("combined encoded images exceed 4 MiB")
	}
	turn.items = append(turn.items, picture{n, "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), c.Width, c.Height})
	return nil
}

type limitedPNG struct{ bytes.Buffer }

func (b *limitedPNG) Write(data []byte) (int, error) {
	if b.Len()+len(data) > 3<<20 {
		return 0, errScope
	}
	return b.Buffer.Write(data)
}
func (w *Workspace) prepareInput(s string) (string, error) {
	w.pendingImage = nil
	turn := &imageTurn{index: -1}
	text, e := w.expandFiles(s, turn)
	if e == nil && len(turn.items) > 0 {
		turn.prompt = text
		w.pendingImage = turn
	}
	return text, e
}
func (w *Workspace) imageNotice() string {
	if w.pendingImage == nil {
		return ""
	}
	var lines []string
	for _, item := range w.pendingImage.items {
		lines = append(lines, fmt.Sprintf("%q (%d × %d)", item.path, item.width, item.height))
	}
	return "Send these project images to DeepSeek Flash for this task only: " + strings.Join(lines, ", ")
}
func (w *Workspace) renderPictures(h []Message, system string) ([]any, error) {
	t := w.activeImage
	i := len(h) - (len(w.History) - t.index)
	if i < 0 || i >= len(h) || h[i].Role != "user" || h[i].Content != t.prompt || w.modelID() != model {
		return nil, errScope
	}
	parts := []record{{"type": "text", "text": h[i].Content}}
	for _, im := range t.items {
		parts = append(parts, record{"type": "text", "text": "Image data: " + im.path}, record{"type": "image_url", "image_url": record{"url": im.url}})
	}
	out := []any{Message{Role: "system", Content: system}}
	for j, m := range h {
		if j == i {
			out = append(out, record{"role": "user", "content": parts})
		} else {
			out = append(out, m)
		}
	}
	return out, nil
}

func (w *Workspace) prepareParts(s string, images []ImageContent) (string, error) {
	if len(images) == 0 {
		return w.prepareInput(s)
	}
	w.pendingImage = nil
	if !w.images || w.modelID() != model || len(images) > 4 || w.trialProfile {
		return "", errScope
	}
	t := &imageTurn{index: -1}
	text, e := w.expandFiles(s, t)
	if e != nil {
		return "", e
	}
	for i, img := range images {
		if img.Type != "image" || (img.MimeType != "image/png" && img.MimeType != "image/jpeg") || len(img.Data) > base64.StdEncoding.EncodedLen(2<<20) {
			return "", errScope
		}
		raw, e := base64.StdEncoding.Strict().DecodeString(img.Data)
		if e != nil {
			return "", errScope
		}
		name := fmt.Sprintf("input-%d", i+1)
		if e = decodePicture(name, string(raw), img.MimeType, t); e != nil {
			return "", e
		}
	}
	text += fmt.Sprintf("\n[%d inline images attached to this task only. Pixels are not retained.]", len(images))
	if userMessage(text) != nil {
		return "", errScope
	}
	t.prompt = text
	w.pendingImage = t
	return text, nil
}
