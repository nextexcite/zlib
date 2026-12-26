package cli

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/heartleo/zlib/internal/zlib"
)

// Keep the most common choices on the Type row. The scope picker also
// exposes website searches without adding a row to the compact form.
type searchTarget struct {
	label   string
	catalog zlib.ContentType
	scope   zlib.SearchScope
	phrase  bool
}

var searchTargets = []searchTarget{
	{label: "Books"},
	{label: "Articles", catalog: zlib.ContentArticle},
	{label: "Both", catalog: zlib.ContentBoth},
	{label: "Full text · words", scope: zlib.ScopeFullText},
	{label: "Full text · phrase", scope: zlib.ScopeFullText, phrase: true},
	{label: "Browse categories", scope: zlib.ScopeCategories},
	{label: "Public booklists", scope: zlib.ScopeBooklists},
	{label: "Book requests", scope: zlib.ScopeRequests},
	{label: "My active requests", scope: zlib.ScopeMyRequests},
	{label: "My uploads · current page", scope: zlib.ScopeUploads},
	{label: "My Z-Alerts · current page", scope: zlib.ScopeAlerts},
	{label: "Website · books", scope: zlib.ScopeWebsite},
	{label: "Website · articles", scope: zlib.ScopeWebsite, catalog: zlib.ContentArticle},
	{label: "Website · both", scope: zlib.ScopeWebsite, catalog: zlib.ContentBoth},
}

func (m searchFilterForm) targetIndex() int {
	for i, t := range searchTargets {
		if t.scope == zlib.ScopeCategories && m.scope == zlib.ScopeCategory ||
			t.catalog == m.catalog && t.scope == m.scope && t.phrase == m.phrase {
			return i
		}
	}
	return 0
}

func (m searchFilterForm) articles() bool {
	return m.catalog == zlib.ContentArticle
}

// Swap through the book selection so a default like EPUB never narrows a
// different catalog or a website search. Preserve each selection on return.
type searchFormatMemory struct {
	otherFormats, bothFormats, websiteFormats []zlib.Extension
}

func (m *searchFilterForm) swapFormats(catalog zlib.ContentType, scope zlib.SearchScope) {
	switch {
	case scope != "":
		m.extensions, m.websiteFormats = m.websiteFormats, m.extensions
	case catalog == zlib.ContentBoth:
		m.extensions, m.bothFormats = m.bothFormats, m.extensions
	case catalog == zlib.ContentArticle:
		m.extensions, m.otherFormats = m.otherFormats, m.extensions
	}
}

func (m *searchFilterForm) cycleCatalog(delta int) {
	index := m.targetIndex()
	if m.scope != "" {
		// Leave the website selection at the nearest end of the catalog row.
		index = 0
		if delta > 0 {
			index = -1
		}
	}
	m.chooseTarget((index + delta + 3) % 3)
}

func (m *searchFilterForm) chooseTarget(index int) {
	t := searchTargets[index]
	m.swapFormats(m.catalog, m.scope)
	m.swapFormats(t.catalog, t.scope)
	m.catalog, m.scope, m.phrase, m.category = t.catalog, t.scope, t.phrase, ""
	if !m.scope.Metadata() {
		m.strict = false
	}
	m.message = ""
}

func (m searchFilterForm) recordsOnly() bool {
	return m.scope.Records() || m.scope == zlib.ScopeUploads
}

func scopeLabel(o *zlib.SearchOptions) string {
	if o == nil {
		return ""
	}
	if o.Scope == zlib.ScopeCategory {
		return "Category " + o.Category
	}
	for _, t := range searchTargets {
		if o.Scope != "" && o.Scope == t.scope && o.Phrase == t.phrase && (o.ContentType == t.catalog || o.ContentType == zlib.ContentBook && t.catalog == "") {
			return t.label
		}
	}
	return ""
}

func (m searchFilterForm) pickerSelected(i int) bool {
	switch m.picker {
	case fieldCatalog:
		return m.targetIndex() == i
	case fieldLanguages:
		return slices.Contains(m.languages, searchLanguages[i])
	case fieldFormats:
		return slices.Contains(m.extensions, searchFormats[i])
	case fieldSort:
		return m.order == searchSorts[i].value
	}
	return false
}

func (m searchSelectModel) searchNotice() string {
	if m.filtered > 0 {
		return fmt.Sprintf("%d hidden by strict checks", m.filtered)
	}
	if m.cursor < len(m.books) && m.cursor >= 0 {
		switch match := m.books[m.cursor].Match; match {
		case "partial", "possible_partial", "unverified":
			return strings.ReplaceAll(match, "_", " ")
		}
	}
	return ""
}

func (m searchSelectModel) entriesView(status string) tea.View {
	width := max(1, m.width-2)
	visible := max(1, m.height-10)
	start := visibleListOffset(m.listOffset, m.cursor, len(m.entries), visible)
	var lines []string
	for i := start; i < min(start+visible, len(m.entries)); i++ {
		entry := m.entries[i]
		label := joinStatus(entry.Name, entry.Author)
		if entry.Category != "" {
			label = entry.Category + "  " + entry.Name
		}
		lines = append(lines, selectionRow(label, i == m.cursor, width))
	}
	entry := m.entries[m.cursor]
	lines = append(lines, "", ansi.Truncate(bookCell(entry.Name), width, "…"))
	if entry.Category != "" {
		lines = append(lines, "Enter to search within this category")
	} else {
		detail := joinStatus(entry.Author, entry.ISBN, entry.Count, entry.Description)
		if detail != "" {
			rows := strings.Split(ansi.Wrap(bookCell(detail), width, ""), "\n")
			lines = append(lines, rows[:min(2, len(rows))]...)
		}
	}
	refine := "/"
	if m.inShell {
		refine = "Ctrl+F"
	}
	return screenView(m.width, m.height, m.searchTitle(), status, strings.Join(lines, "\n"), "",
		uiKey("↑/↓", "select"), uiKey("←/→", "page"), uiKey(refine, "search"), uiKey("esc", "back"))
}
