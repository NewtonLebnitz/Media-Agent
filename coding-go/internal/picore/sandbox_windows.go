package picore

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var memoryStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

func headroom() (uint64, uint64) {
	var m struct {
		Length, Load                                                 uint32
		Total, Free, Commit, Remaining, Virtual, Available, Extended uint64
	}
	m.Length = uint32(unsafe.Sizeof(m))
	ok, _, _ := memoryStatus.Call(uintptr(unsafe.Pointer(&m)))
	if ok == 0 {
		return 0, 0
	}
	return m.Free >> 20, m.Remaining >> 20
}

type nativeRunner struct {
	goexe, system, folder string
	lease                 windows.Handle
}

func newRunner(ctx context.Context, folder string) (commandRunner, error) {
	// Never upgrade old isolated-test grants silently to host execution.
	exe := os.Getenv("MEDIA_CODE_NATIVE_GO")
	if !filepath.IsAbs(exe) || !strings.EqualFold(filepath.Base(exe), "go.exe") || strings.HasPrefix(exe, `\\`) {
		return nil, errors.New("native Go is off. For trusted code only, set MEDIA_CODE_NATIVE_GO to an absolute go.exe path. Tests run with your Windows permissions")
	}
	st, err := os.Lstat(exe)
	if err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("invalid native Go executable")
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	folder, err = filepath.Abs(folder)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	name, _ := windows.UTF16PtrFromString(`Local\MediaCodeNativeGo`)
	lease, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		if lease != 0 {
			windows.CloseHandle(lease)
		}
		return nil, errors.New("another native job is active or locking is unavailable")
	}
	return &nativeRunner{exe, system, folder, lease}, nil
}

func (r *nativeRunner) close() {
	if r.lease != 0 {
		windows.CloseHandle(r.lease)
		r.lease = 0
	}
}

func (r *nativeRunner) run(ctx context.Context, view files, cmd string) (Check, error) {
	plan, ok := parseGo(cmd)
	if !ok || !plan.in(view) || r.lease == 0 {
		return Check{}, errScope
	}
	if err := view.validate(); err != nil {
		return Check{}, err
	}
	if err := runGo.wait(ctx, headroom, 200*time.Millisecond); err != nil {
		return Check{}, err
	}

	job, err := os.MkdirTemp(r.folder, "native-")
	if err != nil {
		return Check{}, err
	}
	id, err := os.Lstat(job)
	if err != nil {
		return Check{}, err
	}
	defer func() {
		if e := retireJob(r.folder, job, id, os.RemoveAll); e != nil {
			fmt.Fprintf(os.Stderr, "Temporary native Go job %s retained in this session folder. Inspect manually.\n", filepath.Base(job))
		}
	}()
	src := filepath.Join(job, "source")
	temp := filepath.Join(job, "tmp")
	cache := filepath.Join(r.folder, "go-build")
	for _, d := range []string{src, temp, cache} {
		if os.MkdirAll(d, 0700) != nil {
			return Check{}, errScope
		}
	}
	for name, content := range view {
		if err = ctx.Err(); err != nil {
			return Check{}, err
		}
		path := filepath.Join(src, filepath.FromSlash(name))
		if os.MkdirAll(filepath.Dir(path), 0700) != nil || os.WriteFile(path, []byte(content), 0600) != nil {
			return Check{}, errors.New("cannot stage native Go source")
		}
	}
	modules := filepath.Join(job, "modules")
	enabled, err := stageModules(ctx, view, modules)
	if err != nil {
		return Check{}, err
	}
	proxy := "off"
	if enabled {
		u := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(modules)}
		proxy = strings.ReplaceAll(u.String(), ",", "%2C")
	}
	bin := filepath.Dir(r.goexe)
	// Allowlist environment variables. In particular, never forward credentials,
	// global Go settings, proxy variables, a shell command or the caller's PATH.
	env := []string{
		"SystemRoot=" + filepath.Dir(r.system), "WINDIR=" + filepath.Dir(r.system), "PATH=" + bin + ";" + r.system,
		"TEMP=" + temp, "TMP=" + temp, "USERPROFILE=" + temp, "APPDATA=" + temp, "LOCALAPPDATA=" + temp,
		"GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOTELEMETRY=off", "CGO_ENABLED=0",
		"GOROOT=" + filepath.Dir(bin), "GOPROXY=" + proxy, "GOSUMDB=off", "GOVCS=*:off",
		"GOPATH=" + filepath.Join(job, "gopath"), "GOCACHE=" + cache, "GOMAXPROCS=1", "GOMEMLIMIT=112MiB",
		"GOFLAGS=-mod=readonly -modcacherw -buildvcs=false",
	}
	args := []string{r.goexe, "test", "-json", "-p=1", "-vet=off", "-count=1", "-parallel=1", "-timeout=30s"}
	if plan.Op == "build" {
		// A directory output asks Go to find main packages and rejects
		// library-only modules. The null device verifies all targets
		// without leaving a binary in the staged source tree.
		args = []string{r.goexe, "build", "-p=1", "-o", os.DevNull}
	} else if plan.Focus != "-" {
		args = append(args, "-run", "^"+plan.Focus+"$")
	}
	args = append(args, plan.Target)
	if err = runGo.wait(ctx, headroom, 200*time.Millisecond); err != nil {
		return Check{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	result, err := runJob(ctx, args, env, src, nativeJobBytes)
	if err != nil {
		return Check{}, err
	}
	if result.exit != 0 && result.exit != 1 {
		return Check{}, fmt.Errorf("native Go stopped with status %d", result.exit)
	}
	after, skipped, err := snapshot(src)
	if err != nil || skipped != 0 || fingerprint(after) != fingerprint(view) {
		return Check{}, errors.New("staged source changed during native check")
	}
	data := moduleOutput(result.output, view, enabled)
	report := testReport(data, cmd, result.exit == 0)
	report.Exit = result.exit
	detail := strings.ReplaceAll(report.Output, job, "<job>")
	detail = strings.ReplaceAll(detail, filepath.ToSlash(job), "<job>")
	report.Output = fmt.Sprintf("Windows native Go (job peak %d MiB)\n%s", result.peak>>20, detail)
	return report, nil
}

const goConsent = "native Go (your Windows rights)"
