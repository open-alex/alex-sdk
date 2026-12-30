package sdk

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

type stub struct {
	writes []Action
}

func (*stub) Manifest() Manifest {
	return Manifest{Version, "fixture", "1.0.0", "test", []string{"example.write"}}
}

func (*stub) Next(cursor string) (Page, error) {
	return Page{Protocol: Version, Next: cursor}, nil
}

func (s *stub) Apply(a Action) (Receipt, error) {
	s.writes = append(s.writes, a)
	return Receipt{Version, a.Key, "unknown", map[string]string{}, "pending"}, nil
}

func (*stub) Lookup(key string) (Receipt, error) {
	return Receipt{}, errors.New("internal detail")
}

const hello = `{"jsonrpc":"2.0","id":"init","method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`
const ready = `{"jsonrpc":"2.0","method":"notifications/initialized"}`
const list = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
const apply = `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"action_apply","arguments":{"protocol":"0.1","key":"k","correlation":"a","capability":"example.write","input":{"note":"一\n二"}}}}`

type response struct {
	ID     any
	Error  struct{ Code int }
	Result struct {
		ProtocolVersion string
		Capabilities    map[string]object
		Tools           []struct {
			Name        string
			Annotations struct{ ReadOnlyHint bool }
			InputSchema struct {
				Required             []string
				AdditionalProperties bool
				Properties           map[string]object
			}
		}
		Content []struct{ Type, Text string }
		IsError bool
	}
}

func exchange(t *testing.T, p Plugin, frames ...string) []response {
	t.Helper()
	var buf bytes.Buffer
	if err := Serve(strings.NewReader(strings.Join(frames, "\n")+"\n"), &buf, p); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "internal detail") {
		t.Fatal("leaked provider error")
	}
	var out []response
	for _, line := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		var r response
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestDiscoveryAndCall(t *testing.T) {
	p := &stub{}
	out := exchange(t, p, hello, ready, list, apply,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"action_lookup","arguments":{"key":"k","protocol":"0.1"}}}`)
	if len(out) != 4 || out[0].ID != "init" || out[0].Result.ProtocolVersion != "2025-06-18" || out[1].ID != float64(2) {
		t.Fatalf("handshake: %+v", out)
	}
	want := map[string][]string{
		"manifest": {}, "events_next": {"protocol", "cursor"},
		"action_apply":  {"protocol", "key", "capability", "correlation", "input"},
		"action_lookup": {"protocol", "key"},
	}
	for _, tool := range out[1].Result.Tools {
		schema := tool.InputSchema
		required, ok := want[tool.Name]
		if !ok || !reflect.DeepEqual(required, schema.Required) || schema.AdditionalProperties || len(schema.Properties) != len(required) || tool.Annotations.ReadOnlyHint != (tool.Name != "action_apply") {
			t.Fatalf("tool: %+v", tool)
		}
		for _, field := range required {
			if schema.Properties[field] == nil || field == "protocol" && schema.Properties[field]["const"] != "0.1" {
				t.Fatalf("schema: %+v", schema)
			}
		}
		delete(want, tool.Name)
	}
	if len(want) != 0 {
		t.Fatalf("missing tools: %v", want)
	}
	if !reflect.DeepEqual(p.writes, []Action{{"0.1", "k", "example.write", "a", map[string]string{"note": "一\n二"}}}) {
		t.Fatalf("dispatch: %+v", p.writes)
	}
	result := out[2].Result
	var receipt Receipt
	if result.IsError || len(result.Content) != 1 || result.Content[0].Type != "text" || json.Unmarshal([]byte(result.Content[0].Text), &receipt) != nil || receipt.Status != "unknown" || receipt.Key != "k" || receipt.Reason != "pending" {
		t.Fatalf("receipt: %+v", result)
	}
	if !out[3].Result.IsError {
		t.Fatal("provider error not reported")
	}
}

func TestRejectBeforeDispatch(t *testing.T) {
	p := &stub{}
	cases := []struct {
		frame string
		code  int
	}{
		{"{", -32700},
		{strings.Replace(hello, MCPVersion, "old", 1), -32602},
		{apply, -32600}, {hello, 0}, {apply, -32600}, {ready, 0},
		{strings.Replace(apply, "tools/call", "bad", 1), -32601},
		{strings.Replace(apply, "action_apply", "bad", 1), -32602},
		{strings.Replace(apply, "0.1", "0.2", 1), -32602},
		{strings.Replace(apply, `"protocol":"0.1",`, "", 1), -32602},
		{strings.Replace(apply, `"0.1"`, "0.1", 1), -32602},
		{strings.Replace(apply, `"0.1"`, "null", 1), -32602},
		{strings.Replace(apply, `"key":"k",`, "", 1), -32602},
		{strings.Replace(apply, `"key"`, `"KEY"`, 1), -32602},
		{strings.Replace(apply, `"k"`, `""`, 1), -32602},
		{strings.Replace(apply, `"input":`, `"grant":true,"input":`, 1), -32602},
		{strings.Replace(apply, `"一\n二"`, "null", 1), -32602},
		{strings.Replace(apply, `{"note":"一\n二"}`, "[]", 1), -32602},
	}
	var frames []string
	var codes []int
	for _, c := range cases {
		frames = append(frames, c.frame)
		if c.frame != ready {
			codes = append(codes, c.code)
		}
	}
	out := exchange(t, p, frames...)
	if len(out) != len(codes) || len(p.writes) != 0 {
		t.Fatalf("unexpected response or dispatch: %d, %d", len(out), len(p.writes))
	}
	for i, r := range out {
		if r.Error.Code != codes[i] {
			t.Errorf("response %d: got %d want %d", i, r.Error.Code, codes[i])
		}
	}
}

func TestOversize(t *testing.T) {
	if err := Serve(strings.NewReader(strings.Repeat("x", 1<<20)), io.Discard, &stub{}); err == nil {
		t.Fatal("oversized frame accepted")
	}
}

func TestVersionNegotiation(t *testing.T) {
	const probe = `{"jsonrpc":"2.0","id":0,"method":"server/discover","params":{}}`
	for _, proposal := range []string{"2024-11-05", "2025-06-18", "2025-11-25", "2026-07-28", "2030-01-01"} {
		init := strings.Replace(hello, MCPVersion, proposal, 1)
		out := exchange(t, &stub{}, probe, init, list, ready, list)
		if len(out) != 4 || out[0].Error.Code != -32601 || out[1].Error.Code != 0 ||
			out[1].Result.ProtocolVersion != "2025-06-18" ||
			!reflect.DeepEqual(out[1].Result.Capabilities, map[string]object{"tools": {}}) ||
			out[2].Error.Code != -32600 || len(out[3].Result.Tools) != 4 {
			t.Errorf("proposal %q: %+v", proposal, out)
		}
	}
}

func TestInvalidVersionProposal(t *testing.T) {
	for _, field := range []string{"", `null`, `false`, `123`, `{}`, `[]`, `""`, `" "`,
		`"2025-2-03"`, `"2025-02-29"`, `"2025-11-25 "`, `"2025-11-25T00:00:00Z"`} {
		replacement := ""
		if field != "" {
			replacement = `"protocolVersion":` + field + ","
		}
		bad := strings.Replace(hello, `"protocolVersion":"2025-06-18",`, replacement, 1)
		out := exchange(t, &stub{}, bad, ready, list, hello, ready, list)
		if len(out) != 4 || out[0].Error.Code != -32602 || out[1].Error.Code != -32600 ||
			out[2].Result.ProtocolVersion != MCPVersion || len(out[3].Result.Tools) != 4 {
			t.Errorf("invalid proposal %q: %+v", field, out)
		}
	}
}
