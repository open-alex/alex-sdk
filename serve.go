package sdk

import (
	"bufio"
	"encoding/json"
	"io"
	"time"
	"unicode/utf8"
)

const MCPVersion = "2025-06-18"

type object = map[string]any

// All fields listed here are required. The same definition drives tools/list
// and the pre-dispatch check. Each provider checks its own input semantics.
var tools = []struct {
	name   string
	fields []string
}{
	{"manifest", []string{}},
	{"events_next", []string{"protocol", "cursor"}},
	{"action_apply", []string{"protocol", "key", "capability", "correlation", "input"}},
	{"action_lookup", []string{"protocol", "key"}},
}

func toolList() object {
	var list []object
	for _, tool := range tools {
		properties := object{}
		for _, field := range tool.fields {
			switch field {
			case "input":
				properties[field] = object{"type": "object", "additionalProperties": object{"type": "string"}}
			case "protocol":
				properties[field] = object{"type": "string", "const": Version}
			case "cursor":
				properties[field] = object{"type": "string"}
			default:
				properties[field] = object{"type": "string", "minLength": 1}
			}
		}
		list = append(list, object{
			"name":        tool.name,
			"annotations": object{"readOnlyHint": tool.name != "action_apply"},
			"inputSchema": object{"type": "object", "properties": properties, "required": tool.fields, "additionalProperties": false},
		})
	}
	return object{"tools": list}
}

func valid(name string, args object) bool {
	for _, tool := range tools {
		if name != tool.name || args == nil || len(args) != len(tool.fields) {
			continue
		}
		for _, field := range tool.fields {
			if field == "input" {
				input, ok := args[field].(object)
				if !ok {
					return false
				}
				for _, v := range input {
					if _, ok := v.(string); !ok {
						return false
					}
				}
				continue
			}
			s, ok := args[field].(string)
			if !ok || (s == "" && field != "cursor") || (field == "protocol" && s != Version) {
				return false
			}
		}
		return true
	}
	return false
}

func call(p Plugin, name string, args object) object {
	var value any
	var err error
	switch name {
	case "manifest":
		value = p.Manifest()
	case "events_next":
		value, err = p.Next(args["cursor"].(string))
	case "action_lookup":
		value, err = p.Lookup(args["key"].(string))
	case "action_apply":
		input := map[string]string{}
		for k, v := range args["input"].(object) {
			input[k] = v.(string)
		}
		value, err = p.Apply(Action{Protocol: Version, Key: args["key"].(string), Capability: args["capability"].(string), Correlation: args["correlation"].(string), Input: input})
	}
	// Do not put provider error strings on the wire. An error after a write
	// cannot establish that the write failed.
	body, encodeErr := json.Marshal(value)
	if err != nil || encodeErr != nil {
		return object{"isError": true, "content": []object{{"type": "text", "text": "provider error"}}}
	}
	return object{"content": []object{{"type": "text", "text": string(body)}}}
}

type session struct {
	plugin             Plugin
	initialized, ready bool
}

func failure(id any, code int, message string) object {
	return object{"jsonrpc": "2.0", "id": id, "error": object{"code": code, "message": message}}
}

func (s *session) handle(line []byte) object {
	if !utf8.Valid(line) || !json.Valid(line) {
		return failure(nil, -32700, "parse error")
	}
	var req map[string]json.RawMessage
	var method, version string
	if json.Unmarshal(line, &req) != nil || json.Unmarshal(req["jsonrpc"], &version) != nil || version != "2.0" || json.Unmarshal(req["method"], &method) != nil || method == "" {
		return failure(nil, -32600, "invalid request")
	}
	id := req["id"]
	if id == nil {
		if method == "notifications/initialized" && s.initialized {
			s.ready = true
		}
		return nil
	}
	var n int64
	if id[0] != '"' && (id[0] == 'n' || json.Unmarshal(id, &n) != nil) {
		return failure(nil, -32600, "invalid id")
	}
	params := object{}
	if raw, ok := req["params"]; ok && (json.Unmarshal(raw, &params) != nil || params == nil) {
		return failure(id, -32602, "invalid params")
	}
	var result object
	switch {
	case method == "server/discover":
		// This legacy profile does not implement stateless discovery.
		return failure(id, -32601, "method not found")
	case method == "initialize" && !s.initialized:
		// A different valid proposal calls for our preferred supported
		// version. MCPVersion is the only one this server implements.
		proposal, _ := params["protocolVersion"].(string)
		if _, err := time.Parse(time.DateOnly, proposal); err != nil {
			return failure(id, -32602, "invalid MCP version")
		}
		m := s.plugin.Manifest()
		if m.Protocol != Version || m.Name == "" || m.Version == "" {
			return failure(id, -32603, "incompatible plugin")
		}
		s.initialized = true
		result = object{"protocolVersion": MCPVersion, "capabilities": object{"tools": object{}}, "serverInfo": object{"name": m.Name, "version": m.Version}}
	case method == "initialize" || !s.ready:
		return failure(id, -32600, "invalid session state")
	case method == "tools/list":
		result = toolList()
	case method == "tools/call":
		name, _ := params["name"].(string)
		args, _ := params["arguments"].(object)
		if _, ok := params["arguments"]; !ok && name == "manifest" {
			args = object{}
		}
		if !valid(name, args) {
			return failure(id, -32602, "invalid tool or arguments")
		}
		result = call(s.plugin, name, args)
	default:
		return failure(id, -32601, "method not found")
	}
	return object{"jsonrpc": "2.0", "id": id, "result": result}
}

// Serve runs the small, sequential MCP stdio profile used by the sample.
// Each UTF-8 JSON-RPC frame is one line. Oversized input closes the session.
func Serve(in io.Reader, out io.Writer, p Plugin) error {
	scan := bufio.NewScanner(in)
	scan.Buffer(nil, 1<<20)
	enc := json.NewEncoder(out)
	s := session{plugin: p}
	for scan.Scan() {
		if response := s.handle(scan.Bytes()); response != nil {
			if err := enc.Encode(response); err != nil {
				return err
			}
		}
	}
	return scan.Err()
}
