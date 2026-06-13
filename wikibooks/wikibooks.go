// Package wikibooks is the library behind the wb command line:
// the HTTP client, request shaping, and the typed data models for
// English Wikibooks via the MediaWiki API.
//
// The API is public and requires no key.
package wikibooks

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	defaultBaseURL   = "https://en.wikibooks.org"
	defaultUserAgent = "wb/dev (+https://github.com/tamnd/wikibooks-cli)"
)

// Config holds all constructor parameters for a Client.
type Config struct {
	BaseURL   string
	UserAgent string
	Rate      time.Duration
	Retries   int
	Timeout   time.Duration
}

// DefaultConfig returns sensible defaults for a production client.
func DefaultConfig() Config {
	return Config{
		BaseURL:   defaultBaseURL,
		UserAgent: defaultUserAgent,
		Rate:      200 * time.Millisecond,
		Retries:   5,
		Timeout:   30 * time.Second,
	}
}

// Client talks to the Wikibooks MediaWiki API.
type Client struct {
	http      *http.Client
	baseURL   string
	userAgent string
	rate      time.Duration
	retries   int

	mu   sync.Mutex
	last time.Time
}

// NewClient returns a configured Client.
func NewClient(cfg Config) *Client {
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = defaultUserAgent
	}
	return &Client{
		http:      &http.Client{Timeout: cfg.Timeout},
		baseURL:   strings.TrimRight(cfg.BaseURL, "/"),
		userAgent: cfg.UserAgent,
		rate:      cfg.Rate,
		retries:   cfg.Retries,
	}
}

// apiURL builds the full API endpoint URL.
func (c *Client) apiURL() string {
	return c.baseURL + "/w/api.php"
}

// get fetches a URL with pacing and retries, returning the raw body.
func (c *Client) get(ctx context.Context, rawURL string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, rawURL)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", rawURL, lastErr)
}

func (c *Client) do(ctx context.Context, rawURL string) ([]byte, bool, error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

func (c *Client) pace() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rate <= 0 {
		return
	}
	if wait := c.rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}

func (c *Client) getJSON(ctx context.Context, rawURL string, v any) error {
	body, err := c.get(ctx, rawURL)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("decode %s: %w", rawURL, err)
	}
	return nil
}

// ─── API response wire types ──────────────────────────────────────────────────

type mwSearchResp struct {
	Query struct {
		Search []mwSearchHit `json:"search"`
	} `json:"query"`
}

type mwSearchHit struct {
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
}

type mwRandomResp struct {
	Query struct {
		Random []mwRandomPage `json:"random"`
	} `json:"query"`
}

type mwRandomPage struct {
	Title string `json:"title"`
}

type mwCategoryResp struct {
	Query struct {
		CategoryMembers []mwCategoryMember `json:"categorymembers"`
	} `json:"query"`
}

type mwCategoryMember struct {
	Title string `json:"title"`
}

// OpenSearch response is [query, [titles], [descs], [urls]]
type mwOpenSearch [4]json.RawMessage

// ─── Search ──────────────────────────────────────────────────────────────────

// Search searches Wikibooks for pages matching query.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	params := url.Values{}
	params.Set("action", "query")
	params.Set("list", "search")
	params.Set("srsearch", query)
	params.Set("srlimit", fmt.Sprintf("%d", limit))
	params.Set("format", "json")

	rawURL := c.apiURL() + "?" + params.Encode()
	var resp mwSearchResp
	if err := c.getJSON(ctx, rawURL, &resp); err != nil {
		return nil, err
	}

	out := make([]SearchResult, 0, len(resp.Query.Search))
	for _, h := range resp.Query.Search {
		out = append(out, SearchResult{
			Title:   h.Title,
			Snippet: stripHTML(h.Snippet),
			URL:     c.pageURL(h.Title),
		})
	}
	return out, nil
}

// ─── Book ────────────────────────────────────────────────────────────────────

// Book fetches a single Wikibooks page by title and returns it as a Book.
func (c *Client) Book(ctx context.Context, title string) (Book, error) {
	params := url.Values{}
	params.Set("action", "query")
	params.Set("prop", "revisions")
	params.Set("rvprop", "content")
	params.Set("titles", title)
	params.Set("format", "json")

	rawURL := c.apiURL() + "?" + params.Encode()

	var resp struct {
		Query struct {
			Pages map[string]struct {
				Title     string `json:"title"`
				Revisions []struct {
					Content string `json:"*"`
				} `json:"revisions"`
				Missing string `json:"missing"`
			} `json:"pages"`
		} `json:"query"`
	}
	if err := c.getJSON(ctx, rawURL, &resp); err != nil {
		return Book{}, err
	}

	for _, page := range resp.Query.Pages {
		if page.Missing == "" && len(page.Revisions) > 0 {
			content := stripWikitext(page.Revisions[0].Content)
			snippet := firstSentence(content)
			return Book{
				Title:   page.Title,
				URL:     c.pageURL(page.Title),
				Snippet: snippet,
			}, nil
		}
		return Book{}, fmt.Errorf("page %q not found", title)
	}
	return Book{}, fmt.Errorf("page %q not found", title)
}

// ─── Random ──────────────────────────────────────────────────────────────────

// Random returns a list of random Wikibooks pages.
func (c *Client) Random(ctx context.Context, limit int) ([]Book, error) {
	params := url.Values{}
	params.Set("action", "query")
	params.Set("list", "random")
	params.Set("rnnamespace", "0")
	params.Set("rnlimit", fmt.Sprintf("%d", limit))
	params.Set("format", "json")

	rawURL := c.apiURL() + "?" + params.Encode()
	var resp mwRandomResp
	if err := c.getJSON(ctx, rawURL, &resp); err != nil {
		return nil, err
	}

	out := make([]Book, 0, len(resp.Query.Random))
	for _, p := range resp.Query.Random {
		out = append(out, Book{
			Title:   p.Title,
			URL:     c.pageURL(p.Title),
			Snippet: "",
		})
	}
	return out, nil
}

// ─── List (category members) ─────────────────────────────────────────────────

// List returns pages from a category.
func (c *Client) List(ctx context.Context, category string, limit int) ([]Book, error) {
	params := url.Values{}
	params.Set("action", "query")
	params.Set("list", "categorymembers")
	params.Set("cmtitle", "Category:"+category)
	params.Set("cmlimit", fmt.Sprintf("%d", limit))
	params.Set("format", "json")

	rawURL := c.apiURL() + "?" + params.Encode()
	var resp mwCategoryResp
	if err := c.getJSON(ctx, rawURL, &resp); err != nil {
		return nil, err
	}

	out := make([]Book, 0, len(resp.Query.CategoryMembers))
	for _, m := range resp.Query.CategoryMembers {
		out = append(out, Book{
			Title:   m.Title,
			URL:     c.pageURL(m.Title),
			Snippet: "",
		})
	}
	return out, nil
}

// ─── Suggest ─────────────────────────────────────────────────────────────────

// Suggest returns autocomplete suggestions for a search prefix.
func (c *Client) Suggest(ctx context.Context, prefix string, limit int) ([]SearchResult, error) {
	params := url.Values{}
	params.Set("action", "opensearch")
	params.Set("search", prefix)
	params.Set("limit", fmt.Sprintf("%d", limit))
	params.Set("format", "json")

	rawURL := c.apiURL() + "?" + params.Encode()
	body, err := c.get(ctx, rawURL)
	if err != nil {
		return nil, err
	}

	// opensearch returns [query, [titles], [descriptions], [urls]]
	var raw []json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("decode opensearch: %w", err)
	}
	if len(raw) < 4 {
		return nil, nil
	}

	var titles, descs, urls []string
	if err := json.Unmarshal(raw[1], &titles); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw[2], &descs); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw[3], &urls); err != nil {
		return nil, err
	}

	out := make([]SearchResult, 0, len(titles))
	for i, title := range titles {
		sr := SearchResult{Title: title}
		if i < len(descs) {
			sr.Snippet = descs[i]
		}
		if i < len(urls) {
			sr.URL = urls[i]
		} else {
			sr.URL = c.pageURL(title)
		}
		out = append(out, sr)
	}
	return out, nil
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func (c *Client) pageURL(title string) string {
	return c.baseURL + "/wiki/" + url.PathEscape(strings.ReplaceAll(title, " ", "_"))
}

// stripHTML removes HTML tags and unescapes common entities.
func stripHTML(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	out := b.String()
	out = strings.ReplaceAll(out, "&amp;", "&")
	out = strings.ReplaceAll(out, "&lt;", "<")
	out = strings.ReplaceAll(out, "&gt;", ">")
	out = strings.ReplaceAll(out, "&quot;", `"`)
	out = strings.ReplaceAll(out, "&#39;", "'")
	out = strings.ReplaceAll(out, "&apos;", "'")
	out = strings.ReplaceAll(out, "&nbsp;", " ")
	return strings.TrimSpace(out)
}

// stripWikitext removes the most common wikitext markup from a string,
// using only stdlib (no golang.org/x/net/html).
func stripWikitext(s string) string {
	var b strings.Builder
	i := 0
	n := len(s)
	for i < n {
		// skip templates {{ ... }}
		if i+1 < n && s[i] == '{' && s[i+1] == '{' {
			depth := 0
			for i < n {
				if i+1 < n && s[i] == '{' && s[i+1] == '{' {
					depth++
					i += 2
					continue
				}
				if i+1 < n && s[i] == '}' && s[i+1] == '}' {
					depth--
					i += 2
					if depth == 0 {
						break
					}
					continue
				}
				i++
			}
			continue
		}
		// skip [[File:...]] and keep text of [[link|text]] or [[link]]
		if i+1 < n && s[i] == '[' && s[i+1] == '[' {
			i += 2
			start := i
			depth := 1
			for i < n {
				if i+1 < n && s[i] == '[' && s[i+1] == '[' {
					depth++
					i += 2
					continue
				}
				if i+1 < n && s[i] == ']' && s[i+1] == ']' {
					depth--
					i += 2
					if depth == 0 {
						break
					}
					continue
				}
				i++
			}
			inner := s[start : i-2]
			if strings.HasPrefix(inner, "File:") || strings.HasPrefix(inner, "Image:") || strings.HasPrefix(inner, "Category:") {
				continue
			}
			if idx := strings.LastIndex(inner, "|"); idx >= 0 {
				b.WriteString(inner[idx+1:])
			} else {
				b.WriteString(inner)
			}
			continue
		}
		// skip [external url text] links
		if s[i] == '[' {
			j := i + 1
			for j < n && s[j] != ']' {
				j++
			}
			inner := s[i+1 : j]
			// if it starts with http, extract text after first space
			if strings.HasPrefix(inner, "http://") || strings.HasPrefix(inner, "https://") {
				if sp := strings.Index(inner, " "); sp >= 0 {
					b.WriteString(inner[sp+1:])
				}
			} else {
				b.WriteString(inner)
			}
			i = j + 1
			continue
		}
		// strip HTML-style tags
		if s[i] == '<' {
			j := i + 1
			for j < n && s[j] != '>' {
				j++
			}
			i = j + 1
			continue
		}
		// skip wiki headings markup (leading = signs on a line)
		if s[i] == '=' {
			j := i
			for j < n && s[j] == '=' {
				j++
			}
			// skip to matching closing = on same line
			k := j
			for k < n && s[k] != '\n' {
				k++
			}
			i = k
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	out := b.String()
	// collapse runs of whitespace
	var result strings.Builder
	prevSpace := false
	for _, r := range out {
		if r == '\n' || r == '\t' || r == '\r' {
			r = ' '
		}
		if r == ' ' {
			if !prevSpace {
				result.WriteRune(r)
			}
			prevSpace = true
		} else {
			result.WriteRune(r)
			prevSpace = false
		}
	}
	return strings.TrimSpace(result.String())
}

// firstSentence returns the first sentence (up to ~200 chars) of s.
func firstSentence(s string) string {
	if len(s) > 200 {
		if idx := strings.IndexByte(s[:200], '.'); idx >= 0 {
			return strings.TrimSpace(s[:idx+1])
		}
		return s[:200] + "..."
	}
	return s
}
