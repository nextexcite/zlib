package zlib

import (
	"strings"
	"unicode"
)

// SearchFields builds the same expression as the website. Prefixes stay
// active until the next prefix, so global exclusions precede scoped terms.
type SearchFields struct {
	Title, Author, Publisher string
	Exclude                  []string
}

func (f SearchFields) Query(raw string) string {
	parts := make([]string, 0, 5)
	for _, value := range f.Exclude {
		for _, word := range strings.Fields(value) {
			word = strings.TrimLeft(word, "-")
			if word == "" {
				continue
			}
			// The website tokenizes Han text one character at a time.
			var run strings.Builder
			flush := func() {
				if run.Len() > 0 {
					parts = append(parts, "-"+run.String())
					run.Reset()
				}
			}
			for _, r := range word {
				if unicode.Is(unicode.Han, r) {
					flush()
					parts = append(parts, "-"+string(r))
				} else {
					run.WriteRune(r)
				}
			}
			flush()
		}
	}
	if raw = strings.TrimSpace(raw); raw != "" {
		parts = append(parts, raw)
	}
	for _, field := range []struct{ prefix, value string }{
		{"title:", f.Title}, {"author:", f.Author}, {"publisher:", f.Publisher},
	} {
		if v := strings.TrimSpace(field.value); v != "" {
			parts = append(parts, field.prefix+v)
		}
	}
	return strings.Join(parts, " ")
}

type searchTerm struct {
	field, word string
	exclude     bool
}

func searchTerms(query string) []searchTerm {
	var terms []searchTerm
	var field string
	for _, word := range strings.Fields(strings.ToLower(query)) {
		if name, tail, ok := strings.Cut(word, ":"); ok {
			switch name {
			case "title", "author", "publisher":
				field, word = name, tail
			}
		}
		word, exclude := strings.CutPrefix(word, "-")
		if word != "" {
			terms = append(terms, searchTerm{field, word, exclude})
		}
	}
	return terms
}

// Compare only visible metadata. This is a literal check, not a claim about
// the server's ranking, stemming, stop words or the contents of the file.
func (b Book) metadataMatch(terms []searchTerm) string {
	fields := map[string]string{
		"title":     strings.ToLower(b.Name),
		"author":    strings.ToLower(strings.Join(b.Authors, " ")),
		"publisher": strings.ToLower(b.Publisher),
	}
	fields[""] = strings.Join([]string{fields["title"], fields["author"], fields["publisher"],
		strings.ToLower(b.Extension), b.Year}, " ")
	status := "metadata"
	for _, term := range terms {
		value := strings.TrimSpace(fields[term.field])
		word := term.word
		// Identifier suffixes can contain ordinary words. Treat identifiers
		// as complete values, never as a bag of words to include or exclude.
		if term.field == "" {
			id := normalizeISBN(word)
			switch {
			case doiSyntax.MatchString(word):
				value = strings.ToLower(b.DOI)
			case validISBN10(id) || validISBN13(id):
				word = id
				value = strings.TrimSpace(strings.Join([]string{normalizeISBN(b.ISBN), b.ISBN10, b.ISBN13}, " "))
			}
		}
		if value == "" {
			status = "unverified"
			continue
		}
		if containsTerm(value, word) == term.exclude {
			return "possible_partial"
		}
	}
	return status
}

func containsTerm(value, word string) bool {
	if doiSyntax.MatchString(word) {
		return strings.EqualFold(value, word)
	}
	if strings.ContainsFunc(word, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		return strings.Contains(value, word)
	}
	// A word such as "art" must not exclude "earth". Treat punctuation
	// between words as a separator, including in initials and file names.
	isSeparator := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) }
	tokens := strings.FieldsFunc(value, isSeparator)
	parts := strings.FieldsFunc(word, isSeparator)
	if len(parts) == 0 {
		return strings.Contains(value, word)
	}
	for _, part := range parts {
		found := false
		for _, token := range tokens {
			if token == part {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (r *SearchResult) checkMatches(query string, strict bool) {
	terms := searchTerms(query)
	if len(terms) == 0 {
		return
	}
	kept := r.Books[:0]
	for _, b := range r.Books {
		match := b.metadataMatch(terms)
		if strict && (b.Match == "partial" || match != "metadata") {
			r.Filtered++
			continue
		}
		if b.Match == "" && (strict || match != "metadata") {
			b.Match = match
		}
		kept = append(kept, b)
	}
	r.Books = kept
}
