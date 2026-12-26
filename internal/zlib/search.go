package zlib

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type SearchScope string

const (
	ScopeCatalog    SearchScope = "catalog"
	ScopeWebsite    SearchScope = "website"
	ScopeFullText   SearchScope = "fulltext"
	ScopeCategory   SearchScope = "category"
	ScopeCategories SearchScope = "categories"
	ScopeBooklists  SearchScope = "booklists"
	ScopeRequests   SearchScope = "requests"
	ScopeMyRequests SearchScope = "my-requests"
	ScopeUploads    SearchScope = "uploads"
	ScopeAlerts     SearchScope = "alerts"
)

// Metadata scopes support field prefixes, exclusions and strict checking.
func (s SearchScope) Metadata() bool {
	return s == "" || s == ScopeCatalog || s == ScopeWebsite || s == ScopeCategory
}

func (s SearchScope) Records() bool {
	switch s {
	case ScopeCategories, ScopeBooklists, ScopeRequests, ScopeMyRequests, ScopeAlerts:
		return true
	}
	return false
}

var categoryNumber = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)

// ValidateSearch checks combinations before making any request. A website
// search must never silently fall back to a metadata search.
func (o SearchOptions) ValidateSearch(query string) error {
	if strings.TrimSpace(query) == "" && o.Scope != ScopeCategories {
		return ErrEmptyQuery
	}
	if err := o.Validate(); err != nil {
		return err
	}
	if o.Phrase && len(strings.Fields(query)) < 2 {
		return ErrPhraseMinWords
	}
	return nil
}

// Validate checks filter combinations before an interactive query is entered.
func (o SearchOptions) Validate() error {
	switch o.ContentType {
	case "", ContentBook, ContentArticle, ContentBoth:
	default:
		return fmt.Errorf("zlibrary: unknown content type %q", o.ContentType)
	}
	if o.Scope != "" && o.Scope != ScopeCatalog && o.Scope != ScopeWebsite && o.ContentType != "" && o.ContentType != ContentBook {
		return errors.New("zlibrary: website scopes require the book catalog")
	}
	if o.Scope == ScopeCategory {
		if !categoryNumber.MatchString(o.Category) {
			return errors.New("zlibrary: choose a numeric category ID from --scope categories")
		}
	} else if o.Category != "" {
		return errors.New("zlibrary: category ID requires the category scope")
	}
	if o.Phrase && o.Scope != ScopeFullText {
		return errors.New("zlibrary: phrase mode requires full-text search")
	}
	switch o.Scope {
	case "", ScopeCatalog, ScopeWebsite, ScopeCategory:
	case ScopeFullText:
		if o.Strict {
			return errors.New("zlibrary: metadata verification cannot check book contents")
		}
	case ScopeCategories, ScopeBooklists, ScopeRequests, ScopeMyRequests, ScopeUploads, ScopeAlerts:
		if o.FromYear != 0 || o.ToYear != 0 || len(o.Extensions) > 0 || len(o.Languages) > 0 || o.Order != "" || o.Exact || o.Strict {
			return fmt.Errorf("zlibrary: %s does not accept catalog filters", o.Scope)
		}
	default:
		return fmt.Errorf("zlibrary: unknown search scope %q", o.Scope)
	}
	return nil
}

func (c *Client) Search(query string, page, count int, opts *SearchOptions) (SearchResult, error) {
	return c.SearchContext(context.Background(), query, page, count, opts)
}

// SearchContext is Search with cancellation support.
func (c *Client) SearchContext(ctx context.Context, query string, page, count int, opts *SearchOptions) (SearchResult, error) {
	if !c.loggedIn {
		return SearchResult{}, ErrNotLoggedIn
	}
	var o SearchOptions
	if opts != nil {
		o = *opts
	}
	if err := o.ValidateSearch(query); err != nil {
		return SearchResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	if count <= 0 {
		count = 10
	}
	count, page = min(count, 50), max(page, 1)
	if o.ContentType == ContentBoth {
		return c.searchBoth(ctx, query, page, count, o)
	}
	var result SearchResult
	var err error
	if o.Scope == "" || o.Scope == ScopeCatalog {
		result, err = c.searchEAPIContext(ctx, query, page, count, &o)
	} else {
		result, err = c.searchWebsite(ctx, query, page, o)
	}
	if err != nil {
		return SearchResult{}, err
	}
	if o.Scope.Metadata() {
		if o.ContentType == ContentArticle {
			query = articleQuery(query)
		}
		result.checkMatches(query, o.Strict)
	}
	if o.Scope != "" && o.Scope != ScopeCatalog {
		result.limitWebsitePage(o.Scope, count)
	}
	return result, nil
}

// Each catalog has its own ranking and page count. Fetch the same page from
// both, keeping the groups stable even when one mirror response is empty.
func (c *Client) searchBoth(ctx context.Context, query string, page, count int, o SearchOptions) (SearchResult, error) {
	out := SearchResult{Books: []Book{}, Page: page}
	var failures []error
	for _, kind := range []ContentType{ContentBook, ContentArticle} {
		o.ContentType = kind
		result, err := c.SearchContext(ctx, query, page, count, &o)
		if err != nil {
			if ctx.Err() != nil {
				return SearchResult{}, ctx.Err()
			}
			if errors.Is(err, ErrSessionExpired) || errors.Is(err, ErrNotLoggedIn) {
				return SearchResult{}, err
			}
			failures = append(failures, fmt.Errorf("%s: %w", kind, err))
			out.Catalogs = append(out.Catalogs, CatalogPage{Type: kind, Unavailable: true})
			continue
		}
		// A shorter catalog can clamp an out-of-range request to its last
		// page. Do not repeat those hits on every subsequent page.
		if result.Page != page || result.TotalPages > 0 && result.TotalPages < page {
			result.Books = nil
			result.Filtered, result.Omitted = 0, 0
		}
		out.Catalogs = append(out.Catalogs, CatalogPage{Type: kind, Count: len(result.Books), TotalPages: result.TotalPages})
		out.Books = append(out.Books, result.Books...)
		out.TotalPages = max(out.TotalPages, result.TotalPages)
		out.Filtered += result.Filtered
		out.Omitted += result.Omitted
	}
	if len(failures) == 2 {
		return SearchResult{}, errors.Join(failures...)
	}
	return out, nil
}

// FullTextSearch uses the website's book contents index.
func (c *Client) FullTextSearch(query string, page, count int, opts *FullTextSearchOptions) (SearchResult, error) {
	return c.FullTextSearchContext(context.Background(), query, page, count, opts)
}

func (c *Client) FullTextSearchContext(ctx context.Context, query string, page, count int, opts *FullTextSearchOptions) (SearchResult, error) {
	var o SearchOptions
	if opts != nil {
		o = opts.SearchOptions
		o.Phrase = opts.Phrase
	}
	o.Scope = ScopeFullText
	return c.SearchContext(ctx, query, page, count, &o)
}
