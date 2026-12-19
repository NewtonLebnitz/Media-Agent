package picore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// A caller can opt in to a trusted, project-specific Go download directory.
// Never expose the directory itself, its parent module cache or host credentials.
// Only simple public module paths and canonical, pinned versions are supported.
const moduleSource = "MEDIA_CODE_GO_DOWNLOADS"
const maxModuleBytes = 24 << 20

var errModules = errors.New("cannot stage offline Go dependencies; check MEDIA_CODE_GO_DOWNLOADS, go.sum, links and size limits")
var modulePin = regexp.MustCompile(`^([a-z0-9][a-z0-9_.-]*(?:/[a-z0-9][a-z0-9_.-]*)*) (v[0-9]+\.[0-9]+\.[0-9]+(?:-[a-zA-Z0-9.-]+)?(?:\+incompatible)?)(/go\.mod)? h1:[A-Za-z0-9+/]{43}=$`)

// Each call uses a new destination. The Go tool checks downloaded module
// contents against the read-only go.sum inside the worker.
func stageModules(ctx context.Context, view files, dst string) (bool, error) {
	source := os.Getenv(moduleSource)
	if source == "" || view["go.mod"] == "" || view["go.sum"] == "" {
		return false, nil
	}
	if !filepath.IsAbs(source) {
		return false, errModules
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return false, errModules
	}
	defer root.Close()

	// Do not serve imports that only have a historical go.mod checksum.
	pins := make(map[string]uint8)
	var paths []string
	for _, line := range strings.Split(view["go.sum"], "\n") {
		m := modulePin.FindStringSubmatch(strings.TrimSuffix(line, "\r"))
		if m == nil || len(m[1])+len(m[2]) > 230 || strings.Contains(m[1], "..") || strings.Contains(m[2], "..") {
			continue
		}
		stem := m[1] + "/@v/" + m[2]
		if !filepath.IsLocal(filepath.FromSlash(stem)) {
			continue
		}
		if m[3] == "" {
			if pins[stem]&1 == 0 {
				paths = append(paths, stem)
			}
			pins[stem] |= 1
		} else {
			pins[stem] |= 2
		}
	}
	if len(paths) > 128 {
		return false, errModules
	}
	total := 0
	for _, stem := range paths {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if pins[stem] != 3 {
			continue
		}
		// An unrelated package may not be cached. The compiler will report
		// missing imports only if they are actually required for this target.
		n, err := stagePair(ctx, root, stem, filepath.Join(dst, filepath.FromSlash(stem)), int64(maxModuleBytes-total))
		if err != nil {
			return false, err
		}
		total += int(n)
	}
	return total != 0, nil
}

// Stream archives directly into the private stage. Never buffer a whole
// dependency as a byte slice, a string and then a second byte slice.
func stagePair(ctx context.Context, root *os.Root, stem, name string, left int64) (int64, error) {
	zip, size, err := openProjectFile(root, stem+".zip", left)
	if err != nil {
		return 0, errModules
	}
	if zip == nil {
		return 0, nil
	}
	defer zip.Close()
	mod, ok, err := readProjectFile(root, stem+".mod", min(256<<10, left-size), false)
	if err != nil || !ok || size == 0 || len(mod) == 0 {
		return 0, errModules
	}
	if os.MkdirAll(filepath.Dir(name), 0700) != nil {
		return 0, errModules
	}
	out, err := os.OpenFile(name+".zip", os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return 0, errModules
	}
	n, copyErr := io.Copy(out, io.LimitReader(zip, size+1))
	if out.Close() != nil || copyErr != nil || n != size {
		return 0, errModules
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	// Do not pass VCS metadata from the host's .info file into the job.
	info := fmt.Sprintf(`{"Version":%q}`, filepath.Base(name))
	if os.WriteFile(name+".mod", []byte(mod), 0600) != nil ||
		os.WriteFile(name+".info", []byte(info), 0600) != nil {
		return 0, errModules
	}
	return n + int64(len(mod)), nil
}

// Go emits plain progress lines on stderr even for file:// with -json.
// The isolated runner merges its streams. Only discard leading notices
// for modules pinned by this snapshot, never test events or diagnostics.
func moduleOutput(data []byte, view files, enabled bool) []byte {
	if !enabled {
		return data
	}
	const prefix = "go: downloading "
	for bytes.HasPrefix(data, []byte(prefix)) {
		line, rest, ok := bytes.Cut(data, []byte{'\n'})
		if !ok || len(line) > 270 {
			break
		}
		id := string(line[len(prefix):])
		if !strings.Contains("\n"+view["go.sum"], "\n"+id+" h1:") || strings.Count(id, " ") != 1 || strings.ContainsAny(id, "\t\r") {
			break
		}
		data = rest
	}
	return data
}
