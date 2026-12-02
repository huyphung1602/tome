package ui

import (
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/huyphung1602/tome/internal/render"
	"github.com/huyphung1602/tome/internal/vocab"
)

// Word Wise: the hard words of a chapter, from its vocabulary card, get a
// dashed underline; a click or e shows the meaning in a popup.

// VocabChanged tells the reader a chapter's card changed (made, added to,
// ticked), here or in another window.
type VocabChanged struct{ Spine int }

type wwAddedMsg struct {
	res vocab.AddResult
	err error
}

// wwSpot is one card item found on screen, in one or more line pieces.
type wwSpot struct {
	entry  vocab.Entry
	pieces []wwPiece
}

type wwPiece struct{ line, c0, c1 int }

// Word Wise levels: which items show, by the card's level.
var wwLevels = map[int]string{3: "few", 2: "some", 1: "all"}

// SetWordWise gives the reader a book's cards. on and level are the saved
// prefs; save stores them when the reader changes them.
func (m *Model) SetWordWise(b *vocab.Book, on bool, level int, save func(on bool, level int)) {
	m.ww, m.wwOn, m.wwSave = b, on && b != nil && b.HasProfile(), save
	m.wwLevel = level
	if _, ok := wwLevels[level]; !ok {
		m.wwLevel = 2
	}
	m.wwChapter = -1
	if m.wwOn && m.initCmd == nil {
		m.initCmd = m.flashFor("word wise is on · click an underlined word, or e · w turns it off", 6*time.Second)
	}
}

// SetVocabPage lets the reader open the vocabulary page in the browser:
// open(spine, calibrate) shows it, at the marking step for that chapter
// when calibrate is set.
func (m *Model) SetVocabPage(open func(spine int, calibrate bool) error) { m.vocabPage = open }

// VocabProfile tells the reader the profile was made or revised on the
// vocabulary page.
type VocabProfile struct{}

// WebVocabPage is the vocabulary page asked for from the browser view.
type WebVocabPage struct{}

func (m *Model) openVocabPage(calibrate bool) tea.Cmd {
	if m.vocabPage == nil {
		return m.flash("run tome vocab for the vocabulary page")
	}
	open, spine := m.vocabPage, m.position().Chapter
	return func() tea.Msg { return vocabPageMsg{open(spine, calibrate)} }
}

type vocabPageMsg struct{ err error }

func (m *Model) vocabProfile() tea.Cmd {
	m.wwSpots, m.wwKnownCache = nil, nil
	if m.wwWanted && !m.wwOn {
		m.wwWanted, m.wwOn, m.wwChapter = false, true, -1
		m.wwChanged()
		return m.flash("word wise is on · your cards are made as you read")
	}
	return m.flash("your level was updated")
}

// endHint suggests updating the level once, near the end of the book.
func (m *Model) endHint() tea.Cmd {
	if m.endHinted || m.ww == nil || m.vocabPage == nil || m.notice != "" || m.percent() < 98 || !m.ww.HasCards() {
		return nil
	}
	m.endHinted = true
	return m.flashFor("finished the book? m → vocabulary updates your level from what you ticked and added", 8*time.Second)
}

// SetWebVocab sends the Word Wise state to the browser view.
func (m *Model) SetWebVocab(fn func(on bool, level int)) { m.webVocab = fn }

// toggleWordWise is w.
func (m *Model) toggleWordWise() tea.Cmd {
	switch {
	case m.ww == nil:
		return m.flash("word wise: this book has no chapters to card")
	case !m.ww.HasProfile() && m.vocabPage != nil:
		// first time: mark what you don't know in this chapter, in the browser
		m.wwWanted = true
		m.notice = "opening your browser: mark what you don't know, and word wise turns on"
		return m.openVocabPage(true)
	case !m.ww.HasProfile():
		return m.flashFor("word wise needs your level first: run tome vocab once", 5*time.Second)
	}
	m.wwOn = !m.wwOn
	m.wwChapter = -1
	m.wwChanged()
	if m.wwOn {
		return m.flash("word wise on · " + wwLevels[m.wwLevel] + " words · click one, or e")
	}
	return m.flash("word wise off")
}

// cycleLevel is W: some, all, few.
func (m *Model) cycleLevel() tea.Cmd {
	if !m.wwOn {
		return m.toggleWordWise()
	}
	m.wwLevel = map[int]int{2: 1, 1: 3, 3: 2}[m.wwLevel]
	m.wwChanged()
	return m.flash("word wise: " + wwLevels[m.wwLevel] + " words")
}

func (m *Model) wwChanged() {
	if m.wwSave != nil {
		m.wwSave(m.wwOn, m.wwLevel)
	}
	if m.webVocab != nil {
		m.webVocab(m.wwOn, m.wwLevel)
	}
}

// WordWise is whether Word Wise is on, and its level.
func (m *Model) WordWise() (on bool, level int) { return m.wwOn, m.wwLevel }

// WebWordWise is Word Wise turned on or off, or its level changed, in the
// browser view.
type WebWordWise struct {
	On    bool
	Level int
}

func (m *Model) webWordWise(msg WebWordWise) tea.Cmd {
	if msg.On != m.wwOn {
		return m.toggleWordWise() // says why when it can't
	}
	if _, ok := wwLevels[msg.Level]; ok && msg.Level != m.wwLevel {
		m.wwLevel = msg.Level
		m.wwChanged()
		return m.flash("word wise: " + wwLevels[m.wwLevel] + " words")
	}
	return nil
}

// wwEnsure asks for the cards of the chapter being read and the next.
func (m *Model) wwEnsure() {
	if !m.wwOn || m.ww == nil || m.doc == nil {
		return
	}
	if ch := m.position().Chapter; ch != m.wwChapter {
		m.wwChapter = ch
		m.ww.Ensure(ch)
	}
}

// wwStatus is Word Wise's part of the status line.
func (m *Model) wwStatus() string {
	if !m.wwOn || m.ww == nil {
		return ""
	}
	working, failed := m.ww.Status(m.position().Chapter)
	switch {
	case working:
		return " · ww …"
	case failed != "":
		return " · ww ✗"
	}
	return " · ww"
}

// shows reports whether an item is underlined at the current level.
func (m *Model) shows(e vocab.Entry, known map[string]bool) bool {
	return !known[strings.ToLower(strings.TrimSpace(e.Text))] && (e.Added || e.Level >= m.wwLevel)
}

// wwSpotsFor finds a chapter's card items on screen, once per layout.
func (m *Model) wwSpotsFor(chapter int) []wwSpot {
	if spots, ok := m.wwSpots[chapter]; ok {
		return spots
	}
	entries := m.ww.Entries(chapter)
	if len(entries) == 0 {
		return nil // not cached: the card may come later
	}
	type block struct {
		hay  string
		offs []int
		cs   []cluster
	}
	var blocks []block
	lines := m.doc.Lines
	for start := 0; start < len(lines); {
		l := lines[start]
		if l.Chapter != chapter || l.Blank() || l.Deco || l.Image > 0 {
			start++
			continue
		}
		end := start + 1
		for end < len(lines) && !lines[end].Blank() && !lines[end].Deco && lines[end].Image == 0 &&
			lines[end].Chapter == l.Chapter && lines[end].Block == l.Block {
			end++
		}
		cs := m.blockClusters(start, end, true)
		var hay strings.Builder
		offs := make([]int, 0, len(cs)+1)
		for i := range cs {
			cs[i].key = vocab.Fold(cs[i].key)
			offs = append(offs, hay.Len())
			hay.WriteString(cs[i].key)
		}
		offs = append(offs, hay.Len())
		blocks = append(blocks, block{hay.String(), offs, cs})
		start = end
	}
	var spots []wwSpot
	bi, pos := 0, 0 // items come in reading order: look after the last one first
	for _, e := range entries {
		key := vocab.Fold(strings.TrimSpace(e.Text))
		if key == "" {
			continue
		}
		fb, fp, ok := findFrom(blocks, func(i int) string { return blocks[i].hay }, key, bi, pos)
		if !ok {
			if fb, fp, ok = findFrom(blocks, func(i int) string { return blocks[i].hay }, key, 0, 0); !ok {
				continue
			}
		}
		bi, pos = fb, fp+len(key)
		b := blocks[fb]
		first, last := clusterAt(b.offs, fp), clusterAt(b.offs, fp+len(key)-1)
		if first < 0 || last < 0 {
			continue
		}
		spot := wwSpot{entry: e}
		for _, c := range b.cs[first : last+1] {
			if c.key == " " && c.width == 0 {
				continue // the space joining wrapped lines
			}
			if n := len(spot.pieces); n > 0 && spot.pieces[n-1].line == c.line {
				spot.pieces[n-1].c1 = c.col + c.width
			} else {
				spot.pieces = append(spot.pieces, wwPiece{c.line, c.col, c.col + c.width})
			}
		}
		spots = append(spots, spot)
	}
	if m.wwSpots == nil {
		m.wwSpots = map[int][]wwSpot{}
	}
	m.wwSpots[chapter] = spots
	return spots
}

// findFrom looks for key at word boundaries, from block bi at byte pos on.
func findFrom[T any](blocks []T, hay func(int) string, key string, bi, pos int) (int, int, bool) {
	for ; bi < len(blocks); bi, pos = bi+1, 0 {
		h := hay(bi)
		for pos <= len(h) {
			i := strings.Index(h[pos:], key)
			if i < 0 {
				break
			}
			i += pos
			if wordEdge(h, i) && wordEdge(h, i+len(key)) {
				return bi, i, true
			}
			pos = i + 1
		}
	}
	return 0, 0, false
}

// wordEdge reports whether offset i of s is not inside a word.
func wordEdge(s string, i int) bool {
	if i <= 0 || i >= len(s) {
		return true
	}
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	before, _ := utf8.DecodeLastRuneInString(s[:i])
	after, _ := utf8.DecodeRuneInString(s[i:])
	return !word(before) || !word(after)
}

// wwRanges is what to underline on line li.
func (m *Model) wwRanges(li int) [][2]int {
	if !m.wwOn || m.ww == nil || li >= len(m.doc.Lines) {
		return nil
	}
	ch := m.doc.Lines[li].Chapter
	known := m.wwKnown(ch)
	var out [][2]int
	for _, s := range m.wwSpotsFor(ch) {
		if !m.shows(s.entry, known) {
			continue
		}
		for _, p := range s.pieces {
			if p.line == li {
				out = append(out, [2]int{p.c0, p.c1})
			}
		}
	}
	return out
}

// wwKnown caches the ticked items of a chapter for a frame.
func (m *Model) wwKnown(ch int) map[string]bool {
	if m.wwKnownCache == nil {
		m.wwKnownCache = map[int]map[string]bool{}
	}
	k, ok := m.wwKnownCache[ch]
	if !ok {
		k = m.ww.Known(ch)
		m.wwKnownCache[ch] = k
	}
	return k
}

// wwAt is the underlined item at a screen cell of the text, if any.
func (m *Model) wwAt(p cellPos) *wwSpot {
	if !m.wwOn || m.ww == nil || p.line >= len(m.doc.Lines) {
		return nil
	}
	ch := m.doc.Lines[p.line].Chapter
	spots := m.wwSpotsFor(ch)
	known := m.wwKnown(ch)
	for i := range spots {
		if !m.shows(spots[i].entry, known) {
			continue
		}
		for _, pc := range spots[i].pieces {
			if pc.line == p.line && p.col >= pc.c0 && p.col < pc.c1 {
				return &spots[i]
			}
		}
	}
	return nil
}

// wwOnLine is the underlined items on line li, left to right.
func (m *Model) wwOnLine(li int) []*wwSpot {
	if !m.wwOn || m.ww == nil || li < 0 || li >= len(m.doc.Lines) {
		return nil
	}
	ch := m.doc.Lines[li].Chapter
	spots := m.wwSpotsFor(ch)
	known := m.wwKnown(ch)
	var out []*wwSpot
	for i := range spots {
		if !m.shows(spots[i].entry, known) {
			continue
		}
		for _, pc := range spots[i].pieces {
			if pc.line == li {
				out = append(out, &spots[i])
				break
			}
		}
	}
	return out
}

// explain is e: the popup for the first underlined item on the cursor
// line, or below it on screen; e again moves to the next on that line.
func (m *Model) explain() tea.Cmd {
	if !m.wwOn {
		return m.flash("word wise is off · w turns it on")
	}
	for li := max(m.caret, m.top); li < min(m.top+m.bodyH(), len(m.doc.Lines)); li++ {
		if spots := m.wwOnLine(li); len(spots) > 0 {
			m.openWord(spots[0], li)
			return nil
		}
	}
	return m.flash("no underlined word from the cursor down")
}

func (m *Model) openWord(s *wwSpot, line int) {
	m.wwPop = s
	m.wwPopLine = line
	m.setCursor(line)
	m.overlay = overlayWord
}

// wordKey handles keys while the popup is open.
func (m *Model) wordKey(k string) tea.Cmd {
	switch k {
	case "k":
		e := m.wwPop.entry
		ch := m.doc.Lines[m.wwPopLine].Chapter
		m.overlay, m.wwPop = overlayNone, nil
		if pos := m.ww.Pos(ch); pos >= 0 {
			m.ww.SetKnown(pos, e.Text, true) // OnChange tells the browser
			delete(m.wwKnownCache, ch)
		}
		return m.flash("“" + e.Text + "” marked known")
	case "e", "tab":
		spots := m.wwOnLine(m.wwPopLine)
		for i, s := range spots {
			if s.entry.Text == m.wwPop.entry.Text {
				m.wwPop = spots[(i+1)%len(spots)]
				return nil
			}
		}
		return nil
	}
	m.overlay, m.wwPop = overlayNone, nil
	return nil
}

// drawWord draws the popup under the item, or above it near the bottom.
func (m *Model) drawWord(rows []string) {
	s := m.wwPop
	if s == nil {
		return
	}
	innerW := min(46, max(24, m.colW-4))
	e := s.entry
	title := bold.Render(e.Text)
	if e.Page > 0 {
		page := faint.Render("p." + itoa(e.Page))
		title = ansi.Truncate(title, innerW-runewidth.StringWidth(" p."+itoa(e.Page))-1, "…")
		title += strings.Repeat(" ", max(1, innerW-ansi.StringWidth(title)-ansi.StringWidth(page))) + page
	}
	lines := []string{title}
	lines = append(lines, wrapPlain(e.Meaning, innerW)...)
	if e.Note != "" {
		for _, l := range wrapPlain(e.Note, innerW) {
			lines = append(lines, styleFor(render.Italic|render.Faint).Render(l))
		}
	}
	hint := "k known · esc close"
	if len(m.wwOnLine(m.wwPopLine)) > 1 {
		hint = "k known · e next · esc close"
	}
	lines = append(lines, "", faint.Render(hint))
	b := box(lines, innerW, -1)
	w := ansi.StringWidth(b[0])
	piece := s.pieces[0]
	for _, p := range s.pieces {
		if p.line == m.wwPopLine {
			piece = p
		}
	}
	x := max(0, min(m.w-w, m.contentX+piece.c0-2))
	y := m.textTop() + (piece.line - m.top) + 1
	if y+len(b) > m.h {
		y = m.textTop() + (piece.line - m.top) - len(b)
	}
	place(rows, b, x, max(0, y))
	m.hit = rect{x, max(0, y), w, len(b)}
}

// addSelection is a: the selected text goes on its chapter's card.
func (m *Model) addSelection(text string, line int) tea.Cmd {
	switch {
	case m.ww == nil || !m.ww.HasProfile():
		return m.toggleWordWise() // says why
	case !m.wwOn:
		return m.flash("word wise is off · w turns it on")
	}
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || utf8.RuneCountInString(text) > 120 {
		return m.flash("select a word or a short phrase, then a")
	}
	pos := m.ww.Pos(m.doc.Lines[line].Chapter)
	if pos < 0 {
		return m.flash("this part of the book has no card")
	}
	b := m.ww
	m.notice = "adding “" + text + "”…"
	return func() tea.Msg {
		res, err := b.Add(pos, []string{text})
		return wwAddedMsg{res, err}
	}
}

func (m *Model) wwAdded(msg wwAddedMsg) tea.Cmd {
	m.wwSpots, m.wwKnownCache = nil, nil
	if msg.err != nil {
		return m.flash("couldn't add: " + msg.err.Error())
	}
	return m.flash(msg.res.Message())
}

func itoa(n int) string { return strconv.Itoa(n) }
