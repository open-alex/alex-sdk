package sdk

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// This fixture describes only the local adapter. The event tool itself must
// pass a cursor through unchanged, even when the cursor is not a number.
func TestOpaqueCursor(t *testing.T) {
	frames := exchange(t, &stub{}, hello, ready,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"events_next","arguments":{"protocol":"0.1","cursor":"a/7:Z=="}}}`)
	if len(frames) != 2 || len(frames[1].Result.Content) != 1 {
		t.Fatalf("events_next: %+v", frames)
	}
	var page Page
	err := json.Unmarshal([]byte(frames[1].Result.Content[0].Text), &page)
	if err != nil || page != (Page{Protocol: Version, Next: "a/7:Z=="}) {
		t.Fatalf("cursor round trip: %+v, %v", page, err)
	}
}

func TestWakeVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/wake1.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Events            []object
		Online, Reconnect []object
	}
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Events) != 2 {
		t.Fatalf("bad wake/1 fixture: %v", err)
	}
	// Map encoding sorts keys. Keep the trailing LF and literal <, > and &.
	var sum [sha256.Size]byte
	cut := func(end int) object {
		return object{"v": 1.0, "op": "cut", "binding": "alpha", "epoch": "0123456789abcdef0123456789abcdef",
			"end": float64(end), "digest": hex.EncodeToString(sum[:])}
	}
	watch := object{"v": 1.0, "op": "watch", "binding": "alpha"}
	online := []object{watch, cut(0), {"v": 1.0, "op": "wake", "tag": "1"}, {"v": 1.0, "op": "head", "binding": "alpha"}}
	for i, e := range v.Events {
		var buf bytes.Buffer
		buf.Write(sum[:])
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(e); err != nil {
			t.Fatal(err)
		}
		sum = sha256.Sum256(buf.Bytes())
		if i == 0 {
			online = append(online, cut(1))
		}
	}
	if !reflect.DeepEqual(v.Online, online) || !reflect.DeepEqual(v.Reconnect, []object{watch, cut(2)}) {
		t.Fatalf("unexpected wake sequence or prefix: %+v", v)
	}
}
