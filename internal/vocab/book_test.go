package vocab

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyphung1602/tome/internal/epub"
)

// threeChapters is a book of front matter and three long chapters.
func threeChapters() *epub.Book {
	long := "<p>" + strings.Repeat("word ", MinWords) + "</p>"
	b := &epub.Book{Title: "Three"}
	b.Chapters = append(b.Chapters, epub.Chapter{Path: "front.html", HTML: []byte("<p>Copyright</p>")})
	for _, n := range []string{"one", "two", "three"} {
		b.Chapters = append(b.Chapters, epub.Chapter{Path: n + ".html",
			HTML: []byte("<h1>" + n + "</h1><p>He suppresses a sigh in chapter " + n + ".</p>" + long)})
	}
	return b
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestEnsureCardsCurrentAndNext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fakeClaude{}
	dir := t.TempDir()
	b, err := Open(ctx, dir, "k", threeChapters(), f.ask)
	if err != nil {
		t.Fatal(err)
	}
	// no profile: nothing is made
	b.Ensure(1)
	time.Sleep(20 * time.Millisecond)
	if len(f.sent()) != 0 {
		t.Fatal("carded without a profile")
	}
	b.profile = &Profile{Level: "B2"}

	var mu sync.Mutex
	var changed []int
	b.OnChange = func(spine int) { mu.Lock(); changed = append(changed, spine); mu.Unlock() }
	b.Ensure(0) // front matter: the first chapter and the next
	b.Ensure(0) // again while working: nothing new
	waitUntil(t, "two cards", func() bool { return len(b.Entries(1)) > 0 && len(b.Entries(2)) > 0 })
	if n := len(f.sent()); n != 2 {
		t.Errorf("%d card prompts, want 2", n)
	}
	if b.Entries(3) != nil {
		t.Error("carded a chapter not reached")
	}
	mu.Lock()
	if len(changed) != 2 {
		t.Errorf("changes: %v", changed)
	}
	mu.Unlock()
	b.Ensure(1) // done already
	time.Sleep(20 * time.Millisecond)
	if n := len(f.sent()); n != 2 {
		t.Errorf("redid a done chapter: %d prompts", n)
	}
}

func TestEnsureFailureIsKeptUntilRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	var mu sync.Mutex
	fail := func(context.Context, string, string) (string, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return "not json", nil
	}
	b, _ := Open(ctx, t.TempDir(), "k", threeChapters(), fail)
	b.profile = &Profile{}
	b.Ensure(3) // the last chapter: only itself
	waitUntil(t, "failure", func() bool { _, f := b.Status(3); return f != "" })
	b.Ensure(3)
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	if calls != 1 {
		t.Errorf("retried by itself: %d calls", calls)
	}
	mu.Unlock()
	b.Retry(3)
	b.Ensure(3)
	waitUntil(t, "second try", func() bool { mu.Lock(); defer mu.Unlock(); return calls == 2 })
}

func TestTwoWritersKeepEachOther(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fakeClaude{}
	dir := t.TempDir()
	a, _ := Open(ctx, dir, "k", threeChapters(), f.ask)
	b, _ := Open(ctx, dir, "k", threeChapters(), f.ask)
	a.profile, b.profile = &Profile{}, &Profile{}

	// a cards chapter one while b ticks an item in chapter two
	a.Ensure(1)
	b.SetKnown(1, "Suppresses", true)
	waitUntil(t, "a's cards", func() bool { return len(a.Entries(1)) > 0 && len(a.Entries(2)) > 0 })
	// b adds to chapter one's card, made by a
	if _, err := b.Add(0, []string{"sigh"}); err != nil {
		t.Fatal(err)
	}
	c, _ := Open(ctx, dir, "k", threeChapters(), f.ask)
	var texts []string
	for _, e := range c.Entries(1) {
		texts = append(texts, e.Text)
	}
	if strings.Join(texts, "|") != "suppresses|sigh" {
		t.Errorf("chapter one on disk: %q", texts)
	}
	if !c.Known(2)["suppresses"] {
		t.Error("b's tick was lost")
	}
	// a ticks too: b's tick stays
	a.SetKnown(0, "sigh", true)
	c, _ = Open(ctx, dir, "k", threeChapters(), f.ask)
	if !c.Known(2)["suppresses"] || !c.Known(1)["sigh"] {
		t.Errorf("ticks: %v %v", c.Known(1), c.Known(2))
	}
}

func TestWebJSON(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fakeClaude{}
	b, _ := Open(ctx, t.TempDir(), "k", threeChapters(), f.ask)
	b.profile = &Profile{}
	b.Ensure(2)
	waitUntil(t, "card", func() bool { return len(b.Entries(2)) > 0 })
	b.SetKnown(1, "suppresses", true)
	got := b.WebJSON(true, 3, false)
	if !strings.Contains(got, `"on":true,"level":3`) || !strings.Contains(got, `"2":[{"text":"suppresses","meaning":"kìm nén","level":3,"known":true}]`) {
		t.Errorf("web json: %s", got)
	}
	if got := b.WebJSON(false, 2, true); got != `{"on":false,"level":2,"margin":true,"chapters":{}}` {
		t.Errorf("off: %s", got)
	}
	var none *Book
	if got := none.WebJSON(true, 2, false); !strings.Contains(got, `"chapters":{}`) {
		t.Errorf("nil book: %s", got)
	}
}

func TestAttachCalibratesTheFirstChapter(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fakeClaude{}
	b, _ := Open(ctx, t.TempDir(), "k", threeChapters(), f.ask)
	a, err := Attach(b, -1)
	if err != nil {
		t.Fatal(err)
	}
	profiled := make(chan bool, 1)
	b.OnProfile = func() { profiled <- true }
	srv := httptest.NewServer(a)
	defer srv.Close()
	get := func(path string) string {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return string(data)
	}
	a.Calibrate()
	if st := get("/api/state"); !strings.Contains(st, `"stage":"calibrate"`) || !strings.Contains(st, `"chapter":"one"`) {
		t.Errorf("state: %.200s", st)
	}
	if ch := get("/api/chapter"); !strings.Contains(ch, "chapter one") {
		t.Errorf("chapter: %.120s", ch)
	}
	a.saveMarks(Calibration{ReadTo: 2, Finished: true, Marks: []Mark{{Text: "sigh", Kind: "unknown"}}})
	a.analyze("")
	select {
	case <-profiled:
	case <-time.After(3 * time.Second):
		t.Fatal("OnProfile not called")
	}
	if !b.HasProfile() {
		t.Error("Word Wise doesn't see the profile")
	}
	// with a profile, marking again revises it: the old profile goes along
	a.Calibrate()
	if st := get("/api/state"); !strings.Contains(st, `"stage":"calibrate"`) {
		t.Errorf("recalibrate state: %.200s", st)
	}
	n := len(f.sent())
	a.analyze("")
	waitUntil(t, "revision", func() bool { return len(f.sent()) > n })
	if p := f.sent()[n]; !strings.Contains(p, "to revise rather than start over") || !strings.Contains(p, "Their marks:") {
		t.Errorf("re-marking prompt lacks the old profile or the marks:\n%.400s", p)
	}
}

func TestRemoveOnlyWhatTheReaderAdded(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fakeClaude{}
	dir := t.TempDir()
	b, _ := Open(ctx, dir, "k", threeChapters(), f.ask)
	b.profile = &Profile{}
	b.Ensure(3)
	waitUntil(t, "card", func() bool { return len(b.Entries(3)) > 0 })
	if _, err := b.Add(2, []string{"sigh"}); err != nil {
		t.Fatal(err)
	}
	b.SetKnown(2, "sigh", true)
	if b.Remove(2, "suppresses") {
		t.Error("removed an item Claude made")
	}
	if !b.Remove(2, "Sigh") {
		t.Fatal("did not remove the added item")
	}
	c, _ := Open(ctx, dir, "k", threeChapters(), f.ask)
	var texts []string
	for _, e := range c.Entries(3) {
		texts = append(texts, e.Text)
	}
	if strings.Join(texts, "|") != "suppresses" || c.Known(3)["sigh"] {
		t.Errorf("on disk: %q known %v", texts, c.Known(3))
	}
	if b.Remove(2, "sigh") {
		t.Error("removed twice")
	}
}

func TestRedoKeepsAddsAndMarksOldCards(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fakeClaude{}
	b, _ := Open(ctx, t.TempDir(), "k", threeChapters(), f.ask)
	a, _ := Attach(b, -1)
	b.profile = &Profile{}
	a.generate(0, -1, false)
	waitUntil(t, "cards", func() bool { return len(b.Entries(1))*len(b.Entries(2))*len(b.Entries(3)) > 0 })
	b.Add(0, []string{"sigh"})
	state := func() []chapterState {
		rec := httptest.NewRecorder()
		a.writeState(rec)
		var st struct{ Chapters []chapterState }
		json.Unmarshal(rec.Body.Bytes(), &st)
		return st.Chapters
	}
	if st := state(); st[0].Stale || !st[0].Touched || st[1].Touched {
		t.Errorf("before relevel: %+v", st)
	}
	// a revised profile: the cards were made with the old one
	a.mu.Lock()
	a.profile = &Profile{Made: time.Now()}
	a.mu.Unlock()
	if st := state(); !st[0].Stale || !st[2].Stale {
		t.Errorf("after relevel: %+v", st)
	}
	n := len(f.sent())
	a.generate(0, -1, true)
	waitUntil(t, "redo", func() bool { return len(f.sent()) == n+3 && !state()[0].Stale && !state()[2].Stale })
	var texts []string
	for _, e := range b.Entries(1) {
		texts = append(texts, e.Text)
	}
	if strings.Join(texts, "|") != "suppresses|sigh" {
		t.Errorf("redo lost the added item: %q", texts)
	}
}
