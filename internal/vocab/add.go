package vocab

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Adding to a card: while reading, the reader names a few words or
// phrases the card missed. Only those go to Claude, with their sentences,
// so it costs a sliver of carding the chapter again.

type explainItem struct {
	Text     string `json:"text"`
	Sentence string `json:"sentence"`
}

func explainPrompt(p Profile, title string, items []explainItem) string {
	ij, _ := json.MarshalIndent(items, "", " ")
	return fmt.Sprintf(`A reader at level %s is reading the chapter "%s" of a novel in print and got stuck on these words or phrases. Explain each one for them.

%s

Return a JSON array with one object per item, in the same order:
[{"text": "...", "kind": "word|phrase|sentence", "meaning": "...", "note": "..."}]
- "text": exactly as given.
- "meaning": Vietnamese, at most 12 words, the sense it has in THIS sentence, not a dictionary list. For a phrase, explain what it means, not a word-for-word translation.
- "note": optional Vietnamese, at most 15 words, only when it helps: slang, a cultural reference, tone, or a grammar pattern. Empty string otherwise.`, p.Level, title, ij)
}

// Explain asks Claude for the meaning of items in their sentences.
func Explain(ctx context.Context, ask Ask, p Profile, title string, items []explainItem) ([]Item, error) {
	reply, err := ask(ctx, system, explainPrompt(p, title, items))
	if err != nil {
		return nil, err
	}
	var out []Item
	if err := decode(reply, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// sentenceAt is the sentence of text around [start, end), within its paragraph.
func sentenceAt(text string, start, end int) string {
	i, j := sentenceBounds(text, start, end)
	return strings.TrimSpace(text[i:j])
}

// sentenceBounds is where the sentence around [start, end) begins and ends.
func sentenceBounds(text string, start, end int) (int, int) {
	i, j := start, end
	for i > 0 && text[i-1] != '\n' && !strings.ContainsRune(".?!", rune(text[i-1])) {
		i--
	}
	for j < len(text) && text[j] != '\n' && !(j > end && strings.ContainsRune(".?!", rune(text[j-1]))) {
		j++
	}
	return i, j
}

// evidenceLocked is what this book showed about the reader's level: the
// card items they already knew and the ones they had to add.
func (a *Book) evidenceLocked() (known, added []string) {
	for i, p := range a.deck.Chapters {
		known = append(known, a.fb.Known[strconv.Itoa(i)]...)
		for _, e := range p.Entries {
			if e.Added {
				added = append(added, strings.TrimSpace(e.Before+"["+e.Text+"]"+e.After))
			}
		}
	}
	return
}

// Relevel revises the profile with what this book showed. The cards stay
// as they are; the new profile is for the books after.
func (a *App) Relevel() bool {
	a.mu.Lock()
	known, added := a.evidenceLocked()
	missed := a.missedLocked()
	busy := a.analyzing
	a.mu.Unlock()
	if busy || len(known)+len(added)+len(missed) == 0 {
		return false
	}
	var b strings.Builder
	fmt.Fprintf(&b, "While reading %q with cards made from this profile:\n", a.book.Title)
	if len(known) > 0 {
		fmt.Fprintf(&b, "- %d card items they already knew, so the cards overestimated these: %s\n", len(known), strings.Join(known, ", "))
	}
	if len(added) > 0 {
		fmt.Fprintf(&b, "- %d items the cards missed and they had to add (in [brackets], with the words around them): %s\n", len(added), strings.Join(added, "; "))
	}
	if len(missed) > 0 {
		some := missed[:min(len(missed), 150)] // enough to go on, in a prompt of reasonable size
		fmt.Fprintf(&b, "- %d card items they still got wrong in a multiple choice review after reading, so the cards were right about these (%d of them): %s\n", len(missed), len(some), strings.Join(some, ", "))
	}
	a.analyze(b.String())
	return true
}
