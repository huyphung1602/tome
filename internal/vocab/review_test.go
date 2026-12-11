package vocab

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// reviewBook is threeChapters with cards: "suppresses" is on two of them.
func reviewBook(t *testing.T, dir string) *Book {
	t.Helper()
	b, err := Open(context.Background(), dir, "k", threeChapters(), (&fakeClaude{}).ask)
	if err != nil {
		t.Fatal(err)
	}
	b.profile = &Profile{Level: "B2"}
	b.mu.Lock()
	b.changeDeckLocked(func(d *Deck) {
		d.Chapters[0].Entries = Place(b.chapters[0], []Item{
			{Text: "suppresses", Kind: "word", Meaning: "kìm nén", Level: 3},
			{Text: "a sigh", Kind: "phrase", Meaning: "tiếng thở dài", Level: 2},
			{Text: "chapter one", Kind: "phrase", Meaning: "chương một", Level: 1},
		})
		d.Chapters[1].Entries = Place(b.chapters[1], []Item{
			{Text: "suppresses", Kind: "word", Meaning: "nén lại", Level: 3},
			{Text: "chapter two", Kind: "phrase", Meaning: "chương hai", Level: 1},
		})
		d.Chapters[2].Entries = Place(b.chapters[2], []Item{
			{Text: "chapter three", Kind: "phrase", Meaning: "chương ba", Level: 1},
		})
		for i := range d.Chapters {
			d.Chapters[i].Done = true
		}
	})
	b.mu.Unlock()
	return b
}

// answerAll answers every question of the review, right when right says so.
func answerAll(t *testing.T, b *Book, right func(text string) bool) []string {
	t.Helper()
	var asked []string
	for {
		st := b.ReviewState()
		if st.Question == nil {
			return asked
		}
		q := st.Question
		asked = append(asked, q.Text)
		b.mu.Lock()
		_, ok := b.questionLocked(b.loadReviewLocked().Session)
		b.mu.Unlock()
		choice := ok
		if !right(q.Text) {
			choice = (ok + 1) % len(q.Options)
		}
		if _, err := b.AnswerReview(q.N-1, choice); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReviewAsksEachItemOnceInItsSentence(t *testing.T) {
	b := reviewBook(t, t.TempDir())
	b.SetKnown(0, "chapter one", true)
	if err := b.StartReview([]int{0, 1}, false); err != nil {
		t.Fatal(err)
	}
	st := b.ReviewState()
	q := st.Question
	if q == nil || q.Total != 3 {
		t.Fatalf("suppresses twice, a sigh, chapter two; not chapter one, ticked known: %+v", q)
	}
	if len(q.Options) != 4 {
		t.Errorf("options: %v", q.Options)
	}
	again := b.ReviewState().Question
	if !reflect.DeepEqual(q, again) {
		t.Errorf("the same question should look the same when asked again:\n%+v\n%+v", q, again)
	}
	seen := map[string]bool{}
	for _, o := range q.Options {
		if seen[o] {
			t.Errorf("an option twice: %v", q.Options)
		}
		seen[o] = true
	}
	// the sentence, cut around the item
	if got := q.Before + "[" + q.Text + "]" + q.After; !strings.Contains(got, "He [suppresses] a sigh in chapter") && !strings.Contains(got, "He suppresses [a sigh] in chapter") && !strings.Contains(got, "[chapter two]") {
		t.Errorf("sentence: %q", got)
	}
	if _, err := b.AnswerReview(5, 0); err != errAnswered {
		t.Errorf("an answer to another question should be refused, got %v", err)
	}
	asked := answerAll(t, b, func(text string) bool { return text != "a sigh" })
	if len(asked) != 3 {
		t.Errorf("asked %v", asked)
	}
	res := b.ReviewState().Results
	if res == nil || res.Total != 3 || res.Right != 2 || len(res.Missed) != 1 || res.Missed[0].Text != "a sigh" {
		t.Fatalf("results: %+v", res)
	}
	if res.Levels[2] != [2]int{0, 1} {
		t.Errorf("by level: %v", res.Levels)
	}

	// again, the misses only
	if err := b.StartReview(nil, true); err != nil {
		t.Fatal(err)
	}
	if got := answerAll(t, b, func(string) bool { return true }); !reflect.DeepEqual(got, []string{"a sigh"}) {
		t.Errorf("retry asked %v", got)
	}
}

func TestTwoRightAnswersTickAnItemKnown(t *testing.T) {
	b := reviewBook(t, t.TempDir())
	for round := 1; round <= 2; round++ {
		if err := b.StartReview([]int{2}, false); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		answerAll(t, b, func(string) bool { return true })
		b.EndReview()
	}
	if !b.Known(b.chapters[2].Index)["chapter three"] {
		t.Error("two right answers should tick it known")
	}
	if err := b.StartReview([]int{2}, false); err == nil {
		t.Error("nothing should be left to review in chapter three")
	}
	st := b.ReviewState()
	if st.Chapters[2].Count != 0 || st.Chapters[0].Count != 3 {
		t.Errorf("counts: %+v", st.Chapters)
	}
	if st.Last == nil || st.Last.Total != 1 || st.Last.Right != 1 {
		t.Errorf("last: %+v", st.Last)
	}
}

func TestMissesGoToTheNextRevision(t *testing.T) {
	f := &fakeClaude{}
	b := reviewBook(t, t.TempDir())
	b.Ask = f.ask
	a, err := Attach(b, -1)
	if err != nil {
		t.Fatal(err)
	}
	b.StartReview([]int{0}, false)
	answerAll(t, b, func(text string) bool { return text != "suppresses" })
	if !a.Relevel() {
		t.Fatal("misses alone should be enough to revise the profile")
	}
	waitUntil(t, "the revision", func() bool { return len(f.sent()) > 0 })
	if p := f.sent()[0]; !strings.Contains(p, "still got wrong in a multiple choice review") || !strings.Contains(p, "suppresses") {
		t.Errorf("prompt: %s", p)
	}
}

func TestExportAndImport(t *testing.T) {
	src := reviewBook(t, t.TempDir())
	src.SetKnown(0, "a sigh", true)
	src.StartReview([]int{1}, false)
	answerAll(t, src, func(string) bool { return false })
	data, err := src.Export()
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	dst, _ := Open(context.Background(), dir, "other-key", threeChapters(), (&fakeClaude{}).ask)
	if err := dst.Import(data); err != nil {
		t.Fatal(err)
	}
	if !dst.HasCards() || !dst.HasProfile() || !dst.Known(dst.chapters[0].Index)["a sigh"] {
		t.Error("cards, profile and ticks should come over")
	}
	if st := dst.ReviewState(); st.Results == nil || st.Results.Total != 2 {
		t.Errorf("the review should come over: %+v", st.Results)
	}
	if _, err := os.Stat(filepath.Join(dir, "vocab", "other-key", "before-import.json")); err != nil {
		t.Error("what was there should be kept beside")
	}
	// a fresh open reads the same back
	again, _ := Open(context.Background(), dir, "other-key", threeChapters(), (&fakeClaude{}).ask)
	if len(again.Entries(again.chapters[0].Index)) != 3 {
		t.Error("the cards should be saved")
	}

	other := threeChapters()
	other.Title = "Another"
	wrong, _ := Open(context.Background(), t.TempDir(), "k", other, (&fakeClaude{}).ask)
	if err := wrong.Import(data); err == nil || !strings.Contains(err.Error(), "Three") {
		t.Errorf("another book's file should be refused, got %v", err)
	}
	if err := wrong.Import([]byte(`{"hello": 1}`)); err == nil {
		t.Error("a file that isn't tome's should be refused")
	}
	var x map[string]any
	json.Unmarshal(data, &x)
	if x["tome"] != "vocab" || exportName("Normal People: A Novel") != "tome-vocab-normal-people-a-novel.json" {
		t.Errorf("format %v, name %s", x["tome"], exportName("Normal People: A Novel"))
	}
}
