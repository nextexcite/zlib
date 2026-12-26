package zlib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const websiteHit = `<div class="book-item resItemBoxBooks exactMatch">
<z-bookcard id="14" isbn="9781234567897" href="/book/14/a1bcde/fixture.html" extension="epub" year="2021" language="English" publisher="Example &amp; Co." filesize="2 MB">
<div slot="title">Blue <b>Sky</b>&#27; <script>ignored</script></div><div slot="author">Writer A; Writer B</div>
</z-bookcard></div>`

const websiteOpaque = `<div class="book-item"><z-bookcard id="15" href="/book/opaque/fixture.html" termshash="not-a-reference">
<div slot="title">Another edition</div></z-bookcard></div>`

func TestWebsiteCatalogTabsAndStrictVerification(t *testing.T) {
	const query = "-draft title:sky"
	var wrongTab atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		kind := v.Get("content_type")
		if r.Method != "GET" || r.URL.Path != "/s/" || v.Get("q") != query || v.Get("languages[]") != "english" ||
			v.Get("page") != "1" || (kind != "book" && kind != "article") {
			t.Error("invalid website metadata request")
		}
		if wrongTab.Load() {
			kind = "book"
		}
		fmt.Fprintf(w, `<input id="searchFieldx" value="%s"><a class="tab active" href="https://example.test/s/?q=fixture&amp;content_type=%s"></a>`, query, kind)
		good := websiteHit
		if kind == "article" {
			good = strings.Replace(good, "9781234567897", "10.1234/sky+1", 1)
		}
		draft := strings.Replace(good, "Blue", "Draft", 1)
		io.WriteString(w, `<div id="searchResultBox">`+draft+good+good+`</div>`)
	}))
	defer srv.Close()
	c := newLoggedInEAPITestClient(srv.URL)
	opts := &SearchOptions{Scope: ScopeWebsite, ContentType: ContentBoth, Strict: true, Languages: []Language{LangEnglish}}
	r, err := c.Search(query, 1, 1, opts)
	if err != nil || len(r.Catalogs) != 2 || len(r.Books) != 2 || r.Filtered != 2 || r.Omitted != 2 {
		t.Fatalf("unexpected website groups: %+v %v", r, err)
	}
	if r.Books[0].ContentType != ContentBook || r.Books[0].ISBN == "" || r.Books[1].ContentType != ContentArticle ||
		r.Books[1].ISBN != "" || r.Books[1].DOI != "10.1234/sky+1" {
		t.Fatal("wrong website identifiers")
	}
	wrongTab.Store(true)
	opts.ContentType = ContentArticle
	if _, err = c.Search(query, 1, 10, opts); !errors.Is(err, ErrParseFailed) {
		t.Fatalf("accepted a different catalog: %v", err)
	}
}

func TestWebsiteFullTextFiltersAndResults(t *testing.T) {
	const query = "blue sky & +/海"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != "/fulltext/" || v.Get("q") != query || v.Get("type") != "phrase" || v.Get("e") != "1" || v.Get("page") != "2" ||
			v.Get("yearFrom") != "2001" || v.Get("yearTo") != "2025" || strings.Join(v["languages[]"], ",") != "english,chinese" ||
			strings.Join(v["extensions[]"], ",") != "epub,pdf" || v.Get("order") != "year" {
			t.Error("website form or encoding is incorrect")
		}
		if len(r.Cookies()) == 0 || r.Header.Get("remix-userid") != "" || r.Header.Get("remix-userkey") != "" || r.Header.Get("Source") != "" {
			t.Error("expected the same-origin cookie jar only")
		}
		io.WriteString(w, `<main><div id="searchResultBox"><div hidden aria-hidden="true">`+websiteHit+`</div>`+websiteHit+
			`<div class="fuzzyMatchesLine">More results</div>`+websiteOpaque+`</div>`+websiteHit+
			`</main><script>var pagerOptions={pagesTotal: 8,pageCurrent: 2,baseUrl: '/fulltext/?q=blue+sky+%26+%2B%2F%E6%B5%B7&page=%number%'};</script>`)
	}))
	defer srv.Close()
	c := newLoggedInEAPITestClient(srv.URL)
	got, err := c.FullTextSearch(query, 2, 50, &FullTextSearchOptions{Phrase: true, SearchOptions: SearchOptions{Exact: true, FromYear: 2001, ToYear: 2025,
		Languages: []Language{LangEnglish, LangChinese}, Extensions: []Extension{ExtEPUB, ExtPDF}, Order: OrderYear}})
	if err != nil || got.Page != 2 || got.TotalPages != 8 || len(got.Books) != 2 {
		t.Fatalf("bad full-text result: %+v %v", got, err)
	}
	first, second := got.Books[0], got.Books[1]
	if first.ID != "14" || first.Hash != "a1bcde" || first.Match != "full" || first.Name != "Blue Sky" || first.Publisher != "Example & Co." || len(first.Authors) != 2 || first.Year != "2021" {
		t.Fatalf("bad card: %+v", first)
	}
	if second.Match != "partial" || second.ID != "" || second.Hash != "" || second.Name != "Another edition" {
		t.Fatalf("opaque website reference should be read-only: %+v", second)
	}
	body, err := json.Marshal(got)
	if err != nil || !strings.Contains(string(body), `"id":"14:a1bcde"`) || strings.Contains(string(body), "not-a-reference") || strings.Contains(string(body), "ignored") || strings.Contains(string(body), "/book/") {
		t.Error("unexpected website metadata in public output")
	}
}

func TestWebsiteScopesReadOnly(t *testing.T) {
	for _, tc := range []struct {
		scope                          SearchScope
		path, param, query, body, name string
	}{
		{ScopeFullText, "/fulltext/", "q", "fixture", `<div id="searchResultBox">` + websiteHit + `</div>`, "Blue Sky"},
		{ScopeBooklists, "/booklists", "searchQuery", "blue", `<div class="booklists-list"><div hidden><z-booklist topic="Hidden"></z-booklist></div><z-booklist topic="Blue series" author="Reader" quantity="3" description="Fixture"></z-booklist></div><script>const booklistsState={nextPage: true};</script>`, "Blue series"},
		{ScopeRequests, "/requests", "s", "blue", `<div id="searchResultBox">` + websiteHit + `</div>`, "Blue Sky"},
		{ScopeMyRequests, "/requests/my/active", "s", "9781234567897", `<div id="searchResultBox">` + websiteHit + `</div>`, "Blue Sky"},
		{ScopeAlerts, "/users/zalerts", "", "ocean", `<section id="zalerts"><template><span class="zalert-query">Ocean template</span></template><span class="zalert-query">Ocean waves</span><span class="zalert-query">Unrelated alert</span></section>`, "Ocean waves"},
		{ScopeUploads, "/users/uploads", "", "sky", `<section class="uploads-list">` + websiteHit + websiteOpaque + `</section>`, "Blue Sky"},
	} {
		t.Run(string(tc.scope), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				v := r.URL.Query()
				if r.Method != "GET" || r.URL.Path != tc.path || v.Get("page") != "3" || tc.param != "" && v.Get(tc.param) != tc.query || tc.param == "" && len(v) != 1 {
					t.Error("wrong search target")
				}
				if tc.scope == ScopeFullText && v.Get("type") != "words" {
					t.Error("missing words mode")
				}
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			result, err := newLoggedInEAPITestClient(srv.URL).Search(tc.query, 3, 10, &SearchOptions{Scope: tc.scope})
			if err != nil || result.Page != 3 {
				t.Fatalf("website search: %v", err)
			}
			if tc.scope.Records() {
				if len(result.Books) != 0 || len(result.Entries) != 1 || result.Entries[0].Name != tc.name {
					t.Fatalf("wrong records: %+v", result)
				}
			} else if len(result.Entries) != 0 || len(result.Books) != 1 || result.Books[0].Name != tc.name {
				t.Fatalf("wrong books: %+v", result)
			}
			if tc.scope == ScopeBooklists && (result.TotalPages != 4 || result.Entries[0].Count != "3") {
				t.Fatalf("booklist pager: %+v", result)
			}
		})
	}
}

func TestWebsiteCategoryDiscoveryAndSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/categories":
			io.WriteString(w, `<div id="categoriesContainer"><div aria-hidden="true"><a href="/category/11">Art</a></div><h3><a href="/category/1">Art</a></h3><a href="/category/2/Maps">Maps</a><a href="/category/42/Modern-Art">Modern Art</a><a href="//outside.test/category/3">Art</a></div>`)
		case "/category/42":
			io.WriteString(w, `<form id="searchForm" action="/category/42/Modern-Art/s/"></form>`)
		case "/category/42/Modern-Art/s/":
			if r.URL.Query().Get("q") != "title:blue" || r.URL.Query().Get("extensions[]") != "epub" {
				t.Error("category search lost filters")
			}
			io.WriteString(w, `<div id="searchResultBox">`+websiteOpaque+websiteHit+`</div>`)
		default:
			t.Error("wrong category path")
		}
	}))
	defer srv.Close()
	c := newLoggedInEAPITestClient(srv.URL)
	list, err := c.Search("ART", 2, 1, &SearchOptions{Scope: ScopeCategories})
	if err != nil || list.TotalPages != 2 || len(list.Entries) != 1 || list.Entries[0].Category != "42" {
		t.Fatalf("categories: %+v %v", list, err)
	}
	r, err := c.Search("title:blue", 1, 1, &SearchOptions{Scope: ScopeCategory, Category: "42", Strict: true, Extensions: []Extension{ExtEPUB}})
	if err != nil || len(r.Books) != 1 || r.Books[0].Name != "Blue Sky" || r.Filtered != 1 {
		t.Fatalf("category search: %+v %v", r, err)
	}
}

func TestWebsitePageCapAfterLocalChecks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/booklists":
			io.WriteString(w, `<div class="booklists-list"></div><div id="booklists-empty-result" style="display: block; margin-top: 36px"></div>`)
		case "/fulltext/":
			http.Redirect(w, r, "/fulltext?type=words&q=blue%20sky&page=1", http.StatusMovedPermanently)
		case "/fulltext":
			if r.Referer() != "" {
				t.Error("search URL sent in Referer")
			}
			io.WriteString(w, `<div id="searchResultBox">`+websiteHit+websiteOpaque+`</div>`)
		default:
			t.Error("unexpected path")
		}
	}))
	defer srv.Close()
	c := newLoggedInEAPITestClient(srv.URL)
	result, err := c.Search("fixture", 1, 10, &SearchOptions{Scope: ScopeBooklists})
	if err != nil || len(result.Entries) != 0 {
		t.Fatalf("empty booklist results: %v", err)
	}
	result, err = c.FullTextSearch("blue sky", 1, 1, nil)
	if err != nil || len(result.Books) != 1 || result.Omitted != 1 || result.TotalPages != 1 {
		t.Fatalf("wrong website limit: %+v %v", result, err)
	}
}

func TestWebsiteSearchRejectsUnrelatedPages(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       error
	}{
		{"empty", `<div id="searchResultBox"><div hidden>` + websiteHit + `</div><template>` + websiteHit + `</template><div class="notFound color3"></div></div>`, nil},
		{"login", `<form id="loginForm"></form>`, ErrWebsiteLogin},
		{"unknown", `<div id="searchResultBox"><article>Unrecognized</article></div>`, ErrParseFailed},
		{"challenge", `<title>Opening example.test | DiamWall</title>`, ErrBotProtection},
		{"sample", `<div id="searchResultBox">` + websiteHit + `</div><script>var pagerOptions={pagesTotal:2, baseUrl:'/fulltext/Different%20query/?page=%number%'};</script>`, ErrWebsiteLogin},
		{"oversized", strings.Repeat("x", maxSearchHTML+1), ErrParseFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			r, err := newLoggedInEAPITestClient(srv.URL).FullTextSearch("private query", 1, 10, nil)
			if !errors.Is(err, tc.want) || len(r.Books) > 0 || err != nil && strings.Contains(err.Error(), "private") {
				t.Fatalf("unexpected response: %v", err)
			}
		})
	}
}

func TestWebsiteSearchRejectsRedirectsAndFormActions(t *testing.T) {
	var calls atomic.Int32
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer outside.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fulltext/":
			http.Redirect(w, r, outside.URL+"/unexpected", http.StatusFound)
		case "/users/zalerts":
			if r.URL.Query().Has("action") {
				calls.Add(1)
				return
			}
			http.Redirect(w, r, "/users/zalerts?page=1&action=other", http.StatusFound)
		case "/category/1":
			fmt.Fprintf(w, `<form id="searchForm" action="%s/category/1/Arts/s/"></form>`, outside.URL)
		case "/category/2":
			io.WriteString(w, `<form id="searchForm" action="/category/2/%2e%2e/s/"></form>`)
		case "/category/3":
			io.WriteString(w, `<form id="searchForm" action="/category/4/Other/s/"></form>`)
		default:
			t.Error("unexpected same-origin request")
		}
	}))
	defer srv.Close()
	c := newLoggedInEAPITestClient(srv.URL)
	for _, o := range []SearchOptions{{Scope: ScopeFullText}, {Scope: ScopeAlerts}, {Scope: ScopeCategory, Category: "1"}, {Scope: ScopeCategory, Category: "2"}, {Scope: ScopeCategory, Category: "3"}} {
		if _, err := c.Search("private", 1, 10, &o); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatalf("unsafe navigation: %v", err)
		}
	}
	if calls.Load() != 0 {
		t.Error("the website client followed an unsafe redirect")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.FullTextSearchContext(ctx, "blue sky", 1, 10, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
