package zlib

import (
	"net/url"
	"regexp"
	"strings"
)

// A DOI may contain punctuation, including additional slashes and plus signs.
var doiSyntax = regexp.MustCompile(`^10\.[0-9]{4,9}/[^\p{Z}\p{Cc}]+$`)

// Only unwrap resolver links in an explicitly selected article search.
// Keep literal DOI punctuation intact and decode URL paths exactly once.
func articleQuery(query string) string {
	if !strings.Contains(strings.ToLower(query), "doi.org/") {
		return query
	}
	words := strings.Fields(query)
	changed := false
	for i, word := range words {
		// Field prefixes scope every following word until the next prefix.
		if prefix, _, ok := strings.Cut(strings.ToLower(word), ":"); ok && (prefix == "title" || prefix == "author" || prefix == "publisher") {
			break
		}
		if id := resolverDOI(word); id != "" {
			words[i], changed = id, true
		}
	}
	if !changed {
		return query
	}
	return strings.Join(words, " ")
}

func resolverDOI(word string) string {
	link, err := url.Parse(word)
	if err == nil && link.User == nil && (link.Scheme == "http" || link.Scheme == "https") {
		switch strings.ToLower(link.Host) {
		case "doi.org", "dx.doi.org":
			if id, ok := strings.CutPrefix(link.Path, "/"); ok && doiSyntax.MatchString(id) {
				return id
			}
		}
	}
	return ""
}
