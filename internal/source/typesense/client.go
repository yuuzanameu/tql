// Package typesense is a read-only Typesense client and a source.Source over one
// of its collections. It speaks the HTTP API directly: listing collections and
// reading their schema, and searching with q=* to page through documents in the
// server's own order or sorted by a field. Nothing here ever writes.
package typesense

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultPort is Typesense's own default.
const DefaultPort = 8108

// Config says where a Typesense server is and how to talk to it.
type Config struct {
	Host     string
	Port     int    // 0: DefaultPort
	Protocol string // "http" (the default) or "https"
	Path     string // a prefix when the server sits behind a proxy, e.g. "/typesense"
	APIKey   string

	// Timeout bounds one request (0: 30 seconds).
	Timeout time.Duration
	// HTTP replaces the default client (for tests).
	HTTP *http.Client
	// Dial, if set, opens every connection (to reach the server through an SSH tunnel).
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// Client talks to one server.
type Client struct {
	base string
	key  string
	http *http.Client
}

// fromURL lets Host be a pasted URL ("https://search.example.com", with or without a
// port and path). The URL's scheme and port win over Protocol and Port; a URL that
// names no port means the scheme's own (443, 80), as in a browser, not Port's default.
func fromURL(cfg Config) Config {
	u, err := url.Parse(strings.TrimSpace(cfg.Host))
	if err != nil || u.Hostname() == "" {
		return cfg
	}
	def := map[string]int{"http": 80, "https": 443}[strings.ToLower(u.Scheme)]
	if def == 0 {
		return cfg
	}
	cfg.Host, cfg.Protocol = u.Hostname(), u.Scheme
	if p, err := strconv.Atoi(u.Port()); err == nil {
		cfg.Port = p
	} else if cfg.Port == 0 {
		cfg.Port = def
	}
	if cfg.Path == "" {
		cfg.Path = u.Path
	}
	return cfg
}

// New returns a client for cfg.
func New(cfg Config) *Client {
	cfg = fromURL(cfg)
	proto := strings.ToLower(strings.TrimSpace(cfg.Protocol))
	if proto == "" {
		proto = "http"
	}
	port := cfg.Port
	if port == 0 {
		port = DefaultPort
	}
	path := strings.TrimRight(strings.TrimSpace(cfg.Path), "/")
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	h := cfg.HTTP
	if h == nil {
		timeout := cfg.Timeout
		if timeout <= 0 {
			timeout = 30 * time.Second
		}
		h = &http.Client{Timeout: timeout}
		if cfg.Dial != nil {
			tr := http.DefaultTransport.(*http.Transport).Clone()
			tr.DialContext = cfg.Dial
			tr.Proxy = nil // the tunnel is the way there
			h.Transport = tr
		}
	}
	return &Client{
		base: proto + "://" + net.JoinHostPort(strings.TrimSpace(cfg.Host), strconv.Itoa(port)) + path,
		key:  cfg.APIKey,
		http: h,
	}
}

// Address is where the client connects, without credentials.
func (c *Client) Address() string { return c.base }

// Error is a problem the server reported: its HTTP status and its own message.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("typesense: HTTP %d", e.Status)
	}
	return e.Message
}

// Forbidden reports whether err says the API key may not do that (401 or 403): a
// key that can search but not list or describe collections is common.
func Forbidden(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden)
}

// NotFound reports whether err says the thing is not there.
func NotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

// get sends a GET and decodes the JSON answer into out, numbers kept as written
// (json.Number) so that a 64-bit id is not rounded through a float.
func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	u := c.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-TYPESENSE-API-KEY", c.key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "tql")
	resp, err := c.http.Do(req)
	if err != nil {
		return c.unreachable(ctx, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return c.unreachable(ctx, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var msg struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &msg)
		if msg.Message == "" {
			msg.Message = strings.TrimSpace(http.StatusText(resp.StatusCode))
			if len(body) > 0 && len(body) < 200 && !bytes.ContainsAny(body, "<{") {
				msg.Message = strings.TrimSpace(string(body))
			}
		}
		return &Error{Status: resp.StatusCode, Message: msg.Message}
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("typesense: unreadable answer from %s: %w", c.base, err)
	}
	return nil
}

// unreachable turns a transport failure into something a person can act on.
func (c *Client) unreachable(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return fmt.Errorf("%s did not answer in time", c.base)
	}
	msg := err.Error()
	for _, cut := range []string{"dial tcp ", "dial tcp4 ", "dial tcp6 "} {
		if i := strings.Index(msg, cut); i >= 0 {
			msg = msg[i+len(cut):]
			// "127.0.0.1:8108: connect: connection refused" -> "connection refused"
			if j := strings.LastIndex(msg, ": "); j >= 0 {
				msg = msg[j+2:]
			}
			break
		}
	}
	return fmt.Errorf("cannot reach %s: %s", c.base, msg)
}

// Field is one field of a collection's schema.
type Field struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	Optional  bool   `json:"optional"`
	Facet     bool   `json:"facet"`
	Sort      bool   `json:"sort"`
	Index     *bool  `json:"index"`
	NumDim    int    `json:"num_dim"`
	Reference string `json:"reference"`
}

// Collection is a collection's description.
type Collection struct {
	Name                string  `json:"name"`
	NumDocuments        int64   `json:"num_documents"`
	DefaultSortingField string  `json:"default_sorting_field"`
	EnableNestedFields  bool    `json:"enable_nested_fields"`
	Fields              []Field `json:"fields"`
}

// Collections lists every collection (needs an API key allowed to list them).
func (c *Client) Collections(ctx context.Context) ([]Collection, error) {
	var out []Collection
	if err := c.get(ctx, "/collections", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Collection describes one collection.
func (c *Client) Collection(ctx context.Context, name string) (Collection, error) {
	var out Collection
	err := c.get(ctx, "/collections/"+url.PathEscape(name), nil, &out)
	return out, err
}

// SearchParams is what a page of documents asks for.
type SearchParams struct {
	Offset, Limit int
	SortBy        string   // "year:desc,rating:asc", or "" for the server's own order
	ExcludeFields []string // fields not to send (vectors are huge)
}

// Result is one page of documents.
type Result struct {
	Found        int // documents matching (all of them, for q=*), before any cap
	OutOf        int // documents in the collection
	Docs         []map[string]any
	SearchCutoff bool // the server gave up on the search early: the page may be short
	Offset       int
}

// Search fetches a page with q=*.
func (c *Client) Search(ctx context.Context, collection string, p SearchParams) (Result, error) {
	q := url.Values{}
	q.Set("q", "*")
	q.Set("offset", strconv.Itoa(max(p.Offset, 0)))
	q.Set("limit", strconv.Itoa(p.Limit))
	if p.SortBy != "" {
		q.Set("sort_by", p.SortBy)
	}
	if len(p.ExcludeFields) > 0 {
		q.Set("exclude_fields", strings.Join(p.ExcludeFields, ","))
	}
	var raw struct {
		Found        int  `json:"found"`
		OutOf        int  `json:"out_of"`
		SearchCutoff bool `json:"search_cutoff"`
		Hits         []struct {
			Document map[string]any `json:"document"`
		} `json:"hits"`
	}
	if err := c.get(ctx, "/collections/"+url.PathEscape(collection)+"/documents/search", q, &raw); err != nil {
		return Result{}, err
	}
	r := Result{Found: raw.Found, OutOf: raw.OutOf, SearchCutoff: raw.SearchCutoff, Offset: p.Offset}
	for _, h := range raw.Hits {
		r.Docs = append(r.Docs, h.Document)
	}
	return r, nil
}
