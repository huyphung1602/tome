package vocab

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/huyphung1602/tome/internal/epub"
)

// Workers is how many chapters are carded at once.
const Workers = 3

// Book is one book's cards and the reader's profile: what tome's Word Wise
// and `tome vocab` both use. Every write re-reads the file it changes, so
// two tome windows, or tome and `tome vocab`, don't undo each other.
type Book struct {
	Ask       Ask
	Log       func(format string, args ...any) // progress, for a terminal
	OnChange  func(spine int)                  // a chapter's card changed; called without the lock
	OnProfile func()                           // the reader's profile was made or revised

	dir      string // <state>/vocab
	bookDir  string // <state>/vocab/<key>
	book     *epub.Book
	chapters []Chapter
	ctx      context.Context

	mu      sync.Mutex
	profile *Profile
	deck    Deck
	fb      Feedback
	working map[int]bool // chapter positions being carded
	failed  map[int]string
}

// Open loads a book's cards and the reader's profile.
func Open(ctx context.Context, stateDir, key string, book *epub.Book, ask Ask) (*Book, error) {
	chs := Chapters(book)
	if len(chs) == 0 {
		return nil, fmt.Errorf("no chapters with text in this book")
	}
	b := &Book{
		Ask: ask, Log: func(string, ...any) {}, ctx: ctx,
		dir: filepath.Join(stateDir, "vocab"), book: book, chapters: chs,
		working: map[int]bool{}, failed: map[int]string{},
	}
	b.bookDir = filepath.Join(b.dir, key)
	var p Profile
	if readJSON(filepath.Join(b.dir, "profile.json"), &p) {
		b.profile = &p
	}
	b.loadDeckLocked()
	b.loadFeedbackLocked()
	return b, nil
}

func (b *Book) deckPath() string     { return filepath.Join(b.bookDir, "cards.json") }
func (b *Book) feedbackPath() string { return filepath.Join(b.bookDir, "feedback.json") }

// loadDeckLocked reads the saved deck and lines it up with the chapters.
func (b *Book) loadDeckLocked() {
	var d Deck
	readJSON(b.deckPath(), &d)
	old := map[int]DeckPart{}
	for _, p := range d.Chapters {
		old[p.Index] = p
	}
	b.deck = Deck{Title: b.book.Title, Author: b.book.Author}
	for _, c := range b.chapters {
		p := old[c.Index]
		p.Index, p.Title = c.Index, c.Title
		p.First, p.Last = c.Pages()
		b.deck.Chapters = append(b.deck.Chapters, p)
	}
}

func (b *Book) loadFeedbackLocked() {
	b.fb = Feedback{}
	readJSON(b.feedbackPath(), &b.fb)
	if b.fb.Known == nil {
		b.fb.Known = map[string][]string{}
	}
}

// changeDeckLocked applies fn to the deck as saved now and saves it.
func (b *Book) changeDeckLocked(fn func(d *Deck)) {
	b.loadDeckLocked()
	fn(&b.deck)
	writeJSON(b.deckPath(), b.deck)
	writeFile(filepath.Join(b.bookDir, "cards.html"), b.renderLocked(cardsPage))
	writeFile(filepath.Join(b.bookDir, "print.html"), b.renderLocked(printPage))
}

func (b *Book) changed(pos int) {
	if b.OnChange != nil {
		b.OnChange(b.chapters[pos].Index)
	}
}

// Pos is the position in the chapters of a spine document, -1 if it has
// no card (front or back matter).
func (b *Book) Pos(spine int) int {
	for i, c := range b.chapters {
		if c.Index == spine {
			return i
		}
	}
	return -1
}

// HasCards reports whether any chapter of the book has a card.
func (b *Book) HasCards() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range b.deck.Chapters {
		if len(p.Entries) > 0 {
			return true
		}
	}
	return false
}

// HasProfile reports whether the reader has calibrated.
func (b *Book) HasProfile() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.profile != nil
}

// Entries is a spine document's card, nil until it is made.
func (b *Book) Entries(spine int) []Entry {
	b.mu.Lock()
	defer b.mu.Unlock()
	if i := b.Pos(spine); i >= 0 {
		return b.deck.Chapters[i].Entries
	}
	return nil
}

// Known is what the reader ticked in a spine document, by lower-case text.
func (b *Book) Known(spine int) map[string]bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := map[string]bool{}
	if i := b.Pos(spine); i >= 0 {
		for _, t := range b.fb.Known[strconv.Itoa(i)] {
			out[t] = true
		}
	}
	return out
}

// Status says whether a spine document's card is being made, or why it
// couldn't be.
func (b *Book) Status(spine int) (working bool, failed string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := b.Pos(spine)
	if i < 0 {
		return false, ""
	}
	return b.working[i], b.failed[i]
}

// Ensure makes the cards of the chapter at spine and of the one after, if
// they aren't made yet: what Word Wise needs as the reader moves on.
func (b *Book) Ensure(spine int) {
	b.mu.Lock()
	first := -1
	for i, c := range b.chapters {
		if c.Index >= spine {
			first = i
			break
		}
	}
	var todo []int
	for i := first; i >= 0 && i < len(b.chapters) && i <= first+1; i++ {
		if !b.deck.Chapters[i].Done && b.failed[i] == "" {
			todo = append(todo, i)
		}
	}
	b.mu.Unlock()
	b.start(todo, false)
}

// Retry clears a chapter's failure so Ensure tries it again.
func (b *Book) Retry(spine int) {
	b.mu.Lock()
	if i := b.Pos(spine); i >= 0 {
		delete(b.failed, i)
	}
	b.mu.Unlock()
}

// start cards the chapters at the given positions in the background,
// skipping those already being made.
func (b *Book) start(todo []int, redo bool) {
	b.mu.Lock()
	if b.profile == nil {
		b.mu.Unlock()
		return
	}
	var jobs []int
	for _, i := range todo {
		if b.working[i] || (b.deck.Chapters[i].Done && !redo) {
			continue
		}
		b.working[i] = true
		delete(b.failed, i)
		jobs = append(jobs, i)
	}
	prof := *b.profile
	b.mu.Unlock()

	ch := make(chan int)
	go func() {
		for _, i := range jobs {
			ch <- i
		}
		close(ch)
	}()
	for range min(Workers, len(jobs)) {
		go func() {
			for i := range ch {
				b.card(prof, i)
			}
		}()
	}
}

func (b *Book) card(prof Profile, i int) {
	ch := b.chapters[i]
	b.Log("carding %s…", ch.Title)
	items, err := Card(b.ctx, b.Ask, prof, ch)
	b.mu.Lock()
	delete(b.working, i)
	if err != nil {
		b.failed[i] = err.Error()
		b.Log("%s: %v", ch.Title, err)
	} else {
		entries := Place(ch, items)
		b.changeDeckLocked(func(d *Deck) {
			// keep what the reader added meanwhile
			for _, e := range d.Chapters[i].Entries {
				if e.Added {
					entries = appendNew(entries, e)
				}
			}
			sortEntries(entries)
			d.Chapters[i].Entries, d.Chapters[i].Done, d.Chapters[i].Made = entries, true, time.Now()
		})
		b.Log("%s: %d items (%d not found in the text)", ch.Title, len(entries), len(items)-len(entries))
	}
	b.mu.Unlock()
	b.changed(i)
}

// appendNew adds e unless an entry with the same text is there.
func appendNew(es []Entry, e Entry) []Entry {
	for _, x := range es {
		if fold(x.Text) == fold(e.Text) {
			return es
		}
	}
	return append(es, e)
}

// AddResult says what happened to each text the reader asked to add.
type AddResult struct {
	Added    []string `json:"added"`
	Already  []string `json:"already"`   // on the card before
	NotFound []string `json:"not_found"` // not in this chapter
	Entries  []Entry  `json:"entries"`   // the chapter's card now
}

// Add puts texts on the card of the chapter at position pos, explained in
// their sentences.
func (b *Book) Add(pos int, texts []string) (AddResult, error) {
	var res AddResult
	b.mu.Lock()
	if pos < 0 || pos >= len(b.chapters) || b.profile == nil {
		b.mu.Unlock()
		return res, fmt.Errorf("no such chapter")
	}
	ch, prof := b.chapters[pos], *b.profile
	have := map[string]bool{}
	for _, e := range b.deck.Chapters[pos].Entries {
		have[fold(e.Text)] = true
	}
	b.mu.Unlock()

	var items []Item
	asked := map[string]bool{}
	for _, t := range texts {
		t = strings.TrimSpace(t)
		k := fold(t)
		switch {
		case k == "" || asked[k]:
			continue
		case have[k]:
			res.Already = append(res.Already, t)
		default:
			items = append(items, Item{Text: t})
		}
		asked[k] = true
	}
	placed := Place(ch, items)
	found := map[string]bool{}
	for _, e := range placed {
		found[fold(e.Text)] = true
	}
	for _, it := range items {
		if !found[fold(it.Text)] {
			res.NotFound = append(res.NotFound, it.Text)
		}
	}
	if len(placed) > 0 {
		text := ch.Text()
		var ask []explainItem
		for _, e := range placed {
			ask = append(ask, explainItem{e.Text, sentenceAt(text, e.At, e.At+len(e.Text))})
		}
		b.Log("explaining %d added items…", len(ask))
		got, err := Explain(b.ctx, b.Ask, prof, ch.Title, ask)
		if err != nil {
			return res, err
		}
		byText := map[string]Item{}
		for _, g := range got {
			byText[fold(strings.TrimSpace(g.Text))] = g
		}
		for i, e := range placed {
			g, ok := byText[fold(e.Text)]
			if !ok && i < len(got) {
				g = got[i] // misquoted, but in order
			}
			placed[i].Kind, placed[i].Meaning, placed[i].Note = g.Kind, g.Meaning, g.Note
			placed[i].Level, placed[i].Added = 3, true
		}
	}

	b.mu.Lock()
	if len(placed) > 0 {
		b.changeDeckLocked(func(d *Deck) {
			part := &d.Chapters[pos]
			for _, e := range placed {
				n := len(part.Entries)
				if part.Entries = appendNew(part.Entries, e); len(part.Entries) > n {
					res.Added = append(res.Added, e.Text)
				}
			}
			sortEntries(part.Entries)
		})
	}
	res.Entries = b.deck.Chapters[pos].Entries
	b.mu.Unlock()
	if len(res.Added) > 0 {
		b.changed(pos)
	}
	return res, nil
}

// SetKnown ticks or unticks an item of the chapter at position pos.
func (b *Book) SetKnown(pos int, text string, known bool) {
	b.mu.Lock()
	if pos < 0 || pos >= len(b.chapters) {
		b.mu.Unlock()
		return
	}
	b.loadFeedbackLocked()
	k := strconv.Itoa(pos)
	text = strings.ToLower(strings.TrimSpace(text))
	list := b.fb.Known[k][:0:0]
	for _, t := range b.fb.Known[k] {
		if t != text {
			list = append(list, t)
		}
	}
	if known {
		list = append(list, text)
	}
	b.fb.Known[k] = list
	writeJSON(b.feedbackPath(), b.fb)
	b.mu.Unlock()
	b.changed(pos)
}

// Remove takes an item the reader added off the card of the chapter at
// position pos, with its tick. Claude's items can only be ticked known.
func (b *Book) Remove(pos int, text string) bool {
	b.mu.Lock()
	if pos < 0 || pos >= len(b.chapters) {
		b.mu.Unlock()
		return false
	}
	gone := false
	b.loadDeckLocked()
	for _, e := range b.deck.Chapters[pos].Entries {
		gone = gone || (e.Added && fold(e.Text) == fold(text))
	}
	if gone {
		b.changeDeckLocked(func(d *Deck) {
			part := &d.Chapters[pos]
			var kept []Entry
			for _, e := range part.Entries {
				if !e.Added || fold(e.Text) != fold(text) {
					kept = append(kept, e)
				}
			}
			part.Entries = kept
		})
	}
	b.mu.Unlock()
	if gone {
		b.SetKnown(pos, text, false) // calls changed
	}
	return gone
}

// render puts the deck into a page, which then stands alone: it can be
// saved, sent to a phone and opened without tome.
func (b *Book) render(page string) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.renderLocked(page)
}

func (b *Book) renderLocked(page string) []byte {
	data, _ := json.Marshal(b.deck)
	// keep "</script>" in the text from closing the script
	js := strings.ReplaceAll(string(data), "</", `<\/`)
	return []byte(strings.Replace(page, "/*DECK*/null", js, 1))
}

// Message tells the reader what an add did.
func (r AddResult) Message() string {
	var parts []string
	if len(r.Added) > 0 {
		parts = append(parts, "added “"+strings.Join(r.Added, ", ")+"”")
	}
	if len(r.Already) > 0 {
		parts = append(parts, "“"+strings.Join(r.Already, ", ")+"” is on the card")
	}
	if len(r.NotFound) > 0 {
		parts = append(parts, "couldn't find “"+strings.Join(r.NotFound, ", ")+"” in this chapter")
	}
	return strings.Join(parts, " · ")
}

type webItem struct {
	Text    string `json:"text"`
	Meaning string `json:"meaning"`
	Note    string `json:"note,omitempty"`
	Page    int    `json:"page,omitempty"`
	Level   int    `json:"level"`
	Added   bool   `json:"added,omitempty"`
	Known   bool   `json:"known,omitempty"`
}

// WebJSON is Word Wise's state for tome's browser view: on, the level,
// whether meanings show in the margin, and the card of every chapter that
// has one, keyed by spine index.
func (b *Book) WebJSON(on bool, level int, margin bool) string {
	out := struct {
		On       bool                 `json:"on"`
		Level    int                  `json:"level"`
		Margin   bool                 `json:"margin"`
		Chapters map[string][]webItem `json:"chapters"`
	}{On: on, Level: level, Margin: margin, Chapters: map[string][]webItem{}}
	if b != nil && on {
		b.mu.Lock()
		for i, p := range b.deck.Chapters {
			if len(p.Entries) == 0 {
				continue
			}
			known := map[string]bool{}
			for _, t := range b.fb.Known[strconv.Itoa(i)] {
				known[t] = true
			}
			items := make([]webItem, len(p.Entries))
			for j, e := range p.Entries {
				items[j] = webItem{e.Text, e.Meaning, e.Note, e.Page, e.Level, e.Added, known[strings.ToLower(strings.TrimSpace(e.Text))]}
			}
			out.Chapters[strconv.Itoa(p.Index)] = items
		}
		b.mu.Unlock()
	}
	data, _ := json.Marshal(out)
	return string(data)
}
