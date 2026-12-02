package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gorilla/websocket"
	_ "github.com/lib/pq"
)

const schema = `CREATE TABLE IF NOT EXISTS nn_item (
 kind text NOT NULL, id text NOT NULL, payload jsonb NOT NULL,
 PRIMARY KEY(kind,id))`

const upsertSQL = `INSERT INTO nn_item VALUES ($1,$2,$3) ON CONFLICT(kind,id) DO UPDATE SET payload=excluded.payload`

type message struct {
	Type   int               `json:"type"`
	ID     string            `json:"invocationId"`
	Target string            `json:"target"`
	Args   []json.RawMessage `json:"arguments"`
	Result json.RawMessage   `json:"result"`
}
type wire interface {
	ReadMessage() (int, []byte, error)
	WriteMessage(int, []byte) error
	SetReadDeadline(time.Time) error
	SetWriteDeadline(time.Time) error
}
type session struct {
	conn    wire
	pending [][]byte
	db      *sql.DB
}

func (s *session) read(v any) error {
	if len(s.pending) == 0 {
		s.conn.SetReadDeadline(time.Now().Add(time.Minute))
		typ, b, err := s.conn.ReadMessage()
		if err != nil {
			return err
		}
		if typ != websocket.TextMessage || len(b) == 0 || b[len(b)-1] != 30 {
			return errors.New("invalid SignalR frame")
		}
		s.pending = bytes.Split(b[:len(b)-1], []byte{30})
	}
	b := s.pending[0]
	s.pending = s.pending[1:]
	return json.Unmarshal(b, v)
}
func (s *session) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return s.conn.WriteMessage(websocket.TextMessage, append(b, 30))
}
func (s *session) push(ctx context.Context, raw json.RawMessage) error {
	var batch struct {
		Type  string
		Items []json.RawMessage
	}
	if json.Unmarshal(raw, &batch) != nil || batch.Type != "note" || batch.Items == nil {
		return errors.New("expected note batch")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, item := range batch.Items {
		var fields struct{ ID, Cipher, IV string }
		if json.Unmarshal(item, &fields) != nil || fields.ID == "" || fields.Cipher == "" || fields.IV == "" {
			return errors.New("invalid encrypted note")
		}
		_, err = tx.ExecContext(ctx, upsertSQL, batch.Type, fields.ID, string(item))
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *session) fetch(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, "SELECT payload FROM nn_item WHERE kind='note' ORDER BY id")
	if err != nil {
		return err
	}
	defer rows.Close()
	for count := 1; rows.Next(); count++ {
		var item json.RawMessage
		if err := rows.Scan(&item); err != nil {
			return err
		}
		id := fmt.Sprintf("fetch-%d", count)
		batch := map[string]any{"type": "note", "items": []json.RawMessage{item}, "count": count}
		if err := s.send(map[string]any{"type": 1, "invocationId": id, "target": "SendItems", "arguments": []any{batch}}); err != nil {
			return err
		}
		for {
			var ack message
			if err := s.read(&ack); err != nil {
				return err
			}
			if ack.Type == 6 {
				continue
			}
			if ack.Type != 3 || ack.ID != id || string(ack.Result) != "true" {
				return errors.New("expected SendItems acknowledgment")
			}
			break
		}
	}
	return rows.Err()
}
func (s *session) run(ctx context.Context) {
	var hello struct {
		Protocol string
		Version  int
	}
	if s.read(&hello) != nil {
		return
	}
	if hello.Protocol != "json" || hello.Version != 1 {
		s.send(map[string]string{"error": "expected JSON protocol version 1"})
		return
	}
	if s.send(struct{}{}) != nil {
		return
	}
	for {
		var m message
		if s.read(&m) != nil {
			return
		}
		if m.Type == 6 {
			if s.send(map[string]int{"type": 6}) != nil {
				return
			}
			continue
		}
		if m.Type != 1 || m.ID == "" {
			return
		}
		reply := map[string]any{"type": 3, "invocationId": m.ID}
		var device string
		var err error
		switch {
		case len(m.Args) == 0 || json.Unmarshal(m.Args[0], &device) != nil || device == "":
			err = errors.New("missing device")
		case m.Target == "PushItems" && len(m.Args) == 2:
			err = s.push(ctx, m.Args[1])
			reply["result"] = 1
		case m.Target == "RequestFetch" && len(m.Args) == 1:
			err = s.fetch(ctx)
			reply["result"] = map[string]bool{"synced": true}
		default:
			err = errors.New("unsupported invocation")
		}
		if err != nil {
			log.Print(err)
			delete(reply, "result")
			reply["error"] = "sync invocation failed"
		}
		if s.send(reply) != nil {
			return
		}
	}
}
func handler(db *sql.DB, token string) http.Handler {
	mux := http.NewServeMux()
	registerVersion(mux, "/version", "notesnook-sync")
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if db.PingContext(r.Context()) != nil {
			w.WriteHeader(503)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /hubs/sync/v2", func(w http.ResponseWriter, r *http.Request) {
		if token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "unauthorized", 401)
			return
		}
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetReadLimit(4 << 20)
		(&session{conn: conn, db: db}).run(r.Context())
	})
	root := http.NewServeMux()
	root.Handle("/", mux)
	root.Handle("/sync/", http.StripPrefix("/sync", mux))
	if os.Getenv("DISCOVERY_PREVIEW") == "1" {
		for _, service := range discoveryServices {
			registerVersion(root, service.prefix+service.path, service.id)
		}
	}
	return root
}
func main() {
	url, token := os.Getenv("DATABASE_URL"), os.Getenv("SYNC_TOKEN")
	if url == "" || token == "" {
		log.Fatal("set DATABASE_URL and SYNC_TOKEN")
	}
	db, err := sql.Open("postgres", url)
	if err != nil {
		log.Fatal(err)
	}
	if _, err = db.Exec(schema); err != nil {
		log.Fatal(err)
	}
	if os.Getenv("DISCOVERY_PREVIEW") == "1" {
		for _, service := range discoveryServices {
			mux := http.NewServeMux()
			registerVersion(mux, service.path, service.id)
			preview := &http.Server{Addr: service.addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
			go func() { log.Fatal(preview.ListenAndServe()) }()
		}
	}
	server := http.Server{Addr: "127.0.0.1:5264", Handler: handler(db, token), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
