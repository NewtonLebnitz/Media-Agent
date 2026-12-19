package sdk

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"time"
)

// MCP is a serialized client for an already connected, trusted JSONL stream.
// The caller owns server startup. Cancellation closes the entire connection
// so that a late result can never satisfy the next tool call.
type MCP struct {
	slot  chan struct{}
	conn  io.ReadWriteCloser
	lines *bufio.Scanner
	id    int
}

var toolName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,62}$`)

const protocol = "2025-06-18"

var incompatible = errors.New("unsupported or incomplete MCP response")

type object = map[string]any

func AttachMCP(ctx context.Context, conn io.ReadWriteCloser, names ...string) ([]Tool, error) {
	if ctx == nil || conn == nil || len(names) == 0 || len(names) > 32 {
		return nil, errors.New("supply a connected server and explicit tool names")
	}
	allowed := map[string]bool{}
	for _, name := range names {
		if !toolName.MatchString(name) || allowed[name] {
			return nil, incompatible
		}
		allowed[name] = true
	}
	m := &MCP{slot: make(chan struct{}, 1), conn: conn, lines: bufio.NewScanner(conn)}
	m.lines.Buffer(make([]byte, 4096), 512<<10)
	var hello struct {
		ProtocolVersion string
		Capabilities    struct{ Tools json.RawMessage }
	}
	e := m.call(ctx, "initialize", object{"protocolVersion": protocol, "capabilities": object{}, "clientInfo": object{"name": "media-code", "version": "0.6.0-rc.1"}}, &hello)
	if e != nil {
		return nil, e
	}
	if hello.ProtocolVersion != protocol || len(hello.Capabilities.Tools) == 0 || hello.Capabilities.Tools[0] != '{' {
		return nil, incompatible
	}
	if e = m.call(ctx, "notifications/initialized", object{}, nil); e != nil {
		return nil, e
	}
	var tools []Tool
	params := object{}
	for page := 0; page < 8; page++ {
		var list struct {
			Tools []struct {
				Name, Description string
				InputSchema       json.RawMessage
			}
			NextCursor string
		}
		if e = m.call(ctx, "tools/list", params, &list); e != nil {
			return nil, e
		}
		for _, item := range list.Tools {
			if !allowed[item.Name] {
				continue
			}
			delete(allowed, item.Name)
			tools = append(tools, Tool{Name: item.Name, Description: item.Description, Schema: item.InputSchema, Run: func(c context.Context, arg json.RawMessage) (string, error) {
				var result struct {
					IsError bool
					Content []struct{ Type, Text string }
				}
				if e := m.call(c, "tools/call", object{"name": item.Name, "arguments": arg}, &result); e != nil {
					return "", e
				}
				if len(result.Content) == 0 {
					return "", incompatible
				}
				if result.IsError {
					return "", errors.New("MCP tool failed")
				}
				var text string
				for _, part := range result.Content {
					if part.Type != "text" || len(text)+len(part.Text) > 64<<10 {
						return "", incompatible
					}
					text += part.Text
				}
				return text, nil
			}})
		}
		if len(allowed) == 0 {
			return tools, nil
		}
		if list.NextCursor == "" {
			break
		}
		params["cursor"] = list.NextCursor
	}
	return nil, errors.New("requested MCP tool not found")
}
func (m *MCP) call(parent context.Context, method string, params object, result any) error {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	select {
	case m.slot <- struct{}{}:
		defer func() { <-m.slot }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	stop := context.AfterFunc(ctx, func() { m.conn.Close() })
	defer stop()
	req := object{"jsonrpc": "2.0", "method": method, "params": params}
	if result != nil {
		m.id++
		req["id"] = m.id
	}
	if e := json.NewEncoder(m.conn).Encode(req); e != nil {
		return e
	}
	if result == nil {
		return nil
	}
	for i := 0; i < 64 && m.lines.Scan(); i++ {
		var rsp struct {
			JSONRPC, Method string
			ID              *int
			Result, Error   json.RawMessage
		}
		if json.Unmarshal(m.lines.Bytes(), &rsp) != nil || rsp.JSONRPC != "2.0" {
			return incompatible
		}
		if rsp.ID == nil && rsp.Method != "" {
			continue
		}
		if rsp.ID == nil || *rsp.ID != m.id || len(rsp.Error) != 0 || rsp.Method != "" || len(rsp.Result) == 0 || string(rsp.Result) == "null" || json.Unmarshal(rsp.Result, result) != nil {
			return incompatible
		}
		return ctx.Err()
	}
	return incompatible
}
