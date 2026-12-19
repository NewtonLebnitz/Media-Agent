package picore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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
		zip, ok, err := readProjectFile(root, stem+".zip", int64(maxModuleBytes-total), false)
		if err != nil {
			return false, errModules
		}
		if !ok {
			continue
		}
		mod, ok, err := readProjectFile(root, stem+".mod", 256<<10, false)
		if err != nil || !ok || len(zip) == 0 || len(mod) == 0 {
			return false, errModules
		}
		total += len(zip) + len(mod)
		if total > maxModuleBytes {
			return false, errModules
		}
		name := filepath.Join(dst, filepath.FromSlash(stem))
		// Do not pass VCS metadata from the host's .info file into the job.
		info := fmt.Sprintf(`{"Version":%q}`, filepath.Base(name))
		if os.MkdirAll(filepath.Dir(name), 0700) != nil ||
			os.WriteFile(name+".mod", []byte(mod), 0600) != nil ||
			os.WriteFile(name+".zip", []byte(zip), 0600) != nil ||
			os.WriteFile(name+".info", []byte(info), 0600) != nil {
			return false, errModules
		}
	}
	return total != 0, nil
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
