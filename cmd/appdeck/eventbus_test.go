package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newBusTestServer(t *testing.T) *Server {
	t.Helper()
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	s.busHistory = make(map[string][]busMessage)
	return s
}

func TestBusPublishFanout(t *testing.T) {
	s := newBusTestServer(t)
	got, un := s.busSubscribe([]string{"security/alerts"})
	defer un()
	all, unAll := s.busSubscribe(nil) // wildcard
	defer unAll()
	other, unOther := s.busSubscribe([]string{"deck/updates"})
	defer unOther()

	n := s.busPublish(busMessage{Topic: "security/alerts", Type: "threat", Data: json.RawMessage(`{"pid":42}`)})
	if n != 2 {
		t.Errorf("delivered %d, want 2 (topic + wildcard)", n)
	}
	select {
	case m := <-got.ch:
		if m.Topic != "security/alerts" || m.Type != "threat" || m.TS == 0 {
			t.Errorf("topic sub got %+v", m)
		}
	case <-time.After(time.Second):
		t.Fatal("topic sub got nothing")
	}
	select {
	case m := <-all.ch:
		if m.Topic != "security/alerts" {
			t.Errorf("wildcard sub got %+v", m)
		}
	case <-time.After(time.Second):
		t.Fatal("wildcard sub got nothing")
	}
	// The other topic's subscriber stays quiet.
	select {
	case m := <-other.ch:
		t.Errorf("unrelated sub got %+v", m)
	case <-time.After(200 * time.Millisecond):
	}
	// History replays for late subscribers.
	hist := s.busHistoryFor([]string{"security/alerts"})
	if len(hist) != 1 {
		t.Errorf("history = %d", len(hist))
	}
	late, unLate := s.busSubscribe([]string{"security/alerts"})
	defer unLate()
	_ = late
}

func TestBusSubscribeUnregister(t *testing.T) {
	s := newBusTestServer(t)
	sub, un := s.busSubscribe([]string{"t"})
	un()
	s.busPublish(busMessage{Topic: "t"})
	select {
	case m := <-sub.ch:
		t.Errorf("unregistered sub still got %+v", m)
	default:
	}
	if n := s.busPublish(busMessage{Topic: "t"}); n != 0 {
		t.Errorf("no subscribers, delivered %d", n)
	}
}

func TestBusPublishRoute(t *testing.T) {
	s := newBusTestServer(t)
	sub, un := s.busSubscribe([]string{"deck/updates"})
	defer un()
	body := `{"topic":"deck/updates","type":"notice","source":"wHawk","data":{"msg":"hi"}}`
	rec := httptest.NewRecorder()
	s.serveBusPublish(rec, httptest.NewRequest(http.MethodPost, "/api/bus/publish", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("publish = %d: %s", rec.Code, rec.Body.String())
	}
	select {
	case m := <-sub.ch:
		if m.Source != "wHawk" || m.Type != "notice" {
			t.Errorf("routed message wrong: %+v", m)
		}
	case <-time.After(time.Second):
		t.Fatal("route did not fan out")
	}
	// Bad topics are named 400s.
	for _, bad := range []string{
		`{"topic":"","type":"x"}`,
		`{"topic":"has space","type":"x"}`,
		`{"topic":"a","type":"x"}`,
	} {
		_ = bad // "a" is legal — only the first two are bad; see below
	}
	for _, bad := range []string{`{"topic":"","type":"x"}`, `{"topic":"has space","type":"x"}`, `not json`} {
		rec := httptest.NewRecorder()
		s.serveBusPublish(rec, httptest.NewRequest(http.MethodPost, "/api/bus/publish", strings.NewReader(bad)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad body %q → %d", bad, rec.Code)
		}
	}
}

func TestBusTopicsRoute(t *testing.T) {
	s := newBusTestServer(t)
	_, un := s.busSubscribe([]string{"a", "b"})
	defer un()
	s.busPublish(busMessage{Topic: "a"})
	s.busPublish(busMessage{Topic: "a"})
	rec := httptest.NewRecorder()
	s.serveBusTopics(rec)
	var out struct {
		Topics map[string]struct {
			Events      int `json:"events"`
			Subscribers int `json:"subscribers"`
		} `json:"topics"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Topics["a"].Events != 2 || out.Topics["a"].Subscribers != 1 || out.Topics["b"].Subscribers != 1 {
		t.Errorf("topics = %+v", out.Topics)
	}
}

func TestBusSSEStream(t *testing.T) {
	s := newBusTestServer(t)
	srv := httptest.NewServer(s)
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/bus/events?topics=deck/x", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content-type = %s", ct)
	}
	// Publish after the subscription exists; the stream must carry it.
	s.busPublish(busMessage{Topic: "deck/x", Type: "hello"})
	deadline := time.Now().Add(5 * time.Second)
	sc := bufio.NewScanner(resp.Body)
	found := false
	for sc.Scan() && time.Now().Before(deadline) {
		line := sc.Text()
		if strings.HasPrefix(line, "data: ") && strings.Contains(line, `"hello"`) {
			found = true
			break
		}
	}
	if !found {
		t.Error("the live event never arrived on the SSE stream")
	}
}

func TestChildEnvBusURL(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir(), Port: 9090}}
	a := &App{ID: "alpha", Port: 8123}
	env := map[string]string{}
	for _, kv := range s.childEnv(a, "") {
		i := strings.Index(kv, "=")
		env[kv[:i]] = kv[i+1:]
	}
	if env["APPDECK_BUS_URL"] != "http://127.0.0.1:9090" {
		t.Errorf("APPDECK_BUS_URL = %q", env["APPDECK_BUS_URL"])
	}
	if env["APPDECK_PERMISSIONS"] != "" {
		t.Errorf("permission-less app got %q", env["APPDECK_PERMISSIONS"])
	}
}
