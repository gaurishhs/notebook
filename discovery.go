package main

import (
	"encoding/json"
	"net/http"
	"os"
)

// The official clients probe each base URL before saving their server settings.
func registerVersion(mux *http.ServeMux, path, id string) {
	instance := os.Getenv("INSTANCE_NAME")
	if instance == "" {
		instance = "Notesnook Go (development)"
	}
	version := struct {
		ID       string `json:"id"`
		Version  int    `json:"version"`
		Instance string `json:"instance"`
	}{id, 1, instance}

	respond := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Cache-Control, Pragma")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(version)
	}
	mux.HandleFunc("GET "+path, respond)
	mux.HandleFunc("OPTIONS "+path, respond)
}

var discoveryServices = []struct{ id, path, addr, prefix string }{
	{"auth", "/version", "127.0.0.1:8264", "/auth"},
	{"sse", "/version", "127.0.0.1:7264", "/events"},
	{"monograph", "/api/version", "127.0.0.1:6264", "/monograph"},
}
