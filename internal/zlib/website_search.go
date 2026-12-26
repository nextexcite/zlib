package zlib

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

const maxSearchHTML = 8 << 20

// Website searches use only the configured origin's normal session jar.
// Never replay EAPI headers, fetch a card URL or send a search to a different
// mirror. Returned URLs can include session-specific parameters.
func (c *Client) websitePage(ctx context.Context, path string, values url.Values) (*html.Node, error) {
	origin, err := url.Parse(c.domain)
	if err != nil || origin.User != nil || origin.Host == "" || origin.Path != "" || (origin.Scheme != "https" && origin.Scheme != "http") {
		return nil, ErrNoDomain
	}
	target := *origin
	target.Path, target.RawQuery = path, values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, ErrNoDomain
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Accept", "text/html")
	client := *c.httpClient
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		// A website redirect to a login, demo, or unrelated page should
		// never look like a successful query. Allow trailing-slash redirects.
		if len(via) >= maxRedirects {
			return ErrRedirectLoop
		}
		if next.URL.User != nil || !sameOrigin(origin, next.URL) {
			return http.ErrUseLastResponse
		}
		redirectQuery, err := url.ParseQuery(next.URL.RawQuery)
		if err != nil || redirectQuery.Encode() != target.RawQuery ||
			strings.TrimSuffix(next.URL.Path, "/") != strings.TrimSuffix(target.Path, "/") {
			return http.ErrUseLastResponse
		}
		next.Header.Del("Referer")
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, ErrRedirectLoop) {
			return nil, ErrRedirectLoop
		}
		return nil, errors.New("zlibrary: website search request failed")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSearchHTML+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("zlibrary: could not read website search")
	}
	if len(body) > maxSearchHTML {
		return nil, fmt.Errorf("%w: website search response too large", ErrParseFailed)
	}
	if isBotProtectionResponse(resp.StatusCode, resp.Header, body) {
		return nil, ErrBotProtection
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, ErrWebsiteLogin
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if redirect, err := resp.Location(); err == nil && strings.HasPrefix(redirect.Path, "/login") {
			return nil, ErrWebsiteLogin
		}
		return nil, &HTTPStatusError{StatusCode: resp.StatusCode, URL: origin.Scheme + "://" + origin.Host}
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, ErrParseFailed
	}
	return doc, nil
}

// Resolve a category's localized slug from its actual search form. Only use
// the path after checking the exact ID and rejecting all additional segments.
var categoryAction = regexp.MustCompile(`^/category/([0-9]+)/([^/\\?#]+)/s/$`)

func (c *Client) categoryPath(ctx context.Context, id string) (string, error) {
	doc, err := c.websitePage(ctx, "/category/"+id, nil)
	if err != nil {
		return "", err
	}
	for n := range websiteElements(doc) {
		if n.Data != "form" || attr(n, "id") != "searchForm" {
			continue
		}
		u, err := url.Parse(attr(n, "action"))
		if err != nil || u.IsAbs() || u.Host != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			break
		}
		m := categoryAction.FindStringSubmatch(u.Path)
		if len(m) == 3 && m[1] == id && m[2] != "." && m[2] != ".." && !strings.Contains(m[2], "%") {
			return u.Path, nil
		}
		break
	}
	return "", fmt.Errorf("%w: category search form not found", ErrParseFailed)
}

func (c *Client) searchWebsite(ctx context.Context, query string, page int, o SearchOptions) (SearchResult, error) {
	values := url.Values{"page": {strconv.Itoa(page)}}
	var path string
	switch o.Scope {
	case ScopeWebsite:
		path = "/s/"
		if o.ContentType == ContentArticle {
			query = articleQuery(query)
			values.Set("content_type", "article")
		} else {
			values.Set("content_type", "book")
		}
		values.Set("q", query)
		setSearchFilters(values, o)
	case ScopeFullText:
		path = "/fulltext/"
		values.Set("q", query)
		values.Set("type", "words")
		if o.Phrase {
			values.Set("type", "phrase")
		}
		setSearchFilters(values, o)
	case ScopeCategories:
		path, values = "/categories", nil
	case ScopeCategory:
		var err error
		path, err = c.categoryPath(ctx, o.Category)
		if err != nil {
			return SearchResult{}, err
		}
		values.Set("q", query)
		setSearchFilters(values, o)
	case ScopeBooklists:
		path = "/booklists"
		values.Set("searchQuery", query)
	case ScopeRequests, ScopeMyRequests:
		path = "/requests"
		if o.Scope == ScopeMyRequests {
			path = "/requests/my/active"
		}
		values.Set("s", query)
	case ScopeUploads:
		path = "/users/uploads"
	case ScopeAlerts:
		path = "/users/zalerts"
	default:
		return SearchResult{}, ErrUnsupported
	}
	doc, err := c.websitePage(ctx, path, values)
	if err != nil {
		return SearchResult{}, err
	}
	out, err := parseWebsiteSearch(doc, o.Scope, query, page)
	if err != nil || o.Scope != ScopeWebsite {
		return out, err
	}
	kind := o.ContentType
	if kind == "" {
		kind = ContentBook
	}
	// Never report a default book page as a successful article search.
	if activeWebsiteCatalog(doc) != kind {
		return SearchResult{}, fmt.Errorf("%w: unexpected website catalog", ErrParseFailed)
	}
	for i := range out.Books {
		b := &out.Books[i]
		b.ContentType = kind
		// The website puts the article DOI in the card's ISBN attribute.
		if kind == ContentArticle && doiSyntax.MatchString(b.ISBN) {
			b.DOI, b.ISBN = b.ISBN, ""
		}
	}
	return out, nil
}
