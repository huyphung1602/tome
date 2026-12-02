package vocab

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Entry is a card line placed in the book: where it is and the words
// around it, so it can be spotted on the printed page.
type Entry struct {
	Item
	Page   int    `json:"page,omitempty"`
	Before string `json:"before"` // a few words before, for finding it on the page
	After  string `json:"after"`
	At     int    `json:"at"`              // byte offset in the chapter text
	Added  bool   `json:"added,omitempty"` // the reader added it while reading
}

// fold makes text comparable: lower case, straight quotes and dashes.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '’', '‘', 'ʼ':
			return '\''
		case '“', '”':
			return '"'
		case '–', '—':
			return '-'
		}
		return unicode.ToLower(r)
	}, s)
}

// Place finds each item in the chapter and drops those that aren't there,
// which Claude made up or misquoted. Entries come out in reading order;
// an item found twice keeps its first place.
func Place(ch Chapter, items []Item) []Entry {
	text := ch.Text()
	hay := fold(text)
	idx := runeOffsets(text, hay) // folding ’ to ' changes byte lengths
	var out []Entry
	seen := map[string]bool{}
	from := 0
	for _, it := range items {
		it.Text = strings.TrimSpace(it.Text)
		key := fold(it.Text)
		if key == "" || seen[key] {
			continue
		}
		// items come in order: look after the previous one first
		at := find(hay, key, from)
		if at < 0 {
			at = find(hay, key, 0)
		}
		if at < 0 {
			continue
		}
		seen[key] = true
		start := idx(at)
		end := idx(at + len(key))
		e := Entry{Item: it, At: start, Page: ch.PageAt(start)}
		e.Text = text[start:end]
		e.Before, e.After = around(text, start, end)
		if it.Level < 1 || it.Level > 3 {
			e.Level = 2
		}
		out = append(out, e)
		from = at
	}
	sortEntries(out)
	return out
}

// find looks for key at word boundaries.
func find(hay, key string, from int) int {
	for from <= len(hay) {
		i := strings.Index(hay[from:], key)
		if i < 0 {
			return -1
		}
		i += from
		if boundary(hay, i, i+len(key)) {
			return i
		}
		from = i + 1
	}
	return -1
}

func boundary(s string, i, j int) bool {
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	if i > 0 {
		if r, _ := utf8.DecodeLastRuneInString(s[:i]); word(r) {
			if r0, _ := utf8.DecodeRuneInString(s[i:]); word(r0) {
				return false
			}
		}
	}
	if j < len(s) {
		if r, _ := utf8.DecodeRuneInString(s[j:]); word(r) {
			if r0, _ := utf8.DecodeLastRuneInString(s[:j]); word(r0) {
				return false
			}
		}
	}
	return true
}

// runeOffsets maps a byte offset in folded to the same place in text.
func runeOffsets(text, folded string) func(int) int {
	if len(text) == len(folded) {
		return func(i int) int { return i }
	}
	return func(i int) int {
		n := utf8.RuneCountInString(folded[:i])
		off := 0
		for ; n > 0; n-- {
			_, w := utf8.DecodeRuneInString(text[off:])
			off += w
		}
		return off
	}
}

// around returns up to five words before and three after, within the
// same paragraph, with the spacing that joins them to the item.
func around(text string, start, end int) (before, after string) {
	ps := strings.LastIndexByte(text[:start], '\n') + 1
	pe := strings.IndexByte(text[end:], '\n')
	if pe < 0 {
		pe = len(text)
	} else {
		pe += end
	}
	bw := strings.Fields(text[ps:start])
	if len(bw) > 5 {
		bw = bw[len(bw)-5:]
		before = "…" + strings.Join(bw, " ")
	} else {
		before = strings.Join(bw, " ")
	}
	if before != "" && strings.HasSuffix(text[ps:start], " ") {
		before += " "
	}
	aw := strings.Fields(text[end:pe])
	sep := ""
	if strings.HasPrefix(text[end:pe], " ") {
		sep = " "
	}
	if len(aw) > 3 {
		after = sep + strings.Join(aw[:3], " ") + "…"
	} else {
		after = sep + strings.Join(aw, " ")
	}
	return
}

func sortEntries(es []Entry) {
	for i := 1; i < len(es); i++ {
		for j := i; j > 0 && es[j].At < es[j-1].At; j-- {
			es[j], es[j-1] = es[j-1], es[j]
		}
	}
}

// Fold is how card text is compared: lower case, straight quotes and
// dashes. Readers of the cards match text the same way.
func Fold(s string) string { return fold(s) }
