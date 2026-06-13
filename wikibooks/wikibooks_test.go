package wikibooks_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tamnd/wikibooks-cli/wikibooks"
)

func newTestClient(baseURL string) *wikibooks.Client {
	cfg := wikibooks.DefaultConfig()
	cfg.BaseURL = baseURL
	cfg.Rate = 0
	return wikibooks.NewClient(cfg)
}

func TestGetSendsUserAgent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("request carried no User-Agent")
		}
		// return a valid opensearch response
		_, _ = w.Write([]byte(`["test",[],[],[]]`))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	_, err := c.Suggest(context.Background(), "test", 5)
	if err != nil {
		t.Fatal(err)
	}
}

func TestGetRetriesOn503(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`["q",[],[],[]]`))
	}))
	defer srv.Close()

	cfg := wikibooks.DefaultConfig()
	cfg.BaseURL = srv.URL
	cfg.Rate = 0
	cfg.Retries = 5
	c := wikibooks.NewClient(cfg)

	start := time.Now()
	_, err := c.Suggest(context.Background(), "q", 1)
	if err != nil {
		t.Fatal(err)
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Error("retries did not back off")
	}
}

func TestSearch(t *testing.T) {
	payload := map[string]any{
		"query": map[string]any{
			"search": []map[string]any{
				{"title": "Python Programming", "snippet": "A <b>Python</b> book"},
				{"title": "Python Basics", "snippet": "Intro to Python"},
			},
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("list") != "search" {
			t.Errorf("expected list=search, got %q", r.URL.Query().Get("list"))
		}
		b, _ := json.Marshal(payload)
		_, _ = w.Write(b)
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	results, err := c.Search(context.Background(), "python", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	if results[0].Title != "Python Programming" {
		t.Errorf("title = %q", results[0].Title)
	}
	if results[0].Snippet != "A Python book" {
		t.Errorf("snippet = %q (HTML not stripped?)", results[0].Snippet)
	}
	if results[0].URL == "" {
		t.Error("URL must not be empty")
	}
}

func TestBook(t *testing.T) {
	payload := map[string]any{
		"query": map[string]any{
			"pages": map[string]any{
				"12345": map[string]any{
					"title": "Python Programming",
					"revisions": []map[string]any{
						{"*": "== Introduction ==\nThis book teaches Python."},
					},
				},
			},
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("prop") != "revisions" {
			t.Errorf("expected prop=revisions, got %q", r.URL.Query().Get("prop"))
		}
		b, _ := json.Marshal(payload)
		_, _ = w.Write(b)
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	book, err := c.Book(context.Background(), "Python Programming")
	if err != nil {
		t.Fatal(err)
	}
	if book.Title != "Python Programming" {
		t.Errorf("title = %q", book.Title)
	}
	if book.URL == "" {
		t.Error("URL must not be empty")
	}
}

func TestRandom(t *testing.T) {
	payload := map[string]any{
		"query": map[string]any{
			"random": []map[string]any{
				{"title": "Go Programming"},
				{"title": "Calculus"},
			},
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("list") != "random" {
			t.Errorf("expected list=random, got %q", r.URL.Query().Get("list"))
		}
		b, _ := json.Marshal(payload)
		_, _ = w.Write(b)
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	pages, err := c.Random(context.Background(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 {
		t.Fatalf("got %d pages, want 2", len(pages))
	}
	if pages[0].Title != "Go Programming" {
		t.Errorf("title = %q", pages[0].Title)
	}
}

func TestList(t *testing.T) {
	payload := map[string]any{
		"query": map[string]any{
			"categorymembers": []map[string]any{
				{"title": "Python Programming"},
				{"title": "Haskell"},
			},
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("list") != "categorymembers" {
			t.Errorf("expected list=categorymembers, got %q", r.URL.Query().Get("list"))
		}
		b, _ := json.Marshal(payload)
		_, _ = w.Write(b)
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	pages, err := c.List(context.Background(), "Computing", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 {
		t.Fatalf("got %d pages, want 2", len(pages))
	}
	if pages[1].Title != "Haskell" {
		t.Errorf("title = %q", pages[1].Title)
	}
}

func TestSuggest(t *testing.T) {
	payload := []any{
		"py",
		[]string{"Python Programming", "Python Basics"},
		[]string{"A Python book", ""},
		[]string{"https://en.wikibooks.org/wiki/Python_Programming", "https://en.wikibooks.org/wiki/Python_Basics"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("action") != "opensearch" {
			t.Errorf("expected action=opensearch, got %q", r.URL.Query().Get("action"))
		}
		b, _ := json.Marshal(payload)
		_, _ = w.Write(b)
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	results, err := c.Suggest(context.Background(), "py", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	if results[0].Title != "Python Programming" {
		t.Errorf("title = %q", results[0].Title)
	}
	if results[0].URL != "https://en.wikibooks.org/wiki/Python_Programming" {
		t.Errorf("url = %q", results[0].URL)
	}
}
