package vocab

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyphung1602/tome/internal/epub"
	"github.com/huyphung1602/tome/internal/web"
)

const chapterHTML = `<html><body>
<div><a id="pagebreak-rw_1"/><h1>January 2011</h1></div>
<p>Marianne answers the door when Connell rings the bell.</p>
<p>He puts his hands in his pockets and suppresses an irritable sigh. <a id="pagebreak-rw_2"/></p>
<p>Lorraine’s giving out to him, he says, and   shrugs.<a id="pagebreak-rw_3"/> Then the scene goes on.</p>
<blockquote><p>quoted</p></blockquote>
<ul><li><p>nested</p></li><li>plain item</li></ul>
</body></html>`

func TestExtractParagraphsAndPages(t *testing.T) {
	c := Extract([]byte(chapterHTML))
	var got []string
	for _, p := range c.Paras {
		got = append(got, p.Text)
	}
	want := []string{"January 2011", "Marianne answers the door when Connell rings the bell.",
		"He puts his hands in his pockets and suppresses an irritable sigh.",
		"Lorraine’s giving out to him, he says, and shrugs. Then the scene goes on.",
		"quoted", "nested", "plain item"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("paragraphs:\n%q\nwant\n%q", got, want)
	}
	if !c.Paras[0].Heading || c.Paras[1].Heading {
		t.Error("heading flags wrong")
	}
	if c.Paras[0].Page != 1 || c.Paras[2].Page != 1 {
		t.Errorf("pages = %d, %d", c.Paras[0].Page, c.Paras[2].Page)
	}
	// a break after a paragraph's last word starts the next one's page
	if len(c.Paras[2].Breaks) != 0 || c.Paras[3].Page != 2 {
		t.Errorf("trailing break: %+v, next page %d", c.Paras[2].Breaks, c.Paras[3].Page)
	}
	// a break inside moves with the collapsed white space
	p := c.Paras[3]
	if len(p.Breaks) != 1 || p.Breaks[0].Page != 3 || p.Text[p.Breaks[0].At:] != " Then the scene goes on." {
		t.Errorf("inner break: %+v in %q", p.Breaks, p.Text)
	}
	text := c.Text()
	if pg := c.PageAt(strings.Index(text, "shrugs")); pg != 2 {
		t.Errorf("page of shrugs = %d", pg)
	}
	if pg := c.PageAt(strings.Index(text, "scene")); pg != 3 {
		t.Errorf("page of scene = %d", pg)
	}
	if f, l := c.Pages(); f != 1 || l != 3 {
		t.Errorf("pages %d-%d", f, l)
	}
}

func TestPageBreakMarkers(t *testing.T) {
	for _, tc := range []struct {
		html string
		page int
	}{
		{`<p>a <span epub:type="pagebreak" title="17"/>b</p>`, 17},
		{`<p>a <span role="doc-pagebreak" aria-label="Page 23"/>b</p>`, 23},
		{`<p>a <a id="page_45"/>b</p>`, 45},
		{`<p id="p19">a <a id="p20"/>b</p>`, 0}, // paragraph ids aren't pages
	} {
		c := Extract([]byte(tc.html))
		got := 0
		if len(c.Paras) > 0 && len(c.Paras[0].Breaks) > 0 {
			got = c.Paras[0].Breaks[0].Page
		}
		if got != tc.page {
			t.Errorf("%s: page %d, want %d", tc.html, got, tc.page)
		}
	}
}

func TestPlace(t *testing.T) {
	c := Extract([]byte(chapterHTML))
	es := Place(c, []Item{
		{Text: "giving out to", Meaning: "mắng", Level: 3},
		{Text: "suppresses", Meaning: "kìm nén", Level: 2},
		{Text: "made up phrase", Meaning: "x"},        // not in the text
		{Text: "Lorraine's", Meaning: "của Lorraine"}, // straight quote finds the curly one
		{Text: "sigh", Level: 9},
		{Text: "SUPPRESSES"}, // a repeat
		{Text: "he"},         // after the previous item, whole words only: not "the" in "the scene"
	})
	var got []string
	for _, e := range es {
		got = append(got, e.Text)
	}
	if want := "suppresses|sigh|Lorraine’s|giving out to|he"; strings.Join(got, "|") != want {
		t.Fatalf("placed %q, want %s", got, want)
	}
	if es[1].Level != 2 {
		t.Errorf("out of range level kept: %d", es[2].Level)
	}
	if he := es[4]; he.Before != "Lorraine’s giving out to him, " || he.After != " says, and shrugs.…" {
		t.Errorf("he: %q / %q", he.Before, he.After)
	}
	g := es[3]
	if g.Page != 2 || g.Before != "Lorraine’s " || g.After != " him, he says,…" {
		t.Errorf("giving out to: page %d, %q / %q", g.Page, g.Before, g.After)
	}
	s := es[0]
	if s.Before != "…hands in his pockets and " || s.After != " an irritable sigh." {
		t.Errorf("suppresses: %q / %q", s.Before, s.After)
	}
}

func TestDecode(t *testing.T) {
	var items []Item
	if err := decode("Here you go:\n```json\n[{\"text\":\"a\",\"level\":3}]\n```", &items); err != nil || len(items) != 1 {
		t.Fatalf("decode: %v %v", items, err)
	}
	if err := decode("sorry, no", &items); err == nil {
		t.Error("no JSON should fail")
	}
}

// fakeClaude answers the profile prompt and the card prompt.
type fakeClaude struct {
	mu      sync.Mutex
	prompts []string
}

func (f *fakeClaude) ask(ctx context.Context, system, prompt string) (string, error) {
	f.mu.Lock()
	f.prompts = append(f.prompts, prompt)
	f.mu.Unlock()
	if strings.Contains(prompt, "got stuck on these") {
		return `[{"text":"giving out to","kind":"phrase","meaning":"mắng","note":""}]`, nil
	}
	if strings.Contains(prompt, "Work out this reader") {
		return `{"summary":"Bạn đọc khá.","level":"B2","vocab_size":6000,"weak":["phrasal verb"],"strong":["hội thoại"],"guidance":"Include phrasal verbs.","unknown":["suppresses"],"known":["irritable"]}`, nil
	}
	return `[{"text":"suppresses","kind":"word","meaning":"kìm nén","note":"","level":3},{"text":"</script><b>","meaning":"x"}]`, nil
}

func (f *fakeClaude) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.prompts...)
}

func testBook() *epub.Book {
	long := "<p>" + strings.Repeat("word ", MinWords) + "</p>"
	return &epub.Book{Title: "Book", Author: "A", Chapters: []epub.Chapter{
		{Path: "front.html", HTML: []byte("<p>Copyright</p>")},
		{Path: "c1.html", HTML: []byte(strings.Replace(chapterHTML, "</body>", long+"</body>", 1))},
		{Path: "c2.html", HTML: []byte("<h1>Two</h1><p>He suppresses it. </script></p>" + long)},
	}, TOC: []epub.TOCEntry{{Title: "January 2011", Path: "c1.html"}}}
}

func TestFlow(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fakeClaude{}
	dir := t.TempDir()
	a, err := New(ctx, dir, "key", testBook(), -1, f.ask)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.chapters) != 2 || a.chapters[0].Title != "January 2011" || a.chapters[1].Title != "Two" {
		t.Fatalf("chapters: %+v", a.chapters)
	}
	srv := httptest.NewServer(a)
	defer srv.Close()
	call := func(method, path, body string) string {
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, b)
		}
		return string(b)
	}
	stage := func() string {
		var st struct {
			Stage string `json:"stage"`
		}
		json.Unmarshal([]byte(call("GET", "/api/state", "")), &st)
		return st.Stage
	}
	waitFor := func(want string) {
		t.Helper()
		for i := 0; i < 200; i++ {
			if stage() == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("stage %q, want %q", stage(), want)
	}
	if s := stage(); s != "calibrate" {
		t.Fatalf("first stage %q", s)
	}
	if !strings.Contains(call("GET", "/", ""), "Literata") {
		t.Error("page lacks the bundled fonts")
	}
	call("POST", "/api/marks", `{"read_to":3,"finished":true,"marks":[{"text":"suppresses","kind":"unknown","sentence":"He puts..."}],"spans":[{"para":2,"a":8,"b":8,"kind":"unknown"}]}`)
	call("POST", "/api/analyze", `{}`)
	waitFor("profile")
	// only the paragraphs read go to Claude
	if p := f.sent()[0]; !strings.Contains(p, "suppresses an irritable sigh") || strings.Contains(p, "scene goes on") {
		t.Errorf("profile prompt text:\n%s", p)
	}

	// a second run picks up the saved profile and marks
	b, _ := New(ctx, dir, "key", testBook(), -1, f.ask)
	if b.profile == nil || b.profile.Level != "B2" || len(b.cal.Spans) != 1 {
		t.Errorf("reloaded: %+v %+v", b.profile, b.cal)
	}

	call("POST", "/api/generate", `{"from":0}`)
	waitFor("cards")
	var st struct {
		Chapters []chapterState `json:"chapters"`
	}
	json.Unmarshal([]byte(call("GET", "/api/state", "")), &st)
	if len(st.Chapters) != 2 || st.Chapters[0].Count != 1 || st.Chapters[0].Status != "done" {
		t.Errorf("chapters: %+v", st.Chapters)
	}
	cards := call("GET", "/cards", "")
	if !strings.Contains(cards, `"meaning":"kìm nén"`) || strings.Contains(cards, "</script></p>") {
		t.Error("cards page: deck missing or a </script> got through")
	}
	if !strings.Contains(call("GET", "/print", ""), `"page":1`) {
		t.Error("print page lacks pages")
	}

}

func TestAddAndRelevel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fakeClaude{}
	a, _ := New(ctx, t.TempDir(), "key", testBook(), -1, f.ask)
	a.profile = &Profile{Level: "B2"}
	a.mu.Lock()
	a.changeDeckLocked(func(d *Deck) {
		d.Chapters[0].Entries = Place(a.chapters[0], []Item{{Text: "suppresses", Meaning: "kìm nén", Level: 2}})
		d.Chapters[0].Done = true
	})
	a.mu.Unlock()
	srv := httptest.NewServer(a)
	defer srv.Close()
	do := func(path, body string) (int, string) {
		res, err := http.Post(srv.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	res, _ := http.Get(srv.URL + "/cards")
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(page), "const LIVE = true;") || !strings.Contains(string(a.render(cardsPage)), "const LIVE = /*LIVE*/false;") {
		t.Error("only the served cards should be live")
	}
	if code, _ := do("/api/relevel", `{}`); code != http.StatusBadRequest {
		t.Error("relevel with nothing to go on was accepted")
	}

	code, out := do("/api/add", `{"chapter":0,"texts":["Giving out to", "suppresses", "nowhere in the book", "giving out to", " "]}`)
	var r AddResult
	json.Unmarshal([]byte(out), &r)
	if code != 200 || strings.Join(r.Added, "|") != "giving out to" || strings.Join(r.Already, "|") != "suppresses" ||
		strings.Join(r.NotFound, "|") != "nowhere in the book" {
		t.Fatalf("add: %d %s", code, out)
	}
	// only the sentence goes to Claude, not the chapter
	ps := f.sent()
	if len(ps) != 1 || !strings.Contains(ps[0], `"sentence": "Lorraine’s giving out to him, he says, and shrugs."`) || strings.Contains(ps[0], "Marianne answers") {
		t.Errorf("explain prompt:\n%s", ps)
	}
	es := a.deck.Chapters[0].Entries
	if len(es) != 2 || es[0].Text != "suppresses" || !es[1].Added || es[1].Meaning != "mắng" || es[1].Page != 2 || es[1].Level != 3 {
		t.Errorf("card after add: %+v", es)
	}
	if code, _ := do("/api/add", `{"chapter":0,"texts":["nowhere"]}`); code != 200 || len(f.sent()) != 1 {
		t.Error("nothing found should not ask Claude")
	}

	// the chapter view shows what the card covers
	res, _ = http.Get(srv.URL + "/api/chapter?i=0")
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), `"pos":0`) || !strings.Contains(string(b), `{"para":2,"at":37,"len":10}`) {
		t.Errorf("chapter view: %.300s", b)
	}

	do("/api/known", `{"chapter":0,"text":"Suppresses","known":true}`)
	if code, _ := do("/api/relevel", `{}`); code != 200 {
		t.Fatal("relevel refused")
	}
	for i := 0; i < 200 && len(f.sent()) < 2; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	p := f.sent()[1]
	if !strings.Contains(p, "1 card items they already knew, so the cards overestimated these: suppresses") ||
		!strings.Contains(p, "Lorraine’s [giving out to] him, he says,…") {
		t.Errorf("relevel prompt:\n%s", p)
	}
	if web.QRText("http://192.168.1.2:1234/x/cards") == "" || !strings.Contains(web.QRSVG("x"), "<path") {
		t.Error("no QR code")
	}
	// the revision writes the profile: let it finish before the folder goes
	waitUntil(t, "the revision", func() bool { a.mu.Lock(); defer a.mu.Unlock(); return !a.analyzing })
}

func TestAskCommandAndModel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	// a stand-in for claude: prints its arguments and what came on stdin
	bin := filepath.Join(t.TempDir(), "ai")
	os.WriteFile(bin, []byte("#!/bin/sh\necho \"$@\"; cat\n"), 0o755)
	run := func() string {
		out, err := Claude(Model())(context.Background(), "SYS", "PROMPT")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	t.Setenv("TOME_AI", "")
	t.Setenv("TOME_CLAUDE", bin) // the old name still works
	t.Setenv("TOME_MODEL", "")
	if got := run(); !strings.Contains(got, "--system-prompt SYS --model sonnet") || !strings.Contains(got, "PROMPT") {
		t.Errorf("TOME_CLAUDE: %q", got)
	}
	t.Setenv("TOME_AI", bin)
	t.Setenv("TOME_CLAUDE", "/nonexistent")
	t.Setenv("TOME_MODEL", "opus")
	if got := run(); !strings.Contains(got, "--model opus") {
		t.Errorf("TOME_AI and TOME_MODEL: %q", got)
	}
	t.Setenv("TOME_AI", filepath.Join(t.TempDir(), "missing"))
	if _, err := Claude("")(context.Background(), "s", "p"); err == nil || !strings.Contains(err.Error(), "TOME_AI") {
		t.Errorf("missing command: %v", err)
	}
}
