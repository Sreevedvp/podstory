package protocol

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func examples(t *testing.T, kind string) map[string][]byte {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "..", "..", "protocol", "examples", kind, "*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no %s examples found: %v", kind, err)
	}
	files := map[string][]byte{}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(path)] = data
	}
	return files
}

func sameJSON(t *testing.T, want []byte, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	if json.Unmarshal(want, &a) != nil || json.Unmarshal(data, &b) != nil || !reflect.DeepEqual(a, b) {
		t.Errorf("got  %s\nwant %s", data, want)
	}
}

func TestClientExamples(t *testing.T) {
	for name, data := range examples(t, "client") {
		t.Run(name, func(t *testing.T) {
			message, err := DecodeClient(data)
			if err != nil {
				t.Fatal(err)
			}
			sameJSON(t, data, message)
		})
	}
}

func TestInvalidExamples(t *testing.T) {
	for name, data := range examples(t, "invalid") {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeClient(data); err == nil {
				t.Errorf("accepted %s", data)
			}
		})
	}
}

func TestServerExamples(t *testing.T) {
	for name, data := range examples(t, "server") {
		t.Run(name, func(t *testing.T) {
			var message ServerMessage
			if err := json.Unmarshal(data, &message); err != nil {
				t.Fatal(err)
			}
			sameJSON(t, data, message)
		})
	}
}

func TestLongIDIsNotEchoed(t *testing.T) {
	message, err := DecodeClient([]byte(`{"v":1,"type":"unsubscribe","id":"` + strings.Repeat("x", 65) + `"}`))
	if err == nil || message.ID != "" {
		t.Errorf("got id %q, error %v", message.ID, err)
	}
}
