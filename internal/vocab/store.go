package vocab

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Files live under <state>/vocab: the reader's profile and calibration
// are shared by every book, each book's cards sit in a folder of its own.

// Calibration is what the reader marked in the chapter they read.
type Calibration struct {
	Book     string `json:"book"`
	Chapter  int    `json:"chapter"` // spine index
	Marks    []Mark `json:"marks"`
	Spans    []Span `json:"spans"`   // where the marks are, to show them again
	ReadTo   int    `json:"read_to"` // paragraphs read
	Finished bool   `json:"finished"`
}

// Span places a mark in the calibration chapter: paragraph, first and last word.
type Span struct {
	Para int    `json:"para"`
	A    int    `json:"a"`
	B    int    `json:"b"`
	Kind string `json:"kind"`
}

// Deck is a book's cards.
type Deck struct {
	Title    string     `json:"title"`
	Author   string     `json:"author"`
	Chapters []DeckPart `json:"chapters"`
}

type DeckPart struct {
	Index   int       `json:"index"` // spine index
	Title   string    `json:"title"`
	First   int       `json:"first,omitempty"` // print pages
	Last    int       `json:"last,omitempty"`
	Entries []Entry   `json:"entries"`
	Done    bool      `json:"done"`
	Made    time.Time `json:"made,omitempty"` // when Claude made the card, to tell one from an older profile
}

func readJSON(path string, v any) bool {
	data, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(data, v) == nil
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return writeFile(path, data)
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// HasCards reports whether the book with this state key has any cards,
// without opening it.
func HasCards(stateDir, key string) bool {
	var d Deck
	if !readJSON(filepath.Join(stateDir, "vocab", key, "cards.json"), &d) {
		return false
	}
	for _, p := range d.Chapters {
		if len(p.Entries) > 0 {
			return true
		}
	}
	return false
}
