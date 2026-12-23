// Command mcp-server exposes read-only orchestrator operations over MCP
// (Model Context Protocol) on stdio. It is a facade over the existing
// operations package: it adds no authority and permits no writes.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/eeyung1/multi-agent-orchestrator/internal/operations"
)

const (
	serverName = "multi-agent-orchestrator"
	serverVer  = "orchestrator-mcp/1"
	maxMessage = 1 << 20
)

var supportedVersions = map[string]bool{"2024-11-05": true, "2025-03-26": true, "2025-06-18": true}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type server struct {
	workspace string
	purpose   string
	out       io.Writer
}

func main() {
	workspace := flag.String("workspace", "", "repository workspace to inspect (required)")
	purpose := flag.String("purpose", "", "approved purpose for this read-only session (required)")
	flag.Parse()
	if *workspace == "" || *purpose == "" {
		fmt.Fprintln(os.Stderr, "mcp-server: --workspace and --purpose are required")
		os.Exit(2)
	}
	s := &server{workspace: *workspace, purpose: *purpose, out: os.Stdout}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), maxMessage)
	for scanner.Scan() {
		if err := s.handle(context.Background(), scanner.Bytes()); err != nil {
			fmt.Fprintln(os.Stderr, "mcp-server:", err)
			os.Exit(1)
		}
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "mcp-server:", err)
		os.Exit(1)
	}
}

func (s *server) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(s.out, "%s\n", b)
	return err
}

func (s *server) reply(id json.RawMessage, result any) error {
	return s.write(response{JSONRPC: "2.0", ID: id, Result: result})
}

func (s *server) fail(id json.RawMessage, code int, message string) error {
	return s.write(response{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}})
}

// handle processes one JSON-RPC message. Notifications produce no response.
func (s *server) handle(ctx context.Context, line []byte) error {
	if len(line) > maxMessage {
		return fmt.Errorf("message exceeds bound")
	}
	var request struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(line, &request); err != nil {
		return s.fail(nil, -32700, "parse error")
	}
	if request.JSONRPC != "2.0" || request.Method == "" {
		return s.fail(request.ID, -32600, "invalid request")
	}
	notification := len(request.ID) == 0
	switch request.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(request.Params, &p)
		version := "2025-06-18"
		if supportedVersions[p.ProtocolVersion] {
			version = p.ProtocolVersion
		}
		return s.reply(request.ID, map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": serverName, "version": serverVer},
		})
	case "notifications/initialized":
		return nil
	case "ping":
		if notification {
			return nil
		}
		return s.reply(request.ID, map[string]any{})
	case "tools/list":
		return s.reply(request.ID, map[string]any{"tools": readOnlyTools()})
	case "tools/call":
		return s.callTool(ctx, request.ID, request.Params)
	default:
		if notification {
			return nil
		}
		return s.fail(request.ID, -32601, "method not found")
	}
}

func readOnlyTools() []tool {
	str := func(desc string) map[string]any {
		return map[string]any{"type": "string", "description": desc}
	}
	return []tool{
		{Name: "status", Description: "Read the local orchestrator status projection (JSON).", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}}},
		{Name: "list_objectives", Description: "List objectives from the status projection.", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}}},
		{Name: "inspect_agent", Description: "Inspect one enrolled agent/session.", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"agent": str("logical agent ID")}, "required": []string{"agent"}}},
		{Name: "inspect_task", Description: "Inspect one objective task.", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"objective": str("objective ID"), "task": str("task ID")}, "required": []string{"objective", "task"}}},
		{Name: "get_result", Description: "Return the collected result of one task, if any.", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"objective": str("objective ID"), "task": str("task ID")}, "required": []string{"objective", "task"}}},
	}
}

func (s *server) callTool(ctx context.Context, id json.RawMessage, params json.RawMessage) error {
	var p struct {
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.Name == "" {
		return s.fail(id, -32602, "invalid params")
	}
	args := []string{}
	switch p.Name {
	case "status":
		args = append(args, "status", "--json")
	case "list_objectives":
		snap, err := s.snapshot(ctx)
		if err != nil {
			return s.toolError(id, err)
		}
		return s.toolText(id, fmt.Sprintf("objectives: %s", strings.Join(snapIDs(snap), ", ")))
	case "inspect_agent":
		if p.Arguments["agent"] == "" {
			return s.fail(id, -32602, "agent is required")
		}
		args = append(args, "inspect-agent", "--agent", p.Arguments["agent"], "--json")
		if p.Arguments["session"] != "" {
			args = append(args, "--session", p.Arguments["session"])
		}
	case "inspect_task":
		if p.Arguments["objective"] == "" || p.Arguments["task"] == "" {
			return s.fail(id, -32602, "objective and task are required")
		}
		args = append(args, "inspect-task", "--objective", p.Arguments["objective"], "--task", p.Arguments["task"], "--json")
	case "get_result":
		if p.Arguments["objective"] == "" || p.Arguments["task"] == "" {
			return s.fail(id, -32602, "objective and task are required")
		}
		snap, err := s.snapshot(ctx)
		if err != nil {
			return s.toolError(id, err)
		}
		for _, task := range snap.Tasks {
			if task.Assignment.ObjectiveID == p.Arguments["objective"] && task.Assignment.TaskID == p.Arguments["task"] {
				if task.Result == nil {
					return s.toolText(id, "no result recorded for this task")
				}
				b, _ := json.MarshalIndent(task.Result, "", "  ")
				return s.toolText(id, string(b))
			}
		}
		return s.toolText(id, "task not found in the status projection")
	default:
		return s.fail(id, -32602, "unknown or non-read-only tool")
	}
	args = append(args, "--workspace", s.workspace)
	var buf bytes.Buffer
	if err := operations.Run(ctx, args, &buf); err != nil {
		return s.toolError(id, err)
	}
	return s.toolText(id, strings.TrimSpace(buf.String()))
}

func (s *server) snapshot(ctx context.Context) (operations.Snapshot, error) {
	var buf bytes.Buffer
	if err := operations.Run(ctx, []string{"status", "--json", "--workspace", s.workspace}, &buf); err != nil {
		return operations.Snapshot{}, err
	}
	var snap operations.Snapshot
	if err := json.Unmarshal(buf.Bytes(), &snap); err != nil {
		return operations.Snapshot{}, err
	}
	return snap, nil
}

func snapIDs(snap operations.Snapshot) []string {
	ids := make([]string, 0, len(snap.Objectives))
	for _, o := range snap.Objectives {
		ids = append(ids, o.ID)
	}
	if len(ids) == 0 {
		return []string{"none"}
	}
	return ids
}

func (s *server) toolText(id json.RawMessage, text string) error {
	return s.reply(id, map[string]any{"content": []map[string]string{{"type": "text", "text": text}}, "isError": false})
}

func (s *server) toolError(id json.RawMessage, err error) error {
	return s.reply(id, map[string]any{"content": []map[string]string{{"type": "text", "text": operations.RedactText(err.Error())}}, "isError": true})
}
