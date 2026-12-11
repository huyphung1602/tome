package vocab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Ask sends a prompt to a model and returns its reply.
type Ask func(ctx context.Context, system, prompt string) (string, error)

// Claude asks the Claude Code CLI in print mode, so tome needs no API key
// of its own. TOME_AI (or its old name, TOME_CLAUDE) names another command
// that answers the same way: the system prompt after --system-prompt, the
// prompt on stdin, the reply on stdout.
func Claude(model string) Ask {
	return func(ctx context.Context, system, prompt string) (string, error) {
		bin, env := "claude", ""
		for _, name := range []string{"TOME_AI", "TOME_CLAUDE"} {
			if v := os.Getenv(name); v != "" {
				bin, env = v, name
				break
			}
		}
		args := []string{"-p", "--tools", "", "--no-session-persistence", "--system-prompt", system}
		if model != "" {
			args = append(args, "--model", model)
		}
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = os.TempDir() // no project instructions from wherever tome runs
		cmd.Stdin = strings.NewReader(prompt)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil {
			if _, ran := err.(*exec.ExitError); !ran && ctx.Err() == nil { // couldn't start it
				if env != "" {
					return "", fmt.Errorf("%s=%s: %w", env, bin, err)
				}
				return "", fmt.Errorf("word wise needs Claude Code (the `claude` command), or TOME_AI: %w", err)
			}
			msg := strings.TrimSpace(errb.String() + " " + out.String())
			return "", fmt.Errorf("%s: %v %s", filepath.Base(bin), err, clip(msg, 300))
		}
		return out.String(), nil
	}
}

// Model is the model to ask: TOME_MODEL, or sonnet.
func Model() string {
	if m := os.Getenv("TOME_MODEL"); m != "" {
		return m
	}
	return "sonnet"
}

// decode reads the JSON value in a reply, ignoring prose or code fences
// around it.
func decode(reply string, v any) error {
	i := strings.IndexAny(reply, "{[")
	if i < 0 {
		return fmt.Errorf("no JSON in reply: %q", clip(reply, 200))
	}
	if err := json.NewDecoder(strings.NewReader(reply[i:])).Decode(v); err != nil {
		return fmt.Errorf("reading reply: %w", err)
	}
	return nil
}

const system = `You help a Vietnamese reader read English novels in print. You judge which words and phrases a specific reader will not understand, and explain them briefly in Vietnamese, in the sense they have in the book. Reply with JSON only, no prose and no code fences.`

// Mark is something the reader marked while reading the calibration chapter.
type Mark struct {
	Text     string `json:"text"`
	Kind     string `json:"kind"` // unknown, guess (guessed from context) or phrase (knew the words, not the meaning)
	Sentence string `json:"sentence"`
}

// Profile is what Claude worked out about the reader.
type Profile struct {
	Summary   string    `json:"summary"`    // for the reader, in Vietnamese
	Level     string    `json:"level"`      // CEFR, e.g. B2
	VocabSize int       `json:"vocab_size"` // estimated word families known
	Weak      []string  `json:"weak"`       // in Vietnamese
	Strong    []string  `json:"strong"`     // in Vietnamese
	Guidance  string    `json:"guidance"`   // for the card writer, in English
	Unknown   []string  `json:"unknown"`    // examples the reader didn't know
	Known     []string  `json:"known"`      // harder words in the text the reader didn't mark
	Notes     []string  `json:"notes"`      // corrections and feedback from the reader, oldest first
	Made      time.Time `json:"made,omitempty"`
}

func profilePrompt(chapter string, marks []Mark, prev *Profile, note string) string {
	var b strings.Builder
	b.WriteString(`A reader read the chapter below and marked every word or phrase that made them stop. Kinds of mark:
- "unknown": did not know it
- "guess": guessed the meaning from context, not sure
- "phrase": knew each word but not what the phrase or sentence meant
Everything they did NOT mark, they understood. Use both sides: the marks show the gaps, the harder words left unmarked show what they already know.

Work out this reader's English reading level and write guidance for someone who will pick, from the rest of the book, the words and phrases this reader will stumble on.

Return a JSON object:
{
  "summary": "2-4 sentences in Vietnamese, addressed to the reader as 'bạn', describing their level and what trips them up",
  "level": "CEFR level, e.g. B1, B2, C1",
  "vocab_size": estimated number of English word families they know (integer),
  "weak": ["3-6 short Vietnamese phrases naming kinds of language they struggle with, e.g. 'phrasal verb', 'tiếng lóng Ireland'"],
  "strong": ["2-4 short Vietnamese phrases for what they handle fine"],
  "guidance": "English, 4-8 sentences, concrete: which kinds of words, phrases, idioms, slang and sentence structures to include on their cards, and which to leave out because they already know them. Mention frequency bands. Never use a word from \"known\" as an example of what to include.",
  "unknown": ["up to 30 of their marked items, most telling first"],
  "known": ["up to 30 words or phrases from the text, harder than average, that they did not mark"]
}
`)
	if prev != nil {
		pj, _ := json.MarshalIndent(prev, "", " ")
		fmt.Fprintf(&b, "\nTheir current profile, to revise rather than start over:\n%s\n", pj)
	}
	if note != "" {
		fmt.Fprintf(&b, "\nThe reader's own correction or feedback, which outweighs your guesses:\n%s\n", note)
	}
	if len(marks) > 0 {
		mj, _ := json.MarshalIndent(marks, "", " ")
		fmt.Fprintf(&b, "\nTheir marks:\n%s\n", mj)
	}
	if chapter != "" {
		fmt.Fprintf(&b, "\nThe text they read:\n<text>\n%s\n</text>\n", chapter)
	}
	return b.String()
}

// Analyze works out the reader's profile from their marks on a chapter,
// revising prev if given.
func Analyze(ctx context.Context, ask Ask, chapter string, marks []Mark, prev *Profile, note string) (Profile, error) {
	reply, err := ask(ctx, system, profilePrompt(chapter, marks, prev, note))
	if err != nil {
		return Profile{}, err
	}
	var p Profile
	if err := decode(reply, &p); err != nil {
		return Profile{}, err
	}
	if prev != nil {
		p.Notes = prev.Notes
	}
	if note != "" {
		p.Notes = append(p.Notes, note)
	}
	return p, nil
}

// Item is one line of a chapter's card as Claude writes it.
type Item struct {
	Text    string `json:"text"`
	Kind    string `json:"kind"`    // word, phrase or sentence
	Meaning string `json:"meaning"` // Vietnamese, in this context
	Note    string `json:"note"`    // optional: slang, culture, grammar
	Level   int    `json:"level"`   // 3 almost surely unknown, 2 probably, 1 borderline
}

func cardPrompt(p Profile, title, text string) string {
	pj, _ := json.MarshalIndent(struct {
		Level    string   `json:"level"`
		Vocab    int      `json:"vocab_size"`
		Weak     []string `json:"weak"`
		Strong   []string `json:"strong"`
		Guidance string   `json:"guidance"`
		Unknown  []string `json:"examples_they_did_not_know"`
		Known    []string `json:"examples_they_knew"`
		Notes    []string `json:"their_feedback"`
	}{p.Level, p.VocabSize, p.Weak, p.Strong, p.Guidance, p.Unknown, p.Known, p.Notes}, "", " ")
	return fmt.Sprintf(`This reader is about to read the chapter below in a printed book. They will keep your list beside the page and glance at it when they get stuck, so they can keep reading without stopping.

The reader:
%s

Pick every word, phrase, idiom, slang expression or hard sentence in the chapter that THIS reader will likely not understand. Judge by their profile, not by general difficulty: include common words they probably don't know, leave out rare words their profile says they handle. Phrasal verbs, idioms, slang, regional expressions (British, Irish), and sentences whose words are easy but whose meaning is not, matter as much as single words. List each item once, at its first appearance.

Return a JSON array in the order the items appear in the text:
[{"text": "...", "kind": "word|phrase|sentence", "meaning": "...", "note": "...", "level": 1-3}]
- "text": copied EXACTLY from the text, same spelling, case and punctuation, so it can be found by search. For a hard sentence, copy only its shortest hard part (at most 12 words).
- "meaning": Vietnamese, at most 12 words, the sense it has in THIS sentence, not a dictionary list. For a phrase or sentence, explain what it means, not a word-for-word translation.
- "note": optional Vietnamese, at most 15 words, only when it helps: slang, a cultural or school-system reference, tone (rude, ironic), or a grammar pattern. Empty string otherwise.
- "level": 3 = this reader almost surely doesn't know it, 2 = probably doesn't, 1 = borderline.

Chapter: %s
<text>
%s
</text>`, pj, title, text)
}

// Card writes a chapter's items for the reader.
func Card(ctx context.Context, ask Ask, p Profile, ch Chapter) ([]Item, error) {
	reply, err := ask(ctx, system, cardPrompt(p, ch.Title, ch.Text()))
	if err != nil {
		return nil, err
	}
	var items []Item
	if err := decode(reply, &items); err != nil {
		return nil, err
	}
	return items, nil
}
