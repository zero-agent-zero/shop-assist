package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
)

func storedParts(context.Context) ([]catalog.Part, error) {
	return []catalog.Part{
		{ID: "intel-core-i5-14400f", Category: builder.CPU, Specs: builder.Specs{Socket: "LGA1700"}},
		{ID: "amd-ryzen-5-5600", Category: builder.CPU, Specs: builder.Specs{Socket: "AM4"}},
		{ID: "amd-ryzen-5-7600", Category: builder.CPU, Specs: builder.Specs{Socket: "AM5"}},
		{ID: "asrock-b650m-pro-rs", Category: builder.Motherboard, Specs: builder.Specs{Socket: "AM5"}},
	}, nil
}

func call(t *testing.T, server *Server, message string) map[string]any {
	t.Helper()
	reply := server.Handle(context.Background(), []byte(message))
	var decoded map[string]any
	if err := json.Unmarshal(reply, &decoded); err != nil {
		t.Fatalf("reply %s: %v", reply, err)
	}
	return decoded
}

func structured(t *testing.T, reply map[string]any) map[string]any {
	t.Helper()
	result, _ := reply["result"].(map[string]any)
	if result == nil || result["isError"] != false {
		t.Fatalf("tool failed: %v", reply)
	}
	return result["structuredContent"].(map[string]any)
}

func TestStdioHandshakeAndTools(t *testing.T) {
	server := New(storedParts, "test")
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	}, "\n")
	var out bytes.Buffer
	if err := server.ServeStdio(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 replies (notification gets none), got %d: %s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], ProtocolVersion) || !strings.Contains(lines[1], "check_build") || strings.Contains(out.String(), "preset") {
		t.Fatalf("unexpected replies: %s", out.String())
	}
}

func TestCheckBuildFindsMismatchAndMissingParts(t *testing.T) {
	server := New(storedParts, "test")
	reply := call(t, server, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"check_build","arguments":{"selections":[
		{"category":"cpu","catalogId":"intel-core-i5-14400f"},
		{"category":"motherboard","catalogId":"asrock-b650m-pro-rs"}]}}}`)
	content := structured(t, reply)
	text, _ := json.Marshal(content)
	if !strings.Contains(string(text), `"rule":"cpu_socket","status":"mismatch"`) || !strings.Contains(string(text), `"case"`) {
		t.Fatalf("check_build: %s", text)
	}
}

func TestSuggestPartsExcludesConflicts(t *testing.T) {
	server := New(storedParts, "test")
	reply := call(t, server, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"suggest_parts","arguments":{"category":"cpu","selections":[{"category":"motherboard","catalogId":"asrock-b650m-pro-rs"}]}}}`)
	text, _ := json.Marshal(structured(t, reply))
	if strings.Contains(string(text), "intel-core-i5-14400f") || strings.Contains(string(text), "amd-ryzen-5-5600") || !strings.Contains(string(text), "amd-ryzen-5-7600") {
		t.Fatalf("suggestions for AM5 board: %s", text)
	}
}

func TestToolAndProtocolErrors(t *testing.T) {
	server := New(storedParts, "test")
	if reply := call(t, server, `{"jsonrpc":"2.0","id":1,"method":"nope"}`); reply["error"] == nil {
		t.Error("unknown method should be a protocol error")
	}
	reply := call(t, server, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search_parts","arguments":{"category":"toaster"}}}`)
	if result := reply["result"].(map[string]any); result["isError"] != true {
		t.Errorf("bad arguments should be a tool error: %v", reply)
	}
	if reply := call(t, server, `not json`); reply["error"] == nil {
		t.Error("parse error expected")
	}
}

func TestHTTPRejectsForeignOrigins(t *testing.T) {
	handler := New(storedParts, "test").HTTPHandler("http://127.0.0.1:3000")
	send := func(origin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	if w := send("https://evil.example", ping); w.Code != http.StatusForbidden {
		t.Errorf("foreign origin: %d", w.Code)
	}
	if w := send("", ping); w.Code != http.StatusOK {
		t.Errorf("CLI client: %d", w.Code)
	}
	if w := send("", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); w.Code != http.StatusAccepted {
		t.Errorf("notification: %d", w.Code)
	}
}

func TestCheckBuildAcceptsDrivesAndCount(t *testing.T) {
	server := New(storedParts, "test")
	reply := call(t, server, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"check_build","arguments":{"selections":[
		{"category":"memory","customName":"RAM","priceTomans":8000000,"quantity":2},
		{"category":"storage","customName":"SSD","priceTomans":5000000},
		{"category":"storage","customName":"HDD","priceTomans":3000000}]}}}`)
	content := structured(t, reply)
	review := content["review"].(map[string]any)
	if review["totalTomans"] != float64(24_000_000) {
		t.Fatalf("review %v", review)
	}
}
