package vocab

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// A book's vocabulary in one file, to keep or to take to another machine:
// the reader's profile, the cards, what was ticked known, and the reviews.
// Importing it puts them back, after saving what was there beside them.

type backup struct {
	Tome     string    `json:"tome"` // "vocab"
	Version  int       `json:"version"`
	Exported time.Time `json:"exported"`
	Book     struct {
		Title  string `json:"title"`
		Author string `json:"author"`
	} `json:"book"`
	Profile  *Profile `json:"profile,omitempty"`
	Cards    Deck     `json:"cards"`
	Feedback Feedback `json:"feedback"`
	Review   Review   `json:"review"`
}

// Export is the book's vocabulary as one JSON file.
func (b *Book) Export() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return json.MarshalIndent(b.backupLocked(), "", " ")
}

func (b *Book) backupLocked() backup {
	b.loadDeckLocked()
	b.loadFeedbackLocked()
	x := backup{Tome: "vocab", Version: 1, Exported: time.Now(), Profile: b.profile,
		Cards: b.deck, Feedback: b.fb, Review: b.loadReviewLocked()}
	x.Book.Title, x.Book.Author = b.book.Title, b.book.Author
	return x
}

// Import puts back a file from Export, for this book only. What was there
// is saved first, as before-import.json in the book's folder.
func (b *Book) Import(data []byte) error {
	var x backup
	if err := json.Unmarshal(data, &x); err != nil || x.Tome != "vocab" {
		return fmt.Errorf("đây không phải file xuất từ tome")
	}
	if x.Version > 1 {
		return fmt.Errorf("file này từ bản tome mới hơn, hãy cập nhật tome")
	}
	b.mu.Lock()
	if fold(x.Book.Title) != fold(b.book.Title) {
		b.mu.Unlock()
		return fmt.Errorf("file này là của sách “%s”, không phải “%s”", x.Book.Title, b.book.Title)
	}
	old, _ := json.MarshalIndent(b.backupLocked(), "", " ")
	if err := writeFile(filepath.Join(b.bookDir, "before-import.json"), old); err != nil {
		b.mu.Unlock()
		return err
	}
	if x.Feedback.Known == nil {
		x.Feedback.Known = map[string][]string{}
	}
	writeJSON(b.feedbackPath(), x.Feedback)
	writeJSON(b.reviewPath(), x.Review)
	b.fb = x.Feedback
	b.changeDeckLocked(func(d *Deck) {
		got := map[int]DeckPart{}
		for _, p := range x.Cards.Chapters {
			got[p.Index] = p
		}
		for i := range d.Chapters {
			p := got[d.Chapters[i].Index]
			d.Chapters[i].Entries, d.Chapters[i].Done, d.Chapters[i].Made = p.Entries, p.Done, p.Made
		}
	})
	profile := x.Profile != nil
	if profile {
		b.profile = x.Profile
		writeJSON(filepath.Join(b.dir, "profile.json"), x.Profile)
	}
	n := len(b.chapters)
	b.mu.Unlock()
	if profile && b.OnProfile != nil {
		go b.OnProfile()
	}
	for i := range n {
		b.changed(i)
	}
	return nil
}

// exportName is the file name for a book's export.
func exportName(title string) string {
	var s strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			s.WriteRune(r)
			dash = false
		} else if !dash && s.Len() > 0 {
			s.WriteByte('-')
			dash = true
		}
	}
	name := strings.Trim(s.String(), "-")
	if name == "" {
		name = "book"
	}
	return "tome-vocab-" + name + ".json"
}
