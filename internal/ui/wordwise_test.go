package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/huyphung1602/tome/internal/epub"
	"github.com/huyphung1602/tome/internal/state"
	"github.com/huyphung1602/tome/internal/vocab"
)

const wwPhrase = "puts his hands in his pockets and suppresses an irritable sigh"

func wwBook() *epub.Book {
	filler := strings.Repeat("Then the scene goes on and on. ", 120)
	return &epub.Book{Title: "WW", Chapters: []epub.Chapter{{Path: "c.html", HTML: []byte(
		"<h1>One</h1><p>He " + wwPhrase + ". Lorraine is giving out to him.</p><p>" + filler + "</p>")}}}
}

// wwClaude writes a card with a word and a phrase long enough to wrap,
// and explains whatever is added.
func wwClaude(ctx context.Context, system, prompt string) (string, error) {
	if strings.Contains(prompt, "got stuck on these") {
		return `[{"text":"giving out to","kind":"phrase","meaning":"mắng","note":""}]`, nil
	}
	return `[{"text":"` + wwPhrase + `","kind":"sentence","meaning":"kìm tiếng thở dài","level":2},
		{"text":"Lorraine","kind":"word","meaning":"tên riêng","note":"tên mẹ Connell","level":3}]`, nil
}

// wwModel opens the reader with Word Wise on and waits for the card.
func wwModel(t *testing.T, profile bool) (*Model, *vocab.Book) {
	t.Helper()
	dir := t.TempDir()
	if profile {
		os.MkdirAll(filepath.Join(dir, "vocab"), 0o755)
		os.WriteFile(filepath.Join(dir, "vocab", "profile.json"), []byte(`{"level":"B1"}`), 0o644)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	book := wwBook()
	b, err := vocab.Open(ctx, dir, "k", book, wwClaude)
	if err != nil {
		t.Fatal(err)
	}
	m := New(book, state.Position{HideTOC: true}, nil)
	m.SetWordWise(b, WWPrefs{}, nil)
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 30})
	m.View()
	return m, b
}

func wwOn(t *testing.T, m *Model, b *vocab.Book) {
	t.Helper()
	keys(m, runes("w"))
	for i := 0; i < 300 && len(b.Entries(0)) == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if len(b.Entries(0)) == 0 {
		t.Fatal("no card made")
	}
	m.Update(VocabChanged{Spine: 0})
	m.View()
}

// underlined is the plain text of the dashed-underline runs in a view.
func underlined(v string) []string {
	var out []string
	for _, part := range strings.Split(v, wwUnderline)[1:] {
		out = append(out, plain(strings.SplitN(part, wwUnderlineOff, 2)[0]))
	}
	return out
}

func TestWordWiseNeedsProfile(t *testing.T) {
	m, _ := wwModel(t, false)
	keys(m, runes("w"))
	if m.wwOn || !strings.Contains(m.notice, "run tome vocab") {
		t.Errorf("on=%v notice %q", m.wwOn, m.notice)
	}
}

func TestWordWiseUnderlinesAcrossLines(t *testing.T) {
	m, b := wwModel(t, true)
	wwOn(t, m, b)
	if m.wwStatus() != " · ww" {
		t.Errorf("status %q", m.wwStatus())
	}
	got := strings.Join(underlined(m.View()), "|")
	// the phrase wraps at 36 columns: two pieces, then the name
	if !strings.Contains(got, "suppresses") || !strings.Contains(got, "Lorraine") || strings.Count(got, "|") < 2 {
		t.Errorf("underlined: %q", got)
	}
	spots := m.wwSpotsFor(0)
	if len(spots) != 2 || len(spots[0].pieces) < 2 {
		t.Fatalf("spots: %+v", spots)
	}
	// "few" hides the level-2 phrase
	keys(m, runes("W"), runes("W"))
	if m.wwLevel != 3 {
		t.Fatalf("level %d", m.wwLevel)
	}
	if got := underlined(m.View()); len(got) != 1 || got[0] != "Lorraine" {
		t.Errorf("at few: %q", got)
	}
	// a resize finds them again
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	keys(m, runes("W"))
	if got := underlined(m.View()); len(got) != 2 {
		t.Errorf("after resize: %q", got)
	}
}

func TestWordWisePopupAndKnown(t *testing.T) {
	m, b := wwModel(t, true)
	wwOn(t, m, b)
	x, y := screen(t, m, "Lorraine")
	m.Update(mouse(x+1, y, tea.MouseButtonLeft, tea.MouseActionPress))
	m.Update(mouse(x+1, y, tea.MouseButtonLeft, tea.MouseActionRelease))
	if m.overlay != overlayWord {
		t.Fatalf("click did not open the popup: overlay %d", m.overlay)
	}
	if v := plain(m.View()); !strings.Contains(v, "tên riêng") || !strings.Contains(v, "tên mẹ Connell") {
		t.Errorf("popup:\n%s", v)
	}
	keys(m, runes("k"))
	if m.overlay != overlayNone || !b.Known(0)["lorraine"] {
		t.Error("k did not mark it known")
	}
	if got := underlined(m.View()); strings.Contains(strings.Join(got, "|"), "Lorraine") {
		t.Errorf("known item still underlined: %q", got)
	}
	// e opens the first underlined item from the cursor down
	keys(m, runes("g"), runes("e"))
	if m.overlay != overlayWord || !strings.Contains(m.wwPop.entry.Text, "suppresses") {
		t.Errorf("e: overlay %d", m.overlay)
	}
	keys(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.overlay != overlayNone {
		t.Error("esc did not close")
	}
}

func TestWordWiseAddSelection(t *testing.T) {
	m, b := wwModel(t, true)
	wwOn(t, m, b)
	x, y := screen(t, m, "giving out to")
	drag(m, x, y, x+len("giving out to"), y)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	if cmd == nil {
		t.Fatal("a did nothing")
	}
	m.Update(cmd())
	if m.notice != "added “giving out to”" {
		t.Errorf("notice %q", m.notice)
	}
	if got := strings.Join(underlined(m.View()), "|"); !strings.Contains(got, "giving out to") {
		t.Errorf("added item not underlined: %q", got)
	}
	// a without a selection explains itself
	keys(m, runes("a"))
	if !strings.Contains(m.notice, "select a word") {
		t.Errorf("notice %q", m.notice)
	}
}

func TestWordWiseInMenu(t *testing.T) {
	m, _ := wwModel(t, true)
	find := func() int {
		for i, e := range m.menuEntries() {
			if strings.HasPrefix(e.label, "word wise") {
				return i
			}
		}
		return -1
	}
	i := find()
	if i < 0 || m.menuEntries()[i].label != "word wise on" {
		t.Fatalf("menu: %+v", m.menuEntries())
	}
	m.activateMenu(i)
	if !m.wwOn || m.menuEntries()[find()].label != "word wise off" {
		t.Errorf("menu entry did not turn it on: %v", m.wwOn)
	}
}

func TestWordWiseFirstTimeOpensMarking(t *testing.T) {
	m, _ := wwModel(t, false)
	var opened []string
	m.SetVocabPage(func(spine int, calibrate bool) error {
		opened = append(opened, fmt.Sprint(spine, calibrate))
		return nil
	})
	keys(m, runes("G")) // somewhere in the book: its chapter is the one to mark
	_, cmd := m.Update(runes("w"))
	if cmd == nil || !m.wwWanted || m.wwOn {
		t.Fatalf("w without a profile: wanted=%v on=%v", m.wwWanted, m.wwOn)
	}
	m.Update(cmd())
	if strings.Join(opened, ",") != "0 true" || !strings.Contains(m.notice, "mark what you don't know") {
		t.Errorf("opened %v, notice %q", opened, m.notice)
	}
	// the page made the profile: word wise turns on by itself
	m.Update(VocabProfile{})
	if !m.wwOn || m.wwWanted || !strings.Contains(m.notice, "word wise is on") {
		t.Errorf("after the profile: on=%v notice %q", m.wwOn, m.notice)
	}
}

func TestVocabularyMenuAndEndHint(t *testing.T) {
	m, b := wwModel(t, true)
	var opened []string
	m.SetVocabPage(func(spine int, calibrate bool) error {
		opened = append(opened, fmt.Sprint(spine, calibrate))
		return nil
	})
	wwOn(t, m, b)
	for i, e := range m.menuEntries() {
		if e.label == "vocabulary" {
			m.Update(m.activateMenu(i)())
		}
	}
	if strings.Join(opened, ",") != "0 false" {
		t.Errorf("menu opened %v", opened)
	}
	m.notice = ""
	keys(m, runes("G"))
	if !strings.Contains(m.notice, "finished the book?") {
		t.Errorf("no end hint: %q", m.notice)
	}
	m.notice = ""
	keys(m, runes("k"), runes("j"))
	if strings.Contains(m.notice, "finished the book?") {
		t.Error("the end hint came twice")
	}
}

func TestWordWiseRemovesWhatWasAdded(t *testing.T) {
	m, b := wwModel(t, true)
	wwOn(t, m, b)
	x, y := screen(t, m, "giving out to")
	drag(m, x, y, x+len("giving out to"), y)
	_, cmd := m.Update(runes("a"))
	m.Update(cmd())
	// d on Claude's item says no
	lx, ly := screen(t, m, "Lorraine")
	m.Update(mouse(lx+1, ly, tea.MouseButtonLeft, tea.MouseActionPress))
	m.Update(mouse(lx+1, ly, tea.MouseButtonLeft, tea.MouseActionRelease))
	keys(m, runes("d"))
	if len(b.Entries(0)) != 3 || !strings.Contains(m.notice, "only items you added") {
		t.Errorf("d on Claude's item: notice %q", m.notice)
	}
	m.Update(mouse(x+1, y, tea.MouseButtonLeft, tea.MouseActionPress))
	m.Update(mouse(x+1, y, tea.MouseButtonLeft, tea.MouseActionRelease))
	if m.overlay != overlayWord || m.wwPop.entry.Text != "giving out to" {
		t.Fatalf("popup on the added item: %d", m.overlay)
	}
	if v := plain(m.View()); !strings.Contains(v, "d remove") {
		t.Errorf("no hint for d:\n%s", v)
	}
	keys(m, runes("d"))
	if m.overlay != overlayNone || len(b.Entries(0)) != 2 || m.notice != "removed “giving out to”" {
		t.Errorf("d: overlay %d, %d entries, notice %q", m.overlay, len(b.Entries(0)), m.notice)
	}
	m.Update(VocabChanged{Spine: 0})
	if got := strings.Join(underlined(m.View()), "|"); strings.Contains(got, "giving out to") {
		t.Errorf("removed item still underlined: %q", got)
	}
}

// notesCol is what a view shows from screen column x on, row by row.
func notesCol(v string, x int) []string {
	var out []string
	for _, r := range strings.Split(plain(v), "\n") {
		rs := []rune(r)
		if len(rs) > x {
			out = append(out, strings.TrimSpace(string(rs[x:])))
		} else {
			out = append(out, "")
		}
	}
	return out
}

func TestWordWiseMargin(t *testing.T) {
	m, b := wwModel(t, true)
	var saved []WWPrefs
	m.wwSave = func(p WWPrefs) { saved = append(saved, p) }
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	wwOn(t, m, b)
	keys(m, runes("M"))
	if m.noteW == 0 || m.colW != maxColumn {
		t.Fatalf("margin off at 120 columns: note %d, column %d", m.noteW, m.colW)
	}
	if n := len(saved); n == 0 || !saved[n-1].Margin {
		t.Errorf("margin not saved: %+v", saved)
	}
	v := m.View()
	_, y := screen(t, m, "He puts")
	notes := notesCol(v, m.noteX)
	// the phrase's note is by its line (the two notes share the room
	// around it), the name's comes after it
	start := -1
	for r := y - 2; r <= y; r++ {
		if strings.Contains(notes[r], "puts his hands") {
			start = r
		}
	}
	if start < 0 {
		t.Fatalf("no note by row %d:\n%s", y, plain(v))
	}
	joined := strings.Join(notes[start:], "\n")
	// the English, then its meaning in the same flow
	iMeaning, iName := strings.Index(joined, "tiếng thở dài"), strings.Index(joined, "Lorraine tên riêng")
	if iMeaning < 0 || iName < iMeaning {
		t.Errorf("margin:\n%s", joined)
	}
	// the text itself still shows which words they are
	if len(underlined(v)) < 2 {
		t.Errorf("underlines: %q", underlined(v))
	}
	// the cursor's line lights its notes
	if strings.Contains(plain(v), "▎") {
		t.Error("marker away from the cursor")
	}
	m.setCursor(y - m.textTop() + m.top)
	if v := plain(m.View()); !strings.Contains(v, "▎") {
		t.Errorf("no marker for the cursor's notes:\n%s", v)
	}
	// a click on a note opens its popup
	ny := start + strings.Count(joined[:iName], "\n")
	m.Update(mouse(m.noteX+2, ny, tea.MouseButtonLeft, tea.MouseActionPress))
	m.Update(mouse(m.noteX+2, ny, tea.MouseButtonLeft, tea.MouseActionRelease))
	if m.overlay != overlayWord || m.wwPop.entry.Text != "Lorraine" {
		t.Errorf("click on the note: overlay %d", m.overlay)
	}
	keys(m, tea.KeyMsg{Type: tea.KeyEsc})
	// too narrow: underlines and popups, and it says so
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	if m.noteW != 0 || !strings.Contains(plain(m.View()), "Lorraine") {
		t.Errorf("narrow: note %d", m.noteW)
	}
	keys(m, runes("M"), runes("M"))
	if !strings.Contains(m.notice, "too narrow") {
		t.Errorf("notice %q", m.notice)
	}
	// M again goes back to popups
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	keys(m, runes("M"))
	if m.noteW != 0 || m.colW != maxColumn {
		t.Errorf("popups again: note %d", m.noteW)
	}
}

func TestPlaceNotes(t *testing.T) {
	for _, c := range []struct {
		ys, hs, want []int
	}{
		{[]int{0, 10}, []int{2, 2}, []int{0, 10}},             // apart: where they want
		{[]int{10, 10, 11}, []int{3, 1, 1}, []int{8, 11, 12}}, // a group, centered on its lines
		{[]int{1, 1, 1}, []int{3, 3, 3}, []int{0, 3, 6}},      // never above the top
		{[]int{0, 5, 6}, []int{4, 2, 2}, []int{0, 4, 6}},      // a group pushed by the note above
	} {
		if got := placeNotes(c.ys, c.hs, 0, 0); fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("placeNotes(%v, %v) = %v, want %v", c.ys, c.hs, got, c.want)
		}
	}
}

func TestWordWiseClickTogglesPopup(t *testing.T) {
	m, b := wwModel(t, true)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	wwOn(t, m, b)
	click := func(x, y int) {
		m.Update(mouse(x, y, tea.MouseButtonLeft, tea.MouseActionPress))
		m.Update(mouse(x, y, tea.MouseButtonLeft, tea.MouseActionRelease))
	}
	x, y := screen(t, m, "Lorraine")
	click(x+1, y)
	if m.overlay != overlayWord {
		t.Fatal("first click: no popup")
	}
	click(x+2, y)
	if m.overlay != overlayNone {
		t.Error("second click on the same word left the popup open")
	}
	// another word moves it, the same one closes it
	px, py := screen(t, m, "suppresses")
	click(x+1, y)
	click(px+1, py)
	if m.overlay != overlayWord || !strings.Contains(m.wwPop.entry.Text, "suppresses") {
		t.Fatalf("click on another word: overlay %d", m.overlay)
	}
	// in the margin: a note toggles its popup too
	keys(m, tea.KeyMsg{Type: tea.KeyEsc}, runes("M"))
	m.View()
	ny := -1
	for row, n := range m.noteAt {
		if n.spot.entry.Text == "Lorraine" {
			ny = row + m.textTop()
		}
	}
	if ny < 0 {
		t.Fatal("no note for Lorraine")
	}
	click(m.noteX+2, ny)
	if m.overlay != overlayWord || m.wwPop.entry.Text != "Lorraine" {
		t.Fatalf("note click: overlay %d", m.overlay)
	}
	m.View()
	click(m.noteX+2, ny)
	if m.overlay != overlayNone {
		t.Error("second click on the note left the popup open")
	}
}
