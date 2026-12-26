package cli

import (
	"fmt"
	"os"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	zlib "github.com/heartleo/zlib/internal/zlib"
	"github.com/mattn/go-runewidth"
	"github.com/spf13/cobra"
)

const defaultSearchPageSize = 50

var searchCmd = &cobra.Command{
	Use:   "search [query]",
	Short: "Search books, articles or website collections",
	Long:  "Search books by default. Use --type article for a DOI or --type both for separate catalog results. Use title:, author:, publisher: or -word in the query, or pass structured fields. Without a query, open the search form.",
	Example: `  zlib search --type both --title "blue sky" --exclude pdf
  zlib search --author "A Writer" --publisher "Example Press" --strict
  zlib search --scope website --type both --title "atlas" --exclude draft --strict
  zlib search --fulltext --phrase "blue sky"
  zlib search --scope categories art
  zlib search --category 1 painting`,
	RunE: func(cmd *cobra.Command, args []string) error {
		jsonOut, _ := cmd.Flags().GetBool("json")

		opts, err := searchOptsFromFlags(cmd)
		if err != nil {
			return err
		}
		var fields zlib.SearchFields
		fields.Title, _ = cmd.Flags().GetString("title")
		fields.Author, _ = cmd.Flags().GetString("author")
		fields.Publisher, _ = cmd.Flags().GetString("publisher")
		fields.Exclude, _ = cmd.Flags().GetStringArray("exclude")
		if len(args) == 0 && fields.Query("") == "" && (opts == nil || opts.Scope != zlib.ScopeCategories) {
			if jsonOut {
				return fmt.Errorf("--json requires a search query (interactive mode has no JSON output)")
			}
			fullTitle, _ := cmd.Flags().GetBool("full-title")
			// Check the session before the filter form opens, so a signed-out
			// user is not asked to fill it in first.
			c, err := loadClient()
			if err != nil {
				return err
			}
			selected, err := interactiveSearch(c, opts, fullTitle)
			if err != nil {
				return err
			}
			if selected.selectedID == "" {
				return nil
			}
			dir, err := destDirFlag(cmd)
			if err != nil {
				return err
			}
			deliver := deliveryFlags(cmd)

			model := newDownloadModel(selected.selectedID, dir, c)
			model.autoKindle = selected.kindleShortcut
			model.noEmbed = selected.selectedArticle()
			return runDownload(model, deliver, cmd)
		}

		query, err := searchQuery(strings.Join(args, " "), fields, opts)
		if err != nil {
			return err
		}
		page, _ := cmd.Flags().GetInt("page")
		count, _ := cmd.Flags().GetInt("count")
		fullTitle, _ := cmd.Flags().GetBool("full-title")
		c, err := loadClient()
		if err != nil {
			return err
		}
		result, err := c.SearchContext(cmd.Context(), query, page, count, opts)
		if err != nil {
			return err
		}

		if jsonOut {
			result.Books = downloadableBooks(result.Books)
			return printJSON(result)
		}

		if result.Omitted > 0 {
			lipgloss.Fprintf(os.Stdout, "%d more results on this website page. Use --count 50 to show up to 50.\n", result.Omitted)
		}
		if len(result.Entries) > 0 {
			printSearchEntries(result)
			return nil
		}
		if label := catalogSummary(result.Catalogs); label != "" {
			lipgloss.Fprintln(os.Stdout, label)
		}
		if result.Filtered > 0 {
			lipgloss.Fprintf(os.Stdout, "%d results hidden by strict metadata checks on page %d of %d\n", result.Filtered, result.Page, result.TotalPages)
		}
		if len(result.Books) == 0 {
			if result.Filtered != 0 || result.Page > 1 || result.TotalPages > 1 || len(result.Catalogs) != 0 {
				lipgloss.Fprintf(os.Stdout, "%s No matches on this page for %q\n", pageLabel(result.Page, result.TotalPages), query)
			} else {
				lipgloss.Fprintf(os.Stdout, "%s No results found for %q\n", colorRed(symbolError), query)
			}
			return nil
		}

		lipgloss.Fprintf(os.Stdout, "%s Found %s · Page %d / %d\n\n",
			colorGreen(symbolSuccess),
			colorBold(fmt.Sprintf("%d results", len(result.Books))),
			result.Page, result.TotalPages,
		)

		readOnly := false
		rows := make([][]string, 0, len(result.Books))
		for i, b := range result.Books {
			id := bookCommandID(b)
			if id == "" {
				id = "-"
				readOnly = true
			}
			authors := strings.Join(b.Authors, ", ")
			title := b.Name
			if !fullTitle {
				title = runewidth.Truncate(title, 40, "")
			}
			if len(result.Catalogs) > 0 {
				title = "[" + string(b.ContentType) + "] " + title
			}
			if b.Match == "partial" || b.Match == "possible_partial" || b.Match == "unverified" {
				title += "\n" + strings.ReplaceAll(b.Match, "_", " ")
			}
			if b.DOI != "" {
				title += "\nDOI: " + bookCell(b.DOI)
			}
			ext := strings.ToUpper(b.Extension)
			if ext == "" {
				ext = "-"
			}
			size := b.Size
			if size == "" {
				size = "-"
			}
			year := b.Year
			if year == "" || year == "0" {
				year = "-"
			}
			rating := b.Rating
			if rating == "" {
				rating = "-"
			}
			rows = append(rows, []string{
				fmt.Sprintf("%d", i+1), id,
				title,
				runewidth.Truncate(authors, 20, ""),
				year, ext, size, rating,
			})
		}

		t := table.New().
			Border(lipgloss.RoundedBorder()).
			BorderStyle(lipgloss.NewStyle().Foreground(currentTheme.Accent)).
			Headers("#", "ID", "Title", "Authors", "Year", "Format", "Size", "Rating").
			Rows(rows...).
			StyleFunc(func(row, col int) lipgloss.Style {
				pad := lipgloss.NewStyle().PaddingLeft(1).PaddingRight(1)
				if row == table.HeaderRow {
					return pad.Bold(true).Foreground(currentTheme.Accent)
				}
				switch col {
				case 1: // ID
					return pad.Foreground(currentTheme.Link)
				case 2: // Title
					return pad.Foreground(currentTheme.Title)
				case 5: // Format
					return pad.Foreground(extLipglossColor(rows[row][5]))
				case 7: // Rating
					return pad.Foreground(currentTheme.Success)
				case 0, 3, 4, 6: // #, Authors, Year, Size
					return pad.Foreground(currentTheme.Muted)
				}
				return pad
			})

		lipgloss.Fprintln(os.Stdout, t)
		if readOnly {
			lipgloss.Fprintln(os.Stdout, "Rows without an ID are read-only. Search the catalog by title, ISBN or DOI to find an edition.")
		}
		return nil
	},
}

// bookIDFromURL extracts the alphanumeric book ID from a URL like
// https://z-library.sk/book/2RAqApzDRL/title.html
func bookIDFromURL(u string) string {
	parts := strings.Split(u, "/")
	for i, p := range parts {
		if p == "book" && i+1 < len(parts) {
			return parts[i+1]
		}
	}
	return u
}

// downloadableBooks rewrites each book's ID to the id:hash reference that
// `zlib download` accepts, so every --json book list can be piped into it. An
// empty list stays a JSON array rather than null.
func downloadableBooks(books []zlib.Book) []zlib.Book {
	if books == nil {
		return []zlib.Book{}
	}
	for i, b := range books {
		if id := bookCommandID(b); id != "" {
			books[i].ID = id
		}
	}
	return books
}

func bookCommandID(book zlib.Book) string {
	if book.ID != "" && book.Hash != "" {
		return book.ID + ":" + book.Hash
	}
	id := bookIDFromURL(book.URL)
	if id == book.URL {
		return ""
	}
	return id
}

func historyCommandID(item zlib.DownloadHistoryItem) string {
	if item.ID != "" && item.Hash != "" {
		return item.ID + ":" + item.Hash
	}
	id := bookIDFromURL(item.URL)
	if id == item.URL {
		return ""
	}
	return id
}

func printSearchEntries(result zlib.SearchResult) {
	lipgloss.Fprintln(os.Stdout, pageLabel(result.Page, result.TotalPages))
	for i, e := range result.Entries {
		id := fmt.Sprint(i + 1)
		if e.Category != "" {
			id = "--category " + e.Category
		}
		lipgloss.Fprintf(os.Stdout, "%s  %s\n", id, joinStatus(bookCell(e.Name), bookCell(e.Author), bookCell(e.ISBN), bookCell(e.Count)))
		if e.Description != "" {
			lipgloss.Fprintf(os.Stdout, "  %s\n", bookCell(e.Description))
		}
	}
}

func searchOptsFromFlags(cmd *cobra.Command) (*zlib.SearchOptions, error) {
	rawType, err := cmd.Flags().GetString("type")
	if err != nil {
		return nil, err
	}
	catalog := zlib.ContentType(rawType)
	if catalog == "" {
		return nil, fmt.Errorf("search type cannot be empty: use book, article or both")
	}
	scope, _ := cmd.Flags().GetString("scope")
	category, _ := cmd.Flags().GetString("category")
	fulltext, _ := cmd.Flags().GetBool("fulltext")
	phrase, _ := cmd.Flags().GetBool("phrase")
	strict, _ := cmd.Flags().GetBool("strict")
	if fulltext {
		if scope != "" && scope != string(zlib.ScopeFullText) {
			return nil, fmt.Errorf("--fulltext conflicts with --scope %s", scope)
		}
		scope = string(zlib.ScopeFullText)
	}
	exts, _ := cmd.Flags().GetStringArray("ext")
	formats, _ := cmd.Flags().GetStringArray("format")
	exts = append(exts, formats...)
	if catalog == zlib.ContentBook && (scope == "" || scope == "catalog") && category == "" && !phrase && !cmd.Flags().Changed("ext") && !cmd.Flags().Changed("format") {
		defaults, err := defaultSearchOptions()
		if err != nil {
			return nil, err
		}
		if defaults != nil {
			for _, ext := range defaults.Extensions {
				exts = append(exts, ext.String())
			}
		}
	}
	from, _ := cmd.Flags().GetInt("from-year")
	to, _ := cmd.Flags().GetInt("to-year")
	langs, _ := cmd.Flags().GetStringArray("language")
	exact, _ := cmd.Flags().GetBool("exact")
	orderRaw, _ := cmd.Flags().GetString("order")
	return searchOptions(searchFilterValues{
		ContentType: catalog,
		Scope:       zlib.SearchScope(scope),
		Category:    category,
		Phrase:      phrase,
		Strict:      strict,
		Extensions:  exts,
		Languages:   langs,
		FromYear:    from,
		ToYear:      to,
		Exact:       exact,
		Order:       orderRaw,
	})
}

func init() {
	addSearchFlags(searchCmd)
}

func addSearchFlags(searchCmd *cobra.Command) {
	searchCmd.Flags().String("type", "book", "Search catalog: book, article or both")
	searchCmd.Flags().String("scope", "", "Search scope: "+searchScopeHelp)
	searchCmd.Flags().String("category", "", "Search inside a category by numeric ID (see --scope categories)")
	searchCmd.Flags().Bool("fulltext", false, "Search book contents on the website")
	searchCmd.Flags().Bool("phrase", false, "Search book contents for a phrase of at least two words")
	searchCmd.Flags().Bool("strict", false, "Keep only hits verified against the visible metadata on this page")
	searchCmd.Flags().String("title", "", "Match terms in the title")
	searchCmd.Flags().String("author", "", "Match terms in the author field")
	searchCmd.Flags().String("publisher", "", "Match terms in the publisher field")
	searchCmd.Flags().StringArray("exclude", nil, "Exclude each word or format (repeatable)")
	searchCmd.Flags().IntP("page", "p", 1, "Page number")
	searchCmd.Flags().IntP("count", "n", defaultSearchPageSize, "Results per catalog page (website pages are capped locally)")
	addDestDirFlag(searchCmd)
	addDeliveryFlags(searchCmd)
	searchCmd.Flags().StringArray("ext", nil, "Filter by file extension, e.g. epub or pdf (repeatable)")
	searchCmd.Flags().StringArray("format", nil, "Alias for --ext")
	searchCmd.Flags().Int("from-year", 0, "Earliest publication year")
	searchCmd.Flags().Int("to-year", 0, "Latest publication year")
	searchCmd.Flags().StringArray("language", nil, "Filter by language (repeatable)")
	searchCmd.Flags().Bool("exact", false, "Match the query exactly")
	searchCmd.Flags().String("order", "", "Sort: popular, bestmatch, date, titleA, title, year, filesize, filesizeA")
	searchCmd.Flags().Bool("full-title", false, "Show full titles in the results table")
	searchCmd.Flags().Bool("json", false, "Print results as JSON (non-interactive)")
}
