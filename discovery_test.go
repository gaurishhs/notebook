package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConnectionDiscovery(t *testing.T) {
	t.Setenv("INSTANCE_NAME", "Home lab")
	servers := map[string]http.Handler{"127.0.0.1:5264": handler(nil, "")}
	for _, service := range discoveryServices {
		mux := http.NewServeMux()
		registerVersion(mux, service.path, service.id)
		servers[service.addr] = mux
	}
	for _, tc := range []struct{ port, path, id string }{
		{"5264", "/version", "notesnook-sync"}, {"8264", "/version", "auth"}, {"7264", "/version", "sse"}, {"6264", "/api/version", "monograph"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			srv := servers["127.0.0.1:"+tc.port]
			for _, method := range []string{"OPTIONS", "GET"} {
				req := httptest.NewRequest(method, tc.path, nil)
				req.Header.Set("Origin", "https://app.notesnook.com")
				w := httptest.NewRecorder()
				srv.ServeHTTP(w, req)
				if w.Header().Get("Access-Control-Allow-Origin") != "*" {
					t.Fatal("missing browser CORS header")
				}
				if method == "OPTIONS" {
					if w.Code != 204 {
						t.Fatal(w.Code)
					}
					continue
				}
				var data struct {
					ID, Instance string
					Version      int
				}
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || data.ID != tc.id || data.Instance != "Home lab" || data.Version != 1 {
					t.Fatalf("%d %s", w.Code, w.Body.String())
				}
			}
		})
	}
}

func TestSingleHostname(t *testing.T) {
	t.Setenv("DISCOVERY_PREVIEW", "1")
	h := handler(nil, "secret")
	for path, id := range map[string]string{"/events/version": "sse", "/auth/version": "auth", "/sync/version": "notesnook-sync", "/monograph/api/version": "monograph"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "https://notes.gaurishhs.xyz"+path, nil))
		var data struct {
			ID      string
			Version int
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || data.ID != id || data.Version != 1 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
}
