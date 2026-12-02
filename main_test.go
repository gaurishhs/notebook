package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type memoryWire struct{ input, output [][]byte }

func (w *memoryWire) ReadMessage() (int, []byte, error) {
	if len(w.input) == 0 {
		return 0, nil, io.EOF
	}
	b := w.input[0]
	w.input = w.input[1:]
	return 1, b, nil
}
func (w *memoryWire) WriteMessage(_ int, b []byte) error { w.output = append(w.output, b); return nil }
func (*memoryWire) SetReadDeadline(time.Time) error      { return nil }
func (*memoryWire) SetWriteDeadline(time.Time) error     { return nil }
func TestProtocol(t *testing.T) {
	for _, tc := range []struct {
		input   string
		replies []string
	}{
		{`{"protocol":"json","version":1}` + "\x1e" + `{"type":6}` + "\x1e", []string{"{}", `{"type":6}`}},
		{`{"protocol":"messagepack","version":1}` + "\x1e", []string{`{"error":"expected JSON protocol version 1"}`}},
		{"invalid", nil},
	} {
		w := memoryWire{input: [][]byte{[]byte(tc.input)}}
		(&session{conn: &w}).run(context.Background())
		if len(w.output) != len(tc.replies) {
			t.Fatalf("unexpected replies %q", w.output)
		}
		for i, want := range tc.replies {
			if string(w.output[i]) != want+"\x1e" {
				t.Fatalf("got %q", w.output[i])
			}
		}
	}
}
func TestUnauthorized(t *testing.T) {
	w := httptest.NewRecorder()
	handler(nil, "secret").ServeHTTP(w, httptest.NewRequest("GET", "/hubs/sync/v2", nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}

func TestTwoDevices(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires disposable TEST_DATABASE_URL")
	}
	db, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler(db, "secret"))
	defer srv.Close()
	connect := func() *websocket.Conn {
		c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/hubs/sync/v2", http.Header{"Authorization": []string{"Bearer secret"}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	exchange := func(c *websocket.Conn, request string) map[string]json.RawMessage {
		t.Helper()
		if err := c.WriteMessage(1, []byte(request+"\x1e")); err != nil {
			t.Fatal(err)
		}
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, data, err := c.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err = json.Unmarshal(bytes.TrimSuffix(data, []byte{30}), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	a, b := connect(), connect()
	for _, c := range []*websocket.Conn{a, b} {
		if len(exchange(c, `{"protocol":"json","version":1}`)) != 0 {
			t.Fatal("handshake failed")
		}
	}
	push := `{"type":1,"invocationId":"1","target":"PushItems","arguments":["device-a",{"type":"note","items":[{"id":"test-note","iv":"sample","cipher":"opaque"}]}]}`
	for i := 0; i < 2; i++ {
		if string(exchange(a, push)["result"]) != "1" {
			t.Fatal("push failed")
		}
	}
	fetch := `{"type":1,"invocationId":"2","target":"RequestFetch","arguments":["device-b"]}`
	first := exchange(b, fetch)
	if string(first["target"]) != `"SendItems"` || !bytes.Contains(first["arguments"], []byte(`"cipher":"opaque"`)) {
		t.Fatalf("unexpected fetch %s", first["arguments"])
	}
	ack := `{"type":3,"invocationId":` + string(first["invocationId"]) + `,"result":true}`
	if string(exchange(b, ack)["result"]) != `{"synced":true}` {
		t.Fatal("fetch completion failed")
	}
}
