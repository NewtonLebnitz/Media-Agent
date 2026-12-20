package sdk

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// StdioServer is executable host configuration. Only the embedding application
// may construct it. The program runs with the host user's rights. Never pass
// model output, untrusted project configuration or user prompts as this input.
type StdioServer struct {
	Executable, Directory string
	Args, Env             []string
}

// StartMCP starts exactly one trusted local program. No shell, PATH lookup,
// inherited credential environment, project hooks, or server discovery.
// Close the returned handle to reap the process before releasing the project.
// Context cancellation also stops the server. Descendants are not managed.
func StartMCP(ctx context.Context, s StdioServer, names ...string) ([]Tool, io.Closer, error) {
	if ctx == nil || !filepath.IsAbs(s.Executable) || !filepath.IsAbs(s.Directory) || len(names) == 0 || len(names) > 32 {
		return nil, nil, errors.New("specify absolute program and directory and explicit tool names")
	}
	seen := map[string]bool{}
	for _, n := range names {
		if !toolName.MatchString(n) || seen[n] {
			return nil, nil, incompatible
		}
		seen[n] = true
	}
	for _, pair := range s.Env {
		key, _, ok := strings.Cut(pair, "=")
		if !ok || key == "" || strings.ContainsRune(pair, 0) {
			return nil, nil, incompatible
		}
	}
	cmd := exec.CommandContext(ctx, s.Executable, s.Args...)
	cmd.Dir = s.Directory
	cmd.Env = append([]string{}, s.Env...)
	cmd.WaitDelay = time.Second
	in, e := cmd.StdinPipe()
	if e != nil {
		return nil, nil, e
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		in.Close()
		return nil, nil, e
	}
	if e = cmd.Start(); e != nil {
		in.Close()
		out.Close()
		return nil, nil, e
	}
	p := &pipeServer{cmd: cmd, Reader: out, Writer: in}
	stop := context.AfterFunc(ctx, func() { p.Close() })
	tools, e := AttachMCP(ctx, p, names...)
	if e != nil {
		stop()
		p.Close()
		return nil, nil, e
	}
	return tools, closerFunc(func() error { stop(); return p.Close() }), nil
}

type closerFunc func() error

func (c closerFunc) Close() error { return c() }

type pipeServer struct {
	io.Reader
	io.Writer
	cmd  *exec.Cmd
	once sync.Once
}

func (p *pipeServer) Close() error {
	p.once.Do(func() {
		// A server may be blocked on I/O, including a nonresponsive server.
		// Only terminate the exact child handle returned from Start.
		_ = p.cmd.Process.Kill()
		_ = p.Writer.(io.Closer).Close()
		_ = p.Reader.(io.Closer).Close()
		_ = p.cmd.Wait()
	})
	return nil
}
