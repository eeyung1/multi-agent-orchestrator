package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func roundTrip(t *testing.T, s *server, message string) map[string]any {
	t.Helper()
	var out bytes.Buffer
	s.out = &out
	if err := s.handle(context.Background(), []byte(message)); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		return nil
	}
	var response map[string]any
	if err := json.Unmarshal(out.Bytes(), &response); err != nil {
		t.Fatalf("invalid JSON response %q: %v", out.String(), err)
	}
	return response
}

func TestInitializeAndToolList(t *testing.T) {
	s := &server{workspace: t.TempDir(), purpose: "test"}
	init := roundTrip(t, s, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	result, _ := init["result"].(map[string]any)
	if result["protocolVersion"] != "2025-06-18" {
		t.Fatalf("initialize: %v", init)
	}
	if info, _ := result["serverInfo"].(map[string]any); info["name"] != serverName {
		t.Fatalf("server info: %v", result)
	}

	list := roundTrip(t, s, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	tools, _ := list["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 5 {
		t.Fatalf("tools: %v", tools)
	}
	names := map[string]bool{}
	for _, raw := range tools {
		names[raw.(map[string]any)["name"].(string)] = true
	}
	for _, want := range []string{"status", "list_objectives", "inspect_agent", "inspect_task", "get_result"} {
		if !names[want] {
			t.Fatalf("missing tool %q in %v", want, names)
		}
	}
}

func TestReadOnlyCallsAndDenials(t *testing.T) {
	s := &server{workspace: t.TempDir(), purpose: "test"}
	status := roundTrip(t, s, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"status","arguments":{}}}`)
	result, _ := status["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("status failed: %v", status)
	}
	content, _ := result["content"].([]any)
	text, _ := content[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "orchestrator-operations/v1") {
		t.Fatalf("status text: %s", text)
	}

	unknown := roundTrip(t, s, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"review_decision","arguments":{}}}`)
	rpcErr, _ := unknown["error"].(map[string]any)
	if rpcErr["code"].(float64) != -32602 {
		t.Fatalf("write tool was not denied: %v", unknown)
	}

	missing := roundTrip(t, s, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"inspect_task","arguments":{"objective":"o"}}}`)
	rpcErr, _ = missing["error"].(map[string]any)
	if rpcErr["code"].(float64) != -32602 {
		t.Fatalf("missing arguments were not rejected: %v", missing)
	}
}

func TestProtocolEdges(t *testing.T) {
	s := &server{workspace: t.TempDir(), purpose: "test"}
	if got := roundTrip(t, s, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); got != nil {
		t.Fatalf("notification produced a response: %v", got)
	}
	parse := roundTrip(t, s, `not json`)
	rpcErr, _ := parse["error"].(map[string]any)
	if rpcErr["code"].(float64) != -32700 {
		t.Fatalf("parse error: %v", parse)
	}
	unknown := roundTrip(t, s, `{"jsonrpc":"2.0","id":6,"method":"resources/list"}`)
	rpcErr, _ = unknown["error"].(map[string]any)
	if rpcErr["code"].(float64) != -32601 {
		t.Fatalf("method not found: %v", unknown)
	}
}
