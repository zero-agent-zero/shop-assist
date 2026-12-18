// Package specsource fetches manufacturer pages and Wikipedia articles for the
// AI that verifies part specs. The AI proposes URLs, so every URL is treated
// as hostile: only allow-listed hosts over https, no user info, no odd ports,
// every redirect re-checked, bodies and text capped.
package specsource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	maxBody      = 2 << 20
	maxRedirects = 3
	maxTitles    = 5
)

// DefaultHosts is the manufacturer allowlist used when Options.Hosts is nil.
// The web spec lookup (internal/specread) searches and cites the same sites.
// Each entry was checked to be the maker's own site; a host's subdomains are
// allowed too. Brands found in stored Digikala parts with no confirmed site
// (Data Plus, Fadak, Awest, 2026-12-11) are left out: their specs come only
// from Digikala's page.
var DefaultHosts = []string{
	// Chip makers
	"amd.com", "intel.com", "nvidia.com",
	// Motherboards and graphics cards
	"asus.com", "msi.com", "gigabyte.com", "asrock.com", "sapphiretech.com", "zotac.com", "xfxforce.com", "pny.com",
	// Memory and storage
	"corsair.com", "kingston.com", "gskill.com", "crucial.com", "micron.com", "samsung.com", "westerndigital.com",
	"wdc.com", "seagate.com", "adata.com", "lexar.com", "patriotmemory.com", "addlink.com.tw", "hiksemitech.com", "kingmax.com", "twinmos.com", "acer.com",
	// Cases, cooling and power
	"seasonic.com", "coolermaster.com", "nzxt.com", "fractal-design.com", "deepcool.com", "noctua.at", "bequiet.com",
	"lian-li.com", "thermaltake.com", "gamdias.com",
	// Iranian makers: Green (Pardis Sanat Sayareh Sabz) and Fater
	"green.ir", "faterco.ir",
}

var (
	// ErrNotAllowed means the URL was refused before any request was made.
	ErrNotAllowed = errors.New("source not allowed")
	// ErrUnavailable means the source could not be read.
	ErrUnavailable = errors.New("source unavailable")
)

// Options configures Sources.
type Options struct {
	Hosts            []string // nil → DefaultHosts
	WikipediaBaseURL string   // e.g. https://en.wikipedia.org
	ProxyURL         string
	AllowHTTP        bool          // staging/tests only
	UserAgent        string        // "shop-assist/1.0 (+<PUBLIC_ORIGIN>)"
	Timeout          time.Duration // default 8s per request
}

// Page is a fetched page reduced to text.
type Page struct{ URL, Title, Text string }

// Sources fetches pages from the allowed sources.
type Sources struct {
	hosts     []string
	wiki      *url.URL
	allowHTTP bool
	ua        string
	http      *http.Client
}

// New builds Sources.
func New(o Options) (*Sources, error) {
	s := &Sources{allowHTTP: o.AllowHTTP, ua: o.UserAgent}
	hosts := o.Hosts
	if hosts == nil {
		hosts = DefaultHosts
	}
	for _, h := range hosts {
		if h = normHost(h); h != "" {
			s.hosts = append(s.hosts, h)
		}
	}
	if o.WikipediaBaseURL != "" {
		w, err := url.Parse(strings.TrimRight(o.WikipediaBaseURL, "/"))
		if err != nil || w.Host == "" || w.User != nil || !s.schemeOK(w.Scheme) {
			return nil, errors.New("specsource: invalid Wikipedia base URL")
		}
		s.wiki = w
	}
	if o.Timeout <= 0 {
		o.Timeout = 8 * time.Second
	}
	if s.ua == "" {
		s.ua = "shop-assist/1.0"
	}
	tr := &http.Transport{}
	if o.ProxyURL != "" {
		pu, err := url.Parse(o.ProxyURL)
		if err != nil || pu.Host == "" {
			return nil, errors.New("specsource: invalid proxy URL")
		}
		switch pu.Scheme {
		case "http", "https":
		default:
			return nil, errors.New("specsource: unsupported proxy scheme")
		}
		tr.Proxy = http.ProxyURL(pu)
	}
	s.http = &http.Client{Transport: tr, Timeout: o.Timeout}
	return s, nil
}

func normHost(h string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
}

func (s *Sources) schemeOK(scheme string) bool {
	return scheme == "https" || (s.allowHTTP && scheme == "http")
}

// basicOK checks the parts every request must satisfy.
func (s *Sources) basicOK(u *url.URL) bool {
	if !s.schemeOK(strings.ToLower(u.Scheme)) || u.User != nil || u.Hostname() == "" {
		return false
	}
	return u.Port() == "" || s.allowHTTP
}

// manufacturerOK reports whether u is an allowed manufacturer page.
func (s *Sources) manufacturerOK(u *url.URL) bool {
	if !s.basicOK(u) {
		return false
	}
	h := normHost(u.Hostname())
	for _, a := range s.hosts {
		if h == a || strings.HasSuffix(h, "."+a) {
			return true
		}
	}
	return false
}

// wikiOK reports whether u stays on the configured Wikipedia host.
func (s *Sources) wikiOK(u *url.URL) bool {
	return s.wiki != nil && s.basicOK(u) &&
		normHost(u.Hostname()) == normHost(s.wiki.Hostname()) && u.Port() == s.wiki.Port()
}

// get fetches u (already checked) following at most maxRedirects redirects,
// each re-checked with ok. It returns the capped body and the final URL.
func (s *Sources) get(ctx context.Context, u *url.URL, ok func(*url.URL) bool, accept string, types ...string) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, ErrNotAllowed
	}
	req.Header.Set("User-Agent", s.ua)
	req.Header.Set("Accept", accept)
	c := *s.http
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) > maxRedirects || !ok(r.URL) {
			return ErrNotAllowed
		}
		return nil
	}
	resp, err := c.Do(req)
	if err != nil {
		if errors.Is(err, ErrNotAllowed) {
			return nil, nil, ErrNotAllowed
		}
		return nil, nil, fmt.Errorf("%w: request failed", ErrUnavailable)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, nil, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		mt, _, err := mime.ParseMediaType(ct)
		if err != nil || !slices.Contains(types, mt) {
			return nil, nil, fmt.Errorf("%w: unsupported content type", ErrUnavailable)
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: read failed", ErrUnavailable)
	}
	return body, resp.Request.URL, nil
}

// FetchPage fetches an allow-listed manufacturer page and returns its text.
func (s *Sources) FetchPage(ctx context.Context, rawURL string) (Page, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || !s.manufacturerOK(u) {
		return Page{}, ErrNotAllowed
	}
	body, final, err := s.get(ctx, u, s.manufacturerOK, "text/html,text/plain;q=0.9", "text/html", "text/plain")
	if err != nil {
		return Page{}, err
	}
	title, text := htmlToText(string(body))
	return Page{URL: final.String(), Title: title, Text: text}, nil
}

func (s *Sources) wikiGet(ctx context.Context, q url.Values) ([]byte, error) {
	if s.wiki == nil {
		return nil, ErrNotAllowed
	}
	u := *s.wiki
	u.Path = strings.TrimRight(u.Path, "/") + "/w/api.php"
	u.RawQuery = q.Encode()
	if !s.wikiOK(&u) {
		return nil, ErrNotAllowed
	}
	body, _, err := s.get(ctx, &u, s.wikiOK, "application/json", "application/json")
	return body, err
}

// SearchWikipedia returns up to five article titles matching query.
func (s *Sources) SearchWikipedia(ctx context.Context, query string) ([]string, error) {
	if strings.TrimSpace(query) == "" {
		return nil, nil
	}
	body, err := s.wikiGet(ctx, url.Values{
		"action": {"query"}, "list": {"search"}, "srsearch": {query},
		"srlimit": {"5"}, "format": {"json"},
	})
	if err != nil {
		return nil, err
	}
	var r struct {
		Error *struct{} `json:"error"`
		Query struct {
			Search []struct {
				Title string `json:"title"`
			} `json:"search"`
		} `json:"query"`
	}
	if json.Unmarshal(body, &r) != nil || r.Error != nil {
		return nil, fmt.Errorf("%w: bad search response", ErrUnavailable)
	}
	var titles []string
	for _, h := range r.Query.Search {
		if h.Title != "" && len(titles) < maxTitles {
			titles = append(titles, h.Title)
		}
	}
	return titles, nil
}

// ReadWikipedia returns the text of one article.
func (s *Sources) ReadWikipedia(ctx context.Context, title string) (Page, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Page{}, ErrNotAllowed
	}
	body, err := s.wikiGet(ctx, url.Values{
		"action": {"parse"}, "page": {title}, "prop": {"text"},
		"format": {"json"}, "formatversion": {"2"}, "redirects": {"1"},
	})
	if err != nil {
		return Page{}, err
	}
	var r struct {
		Parse struct {
			Title string `json:"title"`
			Text  string `json:"text"`
		} `json:"parse"`
	}
	if json.Unmarshal(body, &r) != nil || r.Parse.Text == "" {
		return Page{}, fmt.Errorf("%w: bad article response", ErrUnavailable)
	}
	if r.Parse.Title != "" {
		title = r.Parse.Title
	}
	_, text := htmlToText(r.Parse.Text)
	pageURL := strings.TrimRight(s.wiki.String(), "/") + "/wiki/" + url.PathEscape(strings.ReplaceAll(title, " ", "_"))
	return Page{URL: pageURL, Title: title, Text: text}, nil
}
