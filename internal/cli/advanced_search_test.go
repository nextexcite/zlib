package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/heartleo/zlib/internal/zlib"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

func runSearchFlags(t *testing.T, args ...string) string {
	t.Helper()
	cmd := &cobra.Command{Use: "search [query]", RunE: searchCmd.RunE, SilenceErrors: true, SilenceUsage: true}
	addSearchFlags(cmd)
	cmd.SetArgs(args)
	var err error
	stdout, _ := captureOutput(t, func() { err = cmd.ExecuteContext(t.Context()) })
	if err != nil {
		t.Fatal(err)
	}
	return stdout
}

func TestAdvancedSearchAcrossInterfaces(t *testing.T) {
	t.Setenv(searchExtensionsEnv, "epub")
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/eapi/book/search" || r.Method != "POST" {
			t.Error("unexpected search endpoint")
			return
		}
		if r.FormValue("message") != "-draft -test title:Blue Sky author:Writer publisher:Press" || r.FormValue("limit") != "7" || r.FormValue("languages[]") != "traditional chinese" || r.FormValue("extensions[]") != "" {
			t.Error("search options changed between interfaces")
		}
		if r.FormValue("content_type") == "article" {
			fmt.Fprint(w, `{"success":1,"books":[{"id":2,"hash":"bbb","author":"Writer","title":"Blue Sky","publisher":"Example Press","identifier":"10.1234/test+1","extension":"pdf"}],"pagination":{"total_pages":4}}`)
			return
		}
		fmt.Fprint(w, `{"success":1,"books":[{"id":1,"hash":"aaa","author":"Writer","title":"Blue Sky","publisher":"Press"},{"id":3,"hash":"ccc","author":"Writer","title":"Blue Sky Draft","publisher":"Press"}],"pagination":{"total_pages":2}}`)
	}))
	defer srv.Close()
	useMCPFixtureClient(t, srv.URL)
	check := func(label string, r zlib.SearchResult) {
		t.Helper()
		if len(r.Books) != 2 || len(r.Catalogs) != 2 || r.TotalPages != 4 || r.Filtered != 1 || r.Catalogs[0].Count != 1 || r.Catalogs[1].TotalPages != 4 ||
			r.Books[0].ID != "1:aaa" || r.Books[0].ContentType != zlib.ContentBook || r.Books[1].ID != "2:bbb" || r.Books[1].DOI != "10.1234/test+1" || r.Books[1].Match != "metadata" {
			t.Errorf("%s: unexpected search results %+v", label, r)
		}
	}
	var cliResult zlib.SearchResult
	out := runSearchFlags(t, "--json", "--type", "both", "--title", "Blue Sky", "--author", "Writer", "--publisher", "Press", "--exclude", "draft", "--exclude", "test", "--language", "Traditional Chinese", "--count", "7", "--strict")
	if err := json.Unmarshal([]byte(out), &cliResult); err != nil {
		t.Fatal(err)
	}
	check("CLI", cliResult)
	session := connectMCPTestSession(t, mcpServerOptions{}, nil)
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "search_books", Arguments: map[string]any{
		"type": "both", "title": "Blue Sky", "author": "Writer", "publisher": "Press", "exclude": []string{"draft", "test"}, "languages": []string{"Traditional Chinese"}, "count": 7, "strict": true,
	}})
	if err != nil || res.IsError {
		t.Fatalf("MCP: %v %+v", err, res)
	}
	var mcpResult zlib.SearchResult
	decodeToolJSON(t, res, &mcpResult)
	check("MCP", mcpResult)
	a := &webApp{client: func() (*zlib.Client, string, error) { c, err := loadClient(); return c, "fixture", err }}
	web := func(raw string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/?"+raw, nil)
		r.SetPathValue("feed", "search")
		w := httptest.NewRecorder()
		a.books(w, r)
		return w
	}
	w := web("type=both&title=Blue+Sky&author=Writer&publisher=Press&exclude=draft+test&language=Traditional+Chinese&count=7&strict=true")
	var webResult zlib.SearchResult
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &webResult) != nil {
		t.Fatalf("web status: %d", w.Code)
	}
	check("Web", webResult)
	for _, q := range []string{"type=bad&q=x", "q=x&phrase=true", "q=a+b&scope=fulltext&type=article", "scope=category&category=..&q=x", "scope=alerts&author=x", "strict=maybe&q=sky"} {
		if got := web(q); got.Code != 400 {
			t.Errorf("invalid query %q got HTTP %d", q, got.Code)
		}
	}
	if calls.Load() != 6 {
		t.Fatalf("expected two requests per interface, got %d", calls.Load())
	}
}

func TestAdvancedWebsiteScopesCLIAndMCP(t *testing.T) {
	t.Setenv(searchExtensionsEnv, "epub")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Query().Has("extensions[]") {
			t.Error("inherited a book filter or used a write method")
		}
		switch r.URL.Path {
		case "/s/":
			if r.URL.Query().Get("q") != "title:sky" || r.URL.Query().Get("content_type") != "article" {
				t.Error("wrong website catalog")
			}
			fmt.Fprint(w, `<a class="tab active" href="/s/?content_type=article"></a><div id="searchResultBox"><z-bookcard isbn="10.1234/sky"><div slot="title">Sky</div></z-bookcard></div>`)
		case "/fulltext/":
			if r.URL.Query().Get("q") != "sky blue" || r.URL.Query().Get("type") != "phrase" {
				t.Error("wrong full text mode")
			}
			fmt.Fprint(w, `<div id="searchResultBox"><z-bookcard id="3" href="/book/3/abc/fixture.html"><div slot="title">Fixture</div></z-bookcard></div>`)
		case "/booklists":
			fmt.Fprint(w, `<div class="booklists-list">`+strings.Repeat(`<z-booklist topic="Fixture list" quantity="5"></z-booklist>`, 12)+`</div>`)
		case "/categories":
			fmt.Fprint(w, `<div id="categoriesContainer"><a href="/category/1">Arts</a></div>`)
		default:
			t.Error("unexpected path")
		}
	}))
	defer srv.Close()
	useMCPFixtureClient(t, srv.URL)
	if out := runSearchFlags(t, "--scope", "website", "--type", "article", "--title", "sky", "--strict", "--json"); !strings.Contains(out, "10.1234/sky") {
		t.Fatal("missing website DOI")
	}
	if out := runSearchFlags(t, "--phrase", "sky blue", "--json"); !strings.Contains(out, "3:abc") {
		t.Fatal("full-text hit missing from JSON")
	}
	if out := runSearchFlags(t, "--scope", "categories"); !strings.Contains(out, "--category 1") {
		t.Fatal("category ID missing")
	}
	if out := runSearchFlags(t, "--scope", "booklists", "fixture", "--count", "2"); strings.Count(out, "Fixture list") != 2 || !strings.Contains(out, "10 more results") {
		t.Fatal("booklist not shown")
	}
	session := connectMCPTestSession(t, mcpServerOptions{}, nil)
	for scope, args := range map[string]map[string]any{
		"website":    {"scope": "website", "type": "article", "title": "sky", "strict": true},
		"fulltext":   {"query": "sky blue", "phrase": true},
		"booklists":  {"scope": "booklists", "query": "fixture"},
		"categories": {"scope": "categories"},
	} {
		res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "search_books", Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("MCP: %v %+v", err, res)
		}
		var result zlib.SearchResult
		decodeToolJSON(t, res, &result)
		if scope == "website" {
			if len(result.Books) != 1 || result.Books[0].DOI != "10.1234/sky" || result.Books[0].ID != "" {
				t.Fatal("website article lost its DOI or gained an unverified reference")
			}
		} else if scope == "fulltext" {
			if len(result.Books) != 1 || result.Books[0].ID != "3:abc" {
				t.Fatal("missing book")
			}
		} else if scope == "booklists" {
			if len(result.Entries) != 12 || result.Omitted != 0 {
				t.Fatal("the catalog page size limited a native website page")
			}
		} else if len(result.Entries) != 1 || len(result.Books) != 0 {
			t.Fatal("read-only records should be separate")
		}
	}
}

func TestAdvancedOPDSPreservesSearchParameters(t *testing.T) {
	origin, _ := opdsFixture(t, loopbackConfig(t))
	first, _ := getFeed(t, origin+"/search?type=both&title=sky&exclude=draft&exclude=notes&order=year&extra=ignored")
	next, err := url.Parse(first.link("next"))
	if err != nil || next.Query().Get("title") != "sky" || next.Query().Get("type") != "both" || !slices.Equal(next.Query()["exclude"], []string{"draft", "notes"}) || next.Query().Has("extra") {
		t.Fatalf("incorrect page link: %v %v", next, err)
	}
}

func TestAdvancedFormKeepsWebsiteFormatsSeparate(t *testing.T) {
	form := newSearchFilterForm("", &zlib.SearchOptions{Extensions: []zlib.Extension{zlib.ExtEPUB}})
	form.chooseTarget(3)
	if form.scope != zlib.ScopeFullText || len(form.extensions) > 0 {
		t.Fatal("full text inherited a book format")
	}
	form.extensions = []zlib.Extension{zlib.ExtPDF}
	form = form.results(nil, false).refineForm()
	form.cycleCatalog(1)
	if form.scope != "" || form.catalog != "" || !slices.Equal(form.extensions, []zlib.Extension{zlib.ExtEPUB}) {
		t.Fatal("leaving a website scope should restore books")
	}
	form.chooseTarget(1)
	if len(form.extensions) != 0 {
		t.Fatal("articles inherited an unrelated format")
	}
	form.chooseTarget(4)
	if !form.phrase || !slices.Equal(form.extensions, []zlib.Extension{zlib.ExtPDF}) {
		t.Fatal("lost the website format")
	}
}

func TestAdvancedSearchFormTargetsAndReadOnlyRows(t *testing.T) {
	form := newSearchFilterForm("", &zlib.SearchOptions{Extensions: []zlib.Extension{zlib.ExtEPUB}})
	for range 2 {
		form = searchFormStep(form, tea.KeyPressMsg{Code: tea.KeyRight})
	}
	if form.catalog != zlib.ContentBoth || len(form.extensions) != 0 {
		t.Fatal("both inherited book formats")
	}
	form = searchFormStep(form, tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	if !form.searchOptions().Strict {
		t.Fatal("strict toggle lost")
	}
	form = searchFormStep(form, tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	for _, size := range [][2]int{{80, 24}, {42, 14}, {25, 8}} {
		form = searchFormStep(form, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		lines := strings.Split(form.View().Content, "\n")
		if len(lines) > size[1] {
			t.Errorf("scope picker exceeds %d rows", size[1])
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > size[0] {
				t.Errorf("scope picker exceeds %d columns", size[0])
			}
		}
	}
	for range 3 {
		form = searchFormStep(form, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	form = searchFormStep(form, key("enter"))
	form = searchFormStep(form, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if !form.accepted || form.scope != zlib.ScopeCategories || form.searchOptions().Strict || len(form.searchOptions().Extensions) != 0 {
		t.Fatalf("category browsing rejected: %s", form.message)
	}
	m := form.results(nil, false)
	m.width, m.height = 80, 24
	nextm, _ := m.Update(searchResultMsg{page: 1, totalPages: 1, entries: []zlib.SearchEntry{{Name: "Art", Category: "42"}}})
	m = nextm.(searchSelectModel)
	if !strings.Contains(ansi.Strip(m.View().Content), "Art") {
		t.Fatal("category not visible")
	}
	m = step(m, key("enter"))
	if m.state != searchStateFilter || m.filter.category != "42" || !m.filter.editing || m.selectedID != "" {
		t.Fatal("category did not open its search")
	}
	m = step(m, key("esc"))
	if m.state != searchStateResults || m.cursor != 0 {
		t.Fatal("category selection lost")
	}
	s := newSearchSelectModel("sky", nil, &zlib.SearchOptions{ContentType: zlib.ContentBoth}, false)
	nexts, _ := s.Update(searchResultMsg{page: 1, totalPages: 3, books: []zlib.Book{{ContentType: zlib.ContentBook}, {ContentType: zlib.ContentArticle}}})
	s = nexts.(searchSelectModel)
	if s.selectedArticle() {
		t.Fatal("book misidentified")
	}
	s = step(s, tea.KeyPressMsg{Code: tea.KeyDown})
	if !s.selectedArticle() {
		t.Fatal("article in mixed page could be rewritten on download")
	}
}
