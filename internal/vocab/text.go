// Package vocab makes vocabulary cards for reading a printed book: the
// reader marks what they don't understand in one chapter, Claude works out
// their level from it, and every chapter gets a card of the words and
// phrases they will likely stumble on, with print page numbers.
package vocab

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"

	"github.com/huyphung1602/tome/internal/epub"
)

// Para is one paragraph of plain text. Breaks are the print page breaks
// inside it, as byte offsets into Text.
type Para struct {
	Text    string  `json:"text"`
	Heading bool    `json:"heading,omitempty"`
	Page    int     `json:"page,omitempty"` // print page the paragraph starts on, 0 if unknown
	Breaks  []Break `json:"breaks,omitempty"`
}

type Break struct {
	At   int `json:"at"`
	Page int `json:"page"`
}

// Chapter is a spine document's text.
type Chapter struct {
	Index int    `json:"index"` // position in the book's spine
	Title string `json:"title"`
	Paras []Para `json:"paras"`
	Words int    `json:"words"`
}

// Text is the chapter as plain text, one paragraph per line.
func (c Chapter) Text() string {
	var b strings.Builder
	for i, p := range c.Paras {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(p.Text)
	}
	return b.String()
}

// PageAt is the print page at a byte offset of Text, 0 if the book has none.
func (c Chapter) PageAt(off int) int {
	page, pos := 0, 0
	for _, p := range c.Paras {
		if p.Page != 0 && pos <= off {
			page = p.Page
		}
		for _, b := range p.Breaks {
			if pos+b.At <= off {
				page = b.Page
			}
		}
		pos += len(p.Text) + 1
		if pos > off {
			break
		}
	}
	return page
}

// Pages is the first and last print page of the chapter.
func (c Chapter) Pages() (first, last int) {
	for _, p := range c.Paras {
		for _, n := range append([]int{p.Page}, breakPages(p.Breaks)...) {
			if n == 0 {
				continue
			}
			if first == 0 {
				first = n
			}
			last = n
		}
	}
	return
}

func breakPages(bs []Break) []int {
	out := make([]int, len(bs))
	for i, b := range bs {
		out[i] = b.Page
	}
	return out
}

// MinWords is how long a spine document must be to count as a chapter of
// the story rather than front or back matter.
const MinWords = 500

// Chapters returns the book's chapters with real text, in reading order.
func Chapters(book *epub.Book) []Chapter {
	titles := map[string]string{}
	for _, t := range book.TOC {
		if _, ok := titles[t.Path]; !ok {
			titles[t.Path] = t.Title
		}
	}
	var out []Chapter
	for i, ch := range book.Chapters {
		c := Extract(ch.HTML)
		c.Index = i
		if c.Words < MinWords {
			continue
		}
		c.Title = titles[ch.Path]
		if c.Title == "" && len(c.Paras) > 0 && c.Paras[0].Heading {
			c.Title = c.Paras[0].Text
		}
		if c.Title == "" {
			c.Title = fmt.Sprintf("Chapter %d", len(out)+1)
		}
		out = append(out, c)
	}
	return out
}

var blocks = map[string]bool{
	"p": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"li": true, "dt": true, "dd": true, "pre": true, "td": true, "th": true, "figcaption": true,
}

// a page break's id: pagebreak-rw_12, page12, page_12
var pageID = regexp.MustCompile(`(?i)page[^0-9]*?([0-9]+)$`)
var digits = regexp.MustCompile(`[0-9]+`)

// pageBreak reports the print page an element marks the start of.
func pageBreak(n *html.Node) (int, bool) {
	var typ, role, id, title, label string
	for _, a := range n.Attr {
		switch a.Key {
		case "epub:type":
			typ = a.Val
		case "role":
			role = a.Val
		case "id":
			id = a.Val
		case "title":
			title = a.Val
		case "aria-label":
			label = a.Val
		}
	}
	if strings.Contains(typ, "pagebreak") || role == "doc-pagebreak" {
		for _, s := range []string{title, label, id, nodeText(n)} {
			if m := digits.FindString(s); m != "" {
				p, _ := strconv.Atoi(m)
				return p, true
			}
		}
		return 0, false
	}
	if m := pageID.FindStringSubmatch(id); m != nil {
		p, _ := strconv.Atoi(m[1])
		return p, true
	}
	return 0, false
}

// Extract reads a chapter document's paragraphs and print page breaks.
func Extract(doc []byte) Chapter {
	root, err := html.Parse(bytes.NewReader(doc))
	if err != nil {
		return Chapter{}
	}
	var c Chapter
	page := 0 // the current print page
	var cur *Para
	var buf strings.Builder
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "head", "rt":
				return
			case "br":
				if cur != nil {
					buf.WriteByte(' ')
				}
			}
			if p, ok := pageBreak(n); ok {
				page = p
				if cur != nil {
					cur.Breaks = append(cur.Breaks, Break{At: buf.Len(), Page: p})
				}
			}
			if blocks[n.Data] && cur == nil && !hasBlock(n) {
				cur = &Para{Page: page, Heading: n.Data[0] == 'h' && len(n.Data) == 2}
				buf.Reset()
				for k := n.FirstChild; k != nil; k = k.NextSibling {
					walk(k)
				}
				finish(&c, cur, buf.String())
				cur = nil
				return
			}
		}
		if n.Type == html.TextNode && cur != nil {
			buf.WriteString(n.Data)
		}
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			walk(k)
		}
	}
	walk(root)
	for _, p := range c.Paras {
		c.Words += len(strings.Fields(p.Text))
	}
	return c
}

// finish collapses a paragraph's white space, moving its page breaks with
// the text, and keeps it if it has any words.
func finish(c *Chapter, p *Para, raw string) {
	var b strings.Builder
	bi := 0
	space := true // drop leading space
	for i, r := range raw {
		for bi < len(p.Breaks) && p.Breaks[bi].At <= i {
			p.Breaks[bi].At = b.Len()
			bi++
		}
		if r == ' ' || r == '\n' || r == '\t' || r == '\r' || r == ' ' {
			if !space {
				b.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		b.WriteRune(r)
	}
	text := strings.TrimRight(b.String(), " ")
	for ; bi < len(p.Breaks); bi++ {
		p.Breaks[bi].At = len(text)
	}
	if strings.TrimSpace(text) == "" {
		return
	}
	// a break after the last word starts the next paragraph's page
	var keep []Break
	for _, br := range p.Breaks {
		if br.At >= len(text) {
			continue
		}
		if br.At == 0 {
			p.Page = br.Page
			continue
		}
		keep = append(keep, br)
	}
	p.Breaks, p.Text = keep, text
	c.Paras = append(c.Paras, *p)
}

func hasBlock(n *html.Node) bool {
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		if k.Type == html.ElementNode && (blocks[k.Data] || hasBlock(k)) {
			return true
		}
	}
	return false
}

func nodeText(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		b.WriteString(nodeText(k))
	}
	return b.String()
}

// clip shortens s to n runes.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
