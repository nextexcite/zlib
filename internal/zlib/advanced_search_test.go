package zlib

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestStructuredQueryAndLocalChecks(t *testing.T) {
	f := SearchFields{Title: "Blue Sky", Author: "A Writer -Other", Publisher: "Sample Press", Exclude: []string{"red green", "-pdf", "北京"}}
	q := f.Query("garden")
	if q != "-red -green -pdf -北 -京 garden title:Blue Sky author:A Writer -Other publisher:Sample Press" {
		t.Fatal(q)
	}
	if got := (SearchFields{}).Query("weather author:Neil title:storm -PDF"); got != "weather author:Neil title:storm -PDF" {
		t.Fatal("raw syntax was rewritten")
	}
	good := Book{Name: "Blue Sky Garden", Authors: []string{"A. Writer"}, Publisher: "Sample Press", Extension: "epub"}
	excluded := good
	excluded.Extension = "PDF"
	unknown := good
	unknown.Publisher = ""
	misplaced := good
	misplaced.Name = "A Writer's Garden"
	misplaced.Authors = []string{"Blue Sky"}
	result := SearchResult{Page: 2, TotalPages: 4, Books: []Book{excluded, unknown, good, misplaced}}
	result.checkMatches(q, false)
	for i, want := range []string{"possible_partial", "unverified", "", "possible_partial"} {
		if got := result.Books[i].Match; got != want {
			t.Errorf("row %d: %q, want %q", i, got, want)
		}
	}
	result.checkMatches(q, true)
	if result.Filtered != 3 || len(result.Books) != 1 || result.Books[0].Match != "metadata" || result.Page != 2 || result.TotalPages != 4 {
		t.Fatalf("strict metadata check changed pagination or kept partial results: %+v", result)
	}
	for _, tc := range []struct {
		query string
		book  Book
		want  bool
	}{
		{"title:hobbit author:-Tolkien -Lee -Gray", Book{Name: "Hobbit by Lee", Authors: []string{"A Reader"}}, true},
		{"title:hobbit author:-Tolkien -Lee -Gray", Book{Name: "Hobbit", Authors: []string{"A Gray"}}, false},
		{"title:海洋 -京", Book{Name: "海洋生物"}, true},
		{"title:海洋 -京", Book{Name: "北京海洋"}, false},
		{"earth -art", Book{Name: "Earth"}, true},
		{"10.1234/a+b", Book{DOI: "10.1234/a+b"}, true},
		{"10.1234/a", Book{DOI: "10.1234/a+b"}, false},
		{"sky -draft", Book{Name: "Sky", DOI: "10.1234/draft"}, true},
		{"978-1-23456-789-7", Book{ISBN13: "9781234567897"}, true},
		{"title:sky", Book{Name: "Sky", Match: "partial"}, false},
	} {
		r := SearchResult{Books: []Book{tc.book}}
		r.checkMatches(tc.query, true)
		if (len(r.Books) > 0) != tc.want {
			t.Errorf("strict check of %q got %d rows", tc.query, len(r.Books))
		}
	}
}

func TestBothCatalogsKeepGroupsFiltersAndPages(t *testing.T) {
	const link = "https://doi.org/10.1234/test%2B1"
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if err := r.ParseForm(); err != nil {
			t.Error(err)
			return
		}
		f := r.PostForm
		if f.Get("e") != "1" || f.Get("yearFrom") != "2000" || f.Get("order") != "year" || f.Get("limit") != "50" ||
			!reflect.DeepEqual(f["extensions[]"], []string{"epub", "pdf"}) || f.Get("languages[]") != "traditional chinese" {
			t.Error("shared filters missing")
		}
		if f.Has("content_type") {
			if f.Get("content_type") != "article" || f.Get("message") != "10.1234/test+1" {
				t.Error("unexpected article query")
			}
			fmt.Fprintf(w, `{"success":1,"books":[{"id":2,"hash":"def","title":"Paper","identifier":"10.1234/test+1"}],"pagination":{"current":%s,"total_pages":3}}`, f.Get("page"))
		} else {
			if f.Get("message") != link {
				t.Error("book query was unwrapped")
			}
			fmt.Fprint(w, `{"success":1,"books":[{"id":1,"hash":"abc","title":"Book"}],"pagination":{"current":1,"total_pages":1}}`)
		}
	}))
	defer srv.Close()
	c := newLoggedInEAPITestClient(srv.URL)
	o := &SearchOptions{ContentType: ContentBoth, Exact: true, FromYear: 2000, Order: OrderYear, Languages: []Language{"traditional chinese"}, Extensions: []Extension{ExtEPUB, ExtPDF}}
	result, err := c.Search(link, 1, 100, o)
	if err != nil || len(result.Books) != 2 || len(result.Catalogs) != 2 || result.TotalPages != 3 || result.Books[0].ContentType != ContentBook || result.Books[1].ContentType != ContentArticle || result.Books[1].DOI != "10.1234/test+1" {
		t.Fatalf("combined: %+v %v", result, err)
	}
	second, err := c.Search(link, 2, 100, o)
	if err != nil || len(second.Books) != 1 || second.Books[0].ID != "2" || second.Catalogs[0].Count != 0 || second.Page != 2 || second.TotalPages != 3 || calls.Load() != 4 || o.ContentType != ContentBoth {
		t.Fatalf("clamped page repeated or options changed: %+v %v", second, err)
	}
}

func TestBothReportsErrorsAndCancellation(t *testing.T) {
	var failBoth atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failBoth.Load() || r.FormValue("content_type") == "article" {
			fmt.Fprint(w, `{"success":0,"error":"fixture unavailable"}`)
			return
		}
		fmt.Fprint(w, `{"success":1,"books":[{"id":1,"hash":"abc","title":"Sky"}]}`)
	}))
	defer srv.Close()
	c := newLoggedInEAPITestClient(srv.URL)
	o := &SearchOptions{ContentType: ContentBoth}
	r, err := c.Search("sky", 1, 10, o)
	if err != nil || len(r.Books) != 1 || len(r.Catalogs) != 2 || !r.Catalogs[1].Unavailable || r.Catalogs[0].Unavailable {
		t.Fatalf("missing failure state: %+v %v", r, err)
	}
	failBoth.Store(true)
	if _, err := c.Search("sky", 1, 10, o); err == nil || !strings.Contains(err.Error(), "article") {
		t.Fatal("both failures were swallowed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.SearchContext(ctx, "sky", 1, 10, o); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled search: %v", err)
	}
}

func TestInvalidSearchCombinationsDoNotRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("invalid search reached the mirror") }))
	defer srv.Close()
	c := newLoggedInEAPITestClient(srv.URL)
	for _, o := range []SearchOptions{
		{Scope: ScopeFullText, ContentType: ContentBoth}, {Scope: ScopeFullText, Strict: true},
		{Scope: ScopeCategory, Category: "../login"}, {Scope: ScopeCategory},
		{Scope: ScopeAlerts, Order: OrderDate}, {Scope: ScopeBooklists, Exact: true},
		{Scope: "unlisted"}, {Category: "1"}, {Phrase: true},
	} {
		if _, err := c.Search("blue sky", 1, 10, &o); err == nil {
			t.Errorf("accepted %+v", o)
		}
	}
	if _, err := c.FullTextSearch("sky", 1, 10, &FullTextSearchOptions{Phrase: true}); !errors.Is(err, ErrPhraseMinWords) {
		t.Fatal(err)
	}
	if _, err := c.Search("   ", 1, 10, nil); !errors.Is(err, ErrEmptyQuery) {
		t.Fatal(err)
	}
}
