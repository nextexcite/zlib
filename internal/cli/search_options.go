package cli

import (
	"cmp"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/heartleo/zlib/internal/zlib"
)

// Keep CLI help, MCP enum values and argument errors in sync.
var searchScopeNames = []string{
	"catalog", "website", "fulltext", "categories", "category",
	"booklists", "requests", "my-requests", "uploads", "alerts",
}

var searchScopeHelp = strings.Join(searchScopeNames, ", ")

type searchFilterValues struct {
	ContentType    zlib.ContentType
	Scope          zlib.SearchScope
	Category       string
	Phrase, Strict bool
	Extensions     []string
	Languages      []string
	FromYear       int
	ToYear         int
	Exact          bool
	Order          string
}

func searchOptions(values searchFilterValues) (*zlib.SearchOptions, error) {
	from, to := values.FromYear, values.ToYear
	if from < 0 || to < 0 || from > 0 && from < 1000 || to > 0 && to < 1000 || from > 9999 || to > 9999 || from > 0 && to > 0 && from > to {
		return nil, fmt.Errorf("invalid year range: years must be between 1000 and 9999, with the earliest year first")
	}
	order := zlib.OrderOption(strings.TrimSpace(values.Order))
	if order != "" {
		valid := false
		for _, choice := range searchSorts {
			if choice.value == order {
				valid = true
				break
			}
		}
		if !valid {
			return nil, fmt.Errorf("invalid search order %q", values.Order)
		}
	}
	scope := values.Scope
	if scope == "" {
		switch {
		case values.Category != "":
			scope = zlib.ScopeCategory
		case values.Phrase:
			scope = zlib.ScopeFullText
		}
	}
	if scope == zlib.ScopeCatalog {
		scope = ""
	}
	opts := &zlib.SearchOptions{
		FromYear: from, ToYear: to, Exact: values.Exact, Order: order,
		Scope: scope, Category: values.Category, Phrase: values.Phrase, Strict: values.Strict,
	}
	switch values.ContentType {
	case "", zlib.ContentBook:
	case zlib.ContentArticle, zlib.ContentBoth:
		opts.ContentType = values.ContentType
	default:
		return nil, fmt.Errorf("invalid search type %q: use book, article or both", values.ContentType)
	}
	seen := make(map[zlib.Extension]bool)
	for _, raw := range values.Extensions {
		ext := zlib.Extension(strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(raw), ".")))
		if ext == "" || seen[ext] {
			continue
		}
		seen[ext] = true
		opts.Extensions = append(opts.Extensions, ext)
	}
	for _, raw := range values.Languages {
		if language := strings.ToLower(strings.TrimSpace(raw)); language != "" {
			opts.Languages = append(opts.Languages, zlib.Language(language))
		}
	}
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	if scope == "" && !opts.Strict && opts.ContentType == "" && len(opts.Extensions) == 0 && len(opts.Languages) == 0 && from == 0 && to == 0 && !values.Exact && order == "" {
		return nil, nil
	}
	return opts, nil
}

func searchQuery(raw string, fields zlib.SearchFields, opts *zlib.SearchOptions) (string, error) {
	var o zlib.SearchOptions
	if opts != nil {
		o = *opts
	}
	if !o.Scope.Metadata() &&
		(fields.Title != "" || fields.Author != "" || fields.Publisher != "" || len(fields.Exclude) != 0) {
		return "", fmt.Errorf("field and exclusion filters require catalog or category search")
	}
	query := fields.Query(raw)
	return query, o.ValidateSearch(query)
}

// Both the browser and OPDS accept the same URL parameters. Pass only
// recognized filters to the client and to generated paging links.
var searchURLKeys = []string{"type", "scope", "category", "title", "author", "publisher", "exclude", "phrase", "strict", "language", "format", "order", "from", "to", "exact", "count"}

func searchFromURL(q url.Values, defaultCount int) (string, *zlib.SearchOptions, int, error) {
	from, e1 := strconv.Atoi(cmp.Or(q.Get("from"), "0"))
	to, e2 := strconv.Atoi(cmp.Or(q.Get("to"), "0"))
	count, e3 := strconv.Atoi(cmp.Or(q.Get("count"), strconv.Itoa(defaultCount)))
	if e1 != nil || e2 != nil || e3 != nil || count < 1 || count > 50 {
		return "", nil, 0, fmt.Errorf("invalid years or page size")
	}
	for _, key := range []string{"exact", "phrase", "strict"} {
		if value := q.Get(key); value != "" && value != "true" && value != "false" {
			return "", nil, 0, fmt.Errorf("invalid %s flag", key)
		}
	}
	opts, err := searchOptions(searchFilterValues{
		ContentType: zlib.ContentType(q.Get("type")), Scope: zlib.SearchScope(q.Get("scope")), Category: q.Get("category"),
		Phrase: q.Get("phrase") == "true", Strict: q.Get("strict") == "true", Exact: q.Get("exact") == "true",
		FromYear: from, ToYear: to, Order: q.Get("order"), Languages: strings.Split(q.Get("language"), ","),
		Extensions: strings.Split(q.Get("format"), ","),
	})
	if err != nil {
		return "", nil, 0, err
	}
	if opts != nil && opts.Scope != "" && !q.Has("count") {
		count = defaultSearchPageSize
	}
	query, err := searchQuery(q.Get("q"), zlib.SearchFields{Title: q.Get("title"), Author: q.Get("author"), Publisher: q.Get("publisher"), Exclude: q["exclude"]}, opts)
	return query, opts, count, err
}

func catalogSummary(catalogs []zlib.CatalogPage) string {
	var labels []string
	for _, group := range catalogs {
		name := "Books"
		if group.Type == zlib.ContentArticle {
			name = "Articles"
		}
		if group.Unavailable {
			labels = append(labels, name+" unavailable")
		} else {
			labels = append(labels, fmt.Sprintf("%s %d", name, group.Count))
		}
	}
	return strings.Join(labels, " · ")
}
