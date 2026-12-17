package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServeShow(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	// A state entry whose pid is certainly dead.
	dead := map[string]stateEntry{"app": {PID: 99999999}}
	data, _ := json.Marshal(dead)
	if err := os.WriteFile(statePath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: Config{StateFile: statePath}}
	s.apps = []*App{{ID: "app", Name: "App", Desktop: true}}
	s.byID = map[string]*App{"app": s.apps[0]}

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/show", strings.NewReader(body))
		// readBodyInto reads the Content-Length header (real net/http always
		// populates it; httptest.NewRequest only sets the field).
		req.Header.Set("Content-Length", fmt.Sprint(len(body)))
		rec := httptest.NewRecorder()
		s.serveShow(rec, req)
		return rec
	}

	if rec := post(`{"id":"nope"}`); rec.Code != http.StatusNotFound {
		t.Errorf("unknown id: status %d, want 404", rec.Code)
	}
	rec := post(`{"id":"app"}`)
	var out struct {
		Error string `json:"error"`
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != http.StatusBadRequest || out.Error != "not running" {
		t.Errorf("dead pid: status %d error %q; want 400 \"not running\"", rec.Code, out.Error)
	}
}
