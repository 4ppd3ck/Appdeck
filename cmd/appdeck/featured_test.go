package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestBuiltinTemplates(t *testing.T) {
	tpl := builtinTemplates()
	if len(tpl) != 2 {
		t.Fatalf("templates = %d", len(tpl))
	}
	kinds := map[string]bool{}
	for _, c := range tpl {
		if c.Template != "go" && c.Template != "html" {
			t.Errorf("template kind %q unknown", c.Template)
		}
		if c.Source != "" {
			t.Errorf("a template carries no source, %q has %q", c.ID, c.Source)
		}
		kinds[c.Template] = true
	}
	if !kinds["go"] || !kinds["html"] {
		t.Errorf("missing kinds: %v", kinds)
	}
}

func TestSanitizeFeaturedCards(t *testing.T) {
	in := []featuredCard{
		{ID: "ok", Name: "Ok", Source: "https://github.com/x/y", Requires: []string{"go", "quantum"}},
		{ID: "", Name: "No id"},
		{ID: "ok", Name: "Duplicate id"},
		{Name: "No id either"},
		{ID: "bad-source", Name: "B", Source: "ftp://nope"},
	}
	out := sanitizeFeaturedCards(in)
	if len(out) != 1 {
		t.Fatalf("kept %d cards: %+v", len(out), out)
	}
	if out[0].ID != "ok" || len(out[0].Requires) != 1 || out[0].Requires[0] != "go" {
		t.Errorf("sanitize lost fields: %+v", out[0])
	}
}

func TestFeaturedCacheFallback(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "featured-cache.json")
	// Nothing cached and no network answer → empty, no crash.
	cards, err := fetchFeaturedCards(cache)
	if len(cards) != 0 {
		t.Errorf("cards = %v", cards)
	}
	_ = err // the fallback notice is the caller's concern (serveFeatured)
	// A stale cache survives a failed refresh.
	stale := `{"fetchedAt":1,"cards":[{"id":"wHawk","name":"wHawk","source":"https://github.com/4ppd3ck/x","requires":["go"]}]}`
	if err := os.WriteFile(cache, []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	cards, err = fetchFeaturedCards(cache)
	if err == nil {
		t.Error("a stale cache used without network should report the fallback")
	}
	if len(cards) != 1 || cards[0].ID != "wHawk" {
		t.Errorf("stale cache lost: %+v", cards)
	}
}

func TestFeaturedRoute(t *testing.T) {
	dir := t.TempDir()
	a := &App{ID: "wHawk", Name: "wHawk"}
	s := &Server{cfg: Config{DataDir: dir}}
	s.apps = []*App{a}
	s.byID = map[string]*App{"wHawk": a}
	// Seed a fresh cache so the route never touches the network.
	cache := `{"fetchedAt":` + strconv.FormatInt(time.Now().Unix(), 10) + `,"cards":[{"id":"wHawk","name":"wHawk","requires":["go"]}]}`
	if err := os.WriteFile(filepath.Join(dir, "featured-cache.json"), []byte(cache), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.serveFeatured(rec)
	var out struct {
		Templates []featuredCard `json:"templates"`
		Cards     []featuredCard `json:"cards"`
		Tools     map[string]struct {
			Installed bool `json:"installed"`
		} `json:"tools"`
		Installed   map[string]bool `json:"installed"`
		CatalogNote string          `json:"catalogNote"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Templates) != 2 || len(out.Cards) != 1 {
		t.Fatalf("templates=%d cards=%d", len(out.Templates), len(out.Cards))
	}
	if !out.Installed["wHawk"] {
		t.Error("installed map missing the deck's own card")
	}
	tool, ok := out.Tools["go"]
	if !ok {
		t.Fatal("go tool status missing")
	}
	_ = tool // installed-ness depends on the test machine; shape is the contract
}

func TestFeaturedTemplateInstall(t *testing.T) {
	dir := t.TempDir()
	s := &Server{cfg: Config{DataDir: dir, StateFile: filepath.Join(dir, "state.json"), PortsFile: filepath.Join(dir, "ports.json"), AppsFile: filepath.Join(dir, "apps.json"), LogDir: filepath.Join(dir, "logs")}}
	s.apps = []*App{}
	s.byID = map[string]*App{}
	s.inflight = map[string]struct{}{}
	s.keepAlive = map[string]chan struct{}{}
	s.health = map[string]bool{}
	s.lanExposed = map[string]bool{}
	s.hostedListeners = map[string]net.Listener{}
	s.policyOverrides = map[string]policyOverride{}
	s.policyIdle = map[string]time.Time{}
	s.policyLoopStarted = map[string]bool{}
	s.resCache = map[string]appResources{}
	s.resCPULast = map[int]float64{}
	s.permGrants = map[string]permGrant{}
	s.permOnce = map[string][]string{}
	s.busHistory = map[string][]busMessage{}
	s.installNetFetcher()

	body := `{"name":"My Page","template":"html","desc":"test card"}`
	rec := httptest.NewRecorder()
	s.serveFeaturedTemplate(rec, httptest.NewRequest(http.MethodPost, "/api/featured/template", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("template install = %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		ID string `json:"id"`
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	if out.ID != "my-page" {
		t.Errorf("id = %q", out.ID)
	}
	// The folder exists and carries a valid manifest.
	if _, err := os.Stat(filepath.Join(dir, "Apps", "my-page", "app.json")); err != nil {
		t.Fatalf("scaffold missing: %v", err)
	}
	// A second scaffold of the same name refuses (folder non-empty).
	rec = httptest.NewRecorder()
	s.serveFeaturedTemplate(rec, httptest.NewRequest(http.MethodPost, "/api/featured/template", strings.NewReader(body)))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("duplicate scaffold = %d, want 400", rec.Code)
	}
}

func TestFeaturedSortedStable(t *testing.T) {
	cards := []featuredCard{
		{Name: "B", Category: "Tools"},
		{Name: "A", Category: "Tools"},
		{Name: "Z", Category: "Apps"},
	}
	out := featuredSorted(cards)
	if out[0].Name != "Z" || out[1].Name != "A" || out[2].Name != "B" {
		t.Errorf("sort wrong: %+v", out)
	}
}
