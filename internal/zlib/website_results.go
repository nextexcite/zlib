package zlib

import (
	"cmp"
	"fmt"
	"iter"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, class string) bool {
	return slices.Contains(strings.Fields(attr(n, "class")), class)
}

func plainHTML(s string) string {
	return stripControl(strings.Join(strings.Fields(s), " "), "")
}

func websiteHidden(n *html.Node) bool {
	if n.Data == "template" || n.Data == "style" || n.Data == "noscript" {
		return true
	}
	for _, a := range n.Attr {
		if a.Key == "hidden" || (a.Key == "aria-hidden" && a.Val == "true") {
			return true
		}
	}
	return false
}

// Empty pages can include complete sample cards in hidden subtrees.
// Skip those at the container, even when the cards themselves look real.
func websiteElements(root *html.Node) iter.Seq[*html.Node] {
	return func(yield func(*html.Node) bool) {
		var walk func(*html.Node) bool
		walk = func(n *html.Node) bool {
			for child := range n.ChildNodes() {
				if child.Type != html.ElementNode || websiteHidden(child) {
					continue
				}
				if !yield(child) || !walk(child) {
					return false
				}
			}
			return true
		}
		walk(root)
	}
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var visit func(*html.Node)
	visit = func(node *html.Node) {
		switch node.Type {
		case html.TextNode:
			b.WriteString(node.Data)
		case html.ElementNode:
			if node.Data == "script" || websiteHidden(node) {
				return
			}
			for child := range node.ChildNodes() {
				visit(child)
			}
		}
	}
	visit(n)
	return plainHTML(b.String())
}

var (
	websitePages    = regexp.MustCompile(`\bpagesTotal\s*:\s*([0-9]{1,8})\b`)
	websiteCurrent  = regexp.MustCompile(`\bpageCurrent\s*:\s*([0-9]{1,8})\b`)
	websiteNext     = regexp.MustCompile(`\bnextPage\s*:\s*true\b`)
	websiteBaseURL  = regexp.MustCompile(`\bbaseUrl\s*:\s*["']([^"']+)["']`)
	websiteBookRef  = regexp.MustCompile(`^/book/([0-9]+)/([a-zA-Z0-9_-]{1,64})/`)
	websiteCategory = regexp.MustCompile(`^/category/([1-9][0-9]{0,8})(?:/|$)`)
)

// Anonymous full-text pages can echo the requested search in the form but
// return a sample page whose pager belongs to another query.
func checkFullTextPager(script, query string) error {
	match := websiteBaseURL.FindStringSubmatch(script)
	if match == nil {
		return nil
	}
	u, err := url.Parse(strings.ReplaceAll(match[1], "%number%", "1"))
	if err != nil || !strings.HasPrefix(u.Path, "/fulltext/") {
		return ErrParseFailed
	}
	q := cmp.Or(u.Query().Get("q"), strings.TrimSuffix(strings.TrimPrefix(u.Path, "/fulltext/"), "/"))
	if q != "" && !strings.EqualFold(strings.TrimSpace(q), strings.TrimSpace(query)) {
		return ErrWebsiteLogin
	}
	return nil
}

// Read only the tab's catalog selector. The href can carry private data.
func activeWebsiteCatalog(doc *html.Node) ContentType {
	for n := range websiteElements(doc) {
		if n.Data != "a" || !hasClass(n, "tab") || !hasClass(n, "active") {
			continue
		}
		if u, err := url.Parse(attr(n, "href")); err == nil {
			if kind := ContentType(u.Query().Get("content_type")); kind == ContentBook || kind == ContentArticle {
				return kind
			}
		}
	}
	return ""
}

func websiteBook(n *html.Node) Book {
	b := Book{ContentType: ContentBook, ISBN: plainHTML(attr(n, "isbn")), Publisher: plainHTML(attr(n, "publisher")),
		Language: plainHTML(attr(n, "language")), Year: plainHTML(attr(n, "year")), Extension: plainHTML(attr(n, "extension")),
		Size: plainHTML(attr(n, "filesize")), Rating: plainHTML(attr(n, "rating")), Quality: plainHTML(attr(n, "quality"))}
	// Only the canonical pair works with EAPI. An opaque website reference,
	// a terms hash or a download link is not a substitute for the book hash.
	if m := websiteBookRef.FindStringSubmatch(attr(n, "href")); m != nil && m[1] == attr(n, "id") {
		b.ID, b.Hash = m[1], m[2]
	}
	for child := range websiteElements(n) {
		switch attr(child, "slot") {
		case "title":
			b.Name = nodeText(child)
		case "author":
			for part := range strings.SplitSeq(nodeText(child), ";") {
				if s := strings.TrimSpace(part); s != "" {
					b.Authors = append(b.Authors, s)
				}
			}
		}
	}
	return b
}

func localMatch(query, text string) bool {
	text = strings.ToLower(text)
	for _, word := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

// Parse only the result container. Cards elsewhere on the page may be
// recommendations, templates or a different catalog.
func parseWebsiteSearch(doc *html.Node, scope SearchScope, query string, page int) (SearchResult, error) {
	out := SearchResult{Books: []Book{}, Page: page, TotalPages: page}
	var box *html.Node
	var login, empty bool
	for n := range websiteElements(doc) {
		id := attr(n, "id")
		if id == "loginForm" {
			login = true
		}
		if id == "searchFieldx" && (scope == ScopeFullText || scope == ScopeCategory || scope == ScopeWebsite) {
			if echo := strings.TrimSpace(attr(n, "value")); echo != "" && !strings.EqualFold(echo, strings.TrimSpace(query)) {
				return SearchResult{}, ErrWebsiteLogin
			}
		}
		switch scope {
		case ScopeCategories:
			if id == "categoriesContainer" {
				box = n
			}
		case ScopeBooklists:
			if hasClass(n, "booklists-list") {
				box = n
			}
			if id == "booklists-empty-result" && strings.Contains(strings.ReplaceAll(attr(n, "style"), " ", ""), "display:block") {
				empty = true
			}
		case ScopeAlerts:
			if id == "zalerts" || id == "zalerts-list" || hasClass(n, "zalerts-list") {
				box = n
			}
		case ScopeUploads:
			if id == "uploads" || hasClass(n, "uploads-list") || id == "searchResultBox" {
				box = n
			}
		default:
			if id == "searchResultBox" {
				box = n
			}
		}
		if n.Data != "script" || n.FirstChild == nil {
			continue
		}
		script := n.FirstChild.Data
		if scope == ScopeBooklists && strings.Contains(script, "booklistsState") && websiteNext.MatchString(script) {
			// Booklists use a Load more button and expose no final count.
			out.TotalPages = page + 1
		}
		if m := websitePages.FindStringSubmatch(script); m != nil {
			out.TotalPages, _ = strconv.Atoi(m[1])
			if current := websiteCurrent.FindStringSubmatch(script); current != nil {
				out.Page, _ = strconv.Atoi(current[1])
			}
			if scope == ScopeFullText {
				if err := checkFullTextPager(script, query); err != nil {
					return SearchResult{}, err
				}
			}
		}
	}
	if box == nil {
		if login {
			return SearchResult{}, ErrWebsiteLogin
		}
		return SearchResult{}, fmt.Errorf("%w: %s results not found", ErrParseFailed, scope)
	}

	recognized, partial := false, false
	for n := range websiteElements(box) {
		if hasClass(n, "notFound") {
			empty = true
		}
		if hasClass(n, "fuzzyMatchesLine") {
			partial = true
		}
		switch {
		case scope == ScopeCategories && n.Data == "a":
			m := websiteCategory.FindStringSubmatch(attr(n, "href"))
			if m == nil {
				continue
			}
			recognized = true
			if name := nodeText(n); name != "" && localMatch(query, name) {
				out.Entries = append(out.Entries, SearchEntry{Category: m[1], Name: name})
			}
		case scope == ScopeBooklists && n.Data == "z-booklist":
			title := plainHTML(attr(n, "topic"))
			if title != "" {
				recognized = true
				out.Entries = append(out.Entries, SearchEntry{Name: title, Author: plainHTML(attr(n, "author")),
					Description: plainHTML(cmp.Or(attr(n, "short_description"), attr(n, "description"))), Count: plainHTML(attr(n, "quantity"))})
			}
		case scope == ScopeAlerts && (hasClass(n, "zalert-query") || hasClass(n, "zalert-title") || attr(n, "data-query") != ""):
			title := cmp.Or(plainHTML(attr(n, "data-query")), nodeText(n))
			if title != "" {
				recognized = true
				if localMatch(query, title) {
					out.Entries = append(out.Entries, SearchEntry{Name: title})
				}
			}
		case n.Data == "z-bookcard" && scope != ScopeBooklists && scope != ScopeCategories && scope != ScopeAlerts:
			b := websiteBook(n)
			if b.Name == "" {
				continue
			}
			recognized = true
			b.Match = websiteCardMatch(n, box, partial)
			if scope == ScopeRequests || scope == ScopeMyRequests {
				out.Entries = append(out.Entries, SearchEntry{Name: b.Name, ISBN: b.ISBN, Author: strings.Join(b.Authors, ", ")})
			} else if scope != ScopeUploads || localMatch(query, strings.Join([]string{b.Name, strings.Join(b.Authors, " "), b.ISBN, b.Publisher}, " ")) {
				out.Books = append(out.Books, b)
			}
		}
	}
	if !recognized && !empty {
		return SearchResult{}, fmt.Errorf("%w: unrecognized %s results", ErrParseFailed, scope)
	}
	return out, nil
}

func websiteCardMatch(card, box *html.Node, partial bool) string {
	if partial {
		return "partial"
	}
	for p := range card.Ancestors() {
		if p == box {
			break
		}
		if hasClass(p, "exactMatch") {
			return "full"
		}
		if hasClass(p, "fuzzyMatch") {
			return "partial"
		}
	}
	return ""
}

// Website page sizes are fixed. Apply the user's cap after all filters and
// report any remaining hits on the same page. Only the category index is
// downloaded in full and can be paged locally.
func (r *SearchResult) limitWebsitePage(scope SearchScope, count int) {
	if scope == ScopeCategories {
		r.TotalPages = (len(r.Entries) + count - 1) / count
		if r.Page > r.TotalPages {
			r.Entries = nil
			return
		}
		start := (r.Page - 1) * count
		r.Entries = r.Entries[start:min(start+count, len(r.Entries))]
		return
	}
	r.Omitted = max(0, len(r.Books)+len(r.Entries)-count)
	r.Books = r.Books[:min(len(r.Books), count)]
	r.Entries = r.Entries[:min(len(r.Entries), count)]
}
