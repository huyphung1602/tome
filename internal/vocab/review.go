package vocab

import (
	"fmt"
	"math/rand"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Review: after reading, the reader goes over the card items of the
// chapters they pick, one multiple choice question each: the item in its
// sentence, and its meaning among three others from the same book. No
// Claude: everything is on the cards already. Two right answers in a row,
// in two reviews, tick an item known; the misses go into the next
// revision of the reader's profile.

// Mastered is how many right answers in a row tick an item known.
const Mastered = 2

// Review is a book's reviews: every item's record, the review going on,
// and the scores of the ones finished.
type Review struct {
	Stats   map[string]*WordStat `json:"stats"` // by folded text
	Session *Session             `json:"session,omitempty"`
	History []ReviewResult       `json:"history,omitempty"`
}

type WordStat struct {
	Right  int       `json:"right"`
	Wrong  int       `json:"wrong"`
	Streak int       `json:"streak"` // right answers in a row
	Last   time.Time `json:"last"`
}

// Session is a review going on: the items to ask, in order, and the
// answers so far. Its options are drawn from Seed, so a page opened again,
// or on a phone, shows the same question the same way.
type Session struct {
	Chapters []int       `json:"chapters"` // positions
	Queue    []ReviewRef `json:"queue"`
	At       int         `json:"at"`
	Answers  []Answer    `json:"answers"`
	Seed     int64       `json:"seed"`
	Started  time.Time   `json:"started"`
}

type ReviewRef struct {
	Pos  int    `json:"pos"`
	Text string `json:"text"`
}

type Answer struct {
	ReviewRef
	OK      bool `json:"ok"`
	Skipped bool `json:"skipped,omitempty"` // "I don't know"
}

type ReviewResult struct {
	Date     time.Time `json:"date"`
	Chapters []int     `json:"chapters"`
	Total    int       `json:"total"`
	Right    int       `json:"right"`
}

// Question is one item to answer.
type Question struct {
	N       int      `json:"n"` // 1-based
	Total   int      `json:"total"`
	Chapter string   `json:"chapter"`
	Before  string   `json:"before"` // the sentence around the item
	Text    string   `json:"text"`
	After   string   `json:"after"`
	Options []string `json:"options"`
	Level   int      `json:"level"`
	Added   bool     `json:"added,omitempty"`
}

func (b *Book) reviewPath() string { return filepath.Join(b.bookDir, "review.json") }

func (b *Book) loadReviewLocked() Review {
	var r Review
	readJSON(b.reviewPath(), &r)
	if r.Stats == nil {
		r.Stats = map[string]*WordStat{}
	}
	return r
}

// entryLocked finds an item of a chapter's card by its text.
func (b *Book) entryLocked(ref ReviewRef) (Entry, bool) {
	if ref.Pos < 0 || ref.Pos >= len(b.deck.Chapters) {
		return Entry{}, false
	}
	for _, e := range b.deck.Chapters[ref.Pos].Entries {
		if fold(e.Text) == fold(ref.Text) {
			return e, true
		}
	}
	return Entry{}, false
}

// reviewable is the items of the chapters at positions chs to ask: not
// ticked known, with a meaning, each text once.
func (b *Book) reviewableLocked(chs []int) []ReviewRef {
	var out []ReviewRef
	seen := map[string]bool{}
	for _, pos := range chs {
		if pos < 0 || pos >= len(b.deck.Chapters) {
			continue
		}
		known := map[string]bool{}
		for _, t := range b.fb.Known[strconv.Itoa(pos)] {
			known[t] = true
		}
		for _, e := range b.deck.Chapters[pos].Entries {
			k := fold(e.Text)
			if seen[k] || known[strings.ToLower(strings.TrimSpace(e.Text))] || strings.TrimSpace(e.Meaning) == "" {
				continue
			}
			seen[k] = true
			out = append(out, ReviewRef{pos, e.Text})
		}
	}
	return out
}

// StartReview begins a review of the chapters at positions chs, or, with
// retry, of what the finished review got wrong. The items missed before
// come first, the rest shuffled.
func (b *Book) StartReview(chs []int, retry bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.loadDeckLocked()
	b.loadFeedbackLocked()
	r := b.loadReviewLocked()
	var queue []ReviewRef
	if retry {
		if r.Session == nil {
			return fmt.Errorf("không có bài ôn nào vừa làm")
		}
		chs = r.Session.Chapters
		for _, a := range r.Session.Answers {
			if !a.OK {
				queue = append(queue, a.ReviewRef)
			}
		}
	} else {
		queue = b.reviewableLocked(chs)
	}
	if len(queue) == 0 {
		return fmt.Errorf("không còn mục nào để ôn trong các chương này")
	}
	seed := time.Now().UnixNano()
	rng := rand.New(rand.NewSource(seed))
	rng.Shuffle(len(queue), func(i, j int) { queue[i], queue[j] = queue[j], queue[i] })
	missed := func(ref ReviewRef) bool {
		s := r.Stats[fold(ref.Text)]
		return s != nil && s.Wrong > 0 && s.Streak == 0
	}
	var first, rest []ReviewRef
	for _, q := range queue {
		if missed(q) {
			first = append(first, q)
		} else {
			rest = append(rest, q)
		}
	}
	r.Session = &Session{Chapters: chs, Queue: append(first, rest...), Seed: seed, Started: time.Now()}
	return writeJSON(b.reviewPath(), r)
}

// EndReview puts the review away, finished or not.
func (b *Book) EndReview() {
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.loadReviewLocked()
	r.Session = nil
	writeJSON(b.reviewPath(), r)
}

// skipGoneLocked moves past items no longer on their card: an add the
// reader removed, a chapter carded again.
func (b *Book) skipGoneLocked(s *Session) {
	for s.At < len(s.Queue) {
		if _, ok := b.entryLocked(s.Queue[s.At]); ok {
			return
		}
		s.Queue = append(s.Queue[:s.At], s.Queue[s.At+1:]...)
	}
}

// questionLocked is the session's question at its position, and which of
// its options is right.
func (b *Book) questionLocked(s *Session) (Question, int) {
	ref := s.Queue[s.At]
	e, _ := b.entryLocked(ref)
	q := Question{N: s.At + 1, Total: len(s.Queue), Chapter: b.chapters[ref.Pos].Title, Text: e.Text, Level: e.Level, Added: e.Added}
	q.Before, q.Text, q.After = b.sentenceLocked(ref.Pos, e)
	rng := rand.New(rand.NewSource(s.Seed + int64(s.At)*7919))
	q.Options = b.optionsLocked(e, rng)
	right := 0
	for i, o := range q.Options {
		if o == strings.TrimSpace(e.Meaning) {
			right = i
		}
	}
	return q, right
}

// sentenceLocked is the sentence of an item of the chapter at pos, cut
// around it.
func (b *Book) sentenceLocked(pos int, e Entry) (before, text, after string) {
	all := b.chapters[pos].Text()
	start, end := e.At, e.At+len(e.Text)
	if e.At < 0 || end > len(all) {
		return e.Before, e.Text, e.After
	}
	i, j := sentenceBounds(all, start, end)
	return strings.TrimLeftFunc(all[i:start], unicode.IsSpace), all[start:end], strings.TrimRightFunc(all[end:j], unicode.IsSpace)
}

// optionsLocked is e's meaning and up to three others from the book,
// shuffled. The others are meanings of the same kind of item (a phrase's
// among phrases) and about as long, so the right one doesn't stand out.
func (b *Book) optionsLocked(e Entry, rng *rand.Rand) []string {
	right := strings.TrimSpace(e.Meaning)
	used := map[string]bool{fold(right): true}
	var same, other []string
	for _, p := range b.deck.Chapters {
		for _, x := range p.Entries {
			m := strings.TrimSpace(x.Meaning)
			if m == "" || used[fold(m)] || fold(x.Text) == fold(e.Text) {
				continue
			}
			used[fold(m)] = true
			if x.Kind == e.Kind {
				same = append(same, m)
			} else {
				other = append(other, m)
			}
		}
	}
	// a few of the closest in length, picked at random
	near := func(ms []string) []string {
		n := utf8.RuneCountInString(right)
		dist := func(m string) int { d := utf8.RuneCountInString(m) - n; return max(d, -d) }
		sort.SliceStable(ms, func(i, j int) bool { return dist(ms[i]) < dist(ms[j]) })
		ms = ms[:min(len(ms), 9)]
		rng.Shuffle(len(ms), func(i, j int) { ms[i], ms[j] = ms[j], ms[i] })
		return ms
	}
	opts := []string{right}
	for _, m := range append(near(same), near(other)...) {
		if len(opts) == 4 {
			break
		}
		opts = append(opts, m)
	}
	rng.Shuffle(len(opts), func(i, j int) { opts[i], opts[j] = opts[j], opts[i] })
	return opts
}

// Verdict is what an answer was.
type Verdict struct {
	OK       bool   `json:"ok"`
	Right    int    `json:"right"` // the right option
	Meaning  string `json:"meaning"`
	Note     string `json:"note,omitempty"`
	Mastered bool   `json:"mastered,omitempty"` // now ticked known
}

// AnswerReview answers the question at position at with option choice,
// or -1 for "I don't know".
func (b *Book) AnswerReview(at, choice int) (Verdict, error) {
	b.mu.Lock()
	b.loadDeckLocked()
	r := b.loadReviewLocked()
	s := r.Session
	if s == nil {
		b.mu.Unlock()
		return Verdict{}, fmt.Errorf("không có bài ôn nào")
	}
	b.skipGoneLocked(s)
	if at != s.At || s.At >= len(s.Queue) {
		b.mu.Unlock()
		return Verdict{}, errAnswered
	}
	ref := s.Queue[s.At]
	e, _ := b.entryLocked(ref)
	_, right := b.questionLocked(s)
	v := Verdict{OK: choice == right, Right: right, Meaning: e.Meaning, Note: e.Note}
	st := r.Stats[fold(ref.Text)]
	if st == nil {
		st = &WordStat{}
		r.Stats[fold(ref.Text)] = st
	}
	st.Last = time.Now()
	if v.OK {
		st.Right++
		st.Streak++
		v.Mastered = st.Streak >= Mastered
	} else {
		st.Wrong++
		st.Streak = 0
	}
	s.Answers = append(s.Answers, Answer{ref, v.OK, choice < 0})
	s.At++
	b.skipGoneLocked(s)
	if s.At >= len(s.Queue) {
		res := ReviewResult{Date: time.Now(), Chapters: s.Chapters, Total: len(s.Answers)}
		for _, a := range s.Answers {
			if a.OK {
				res.Right++
			}
		}
		r.History = append(r.History, res)
	}
	writeJSON(b.reviewPath(), r)
	b.mu.Unlock()
	if v.Mastered {
		b.SetKnown(ref.Pos, ref.Text, true)
	}
	return v, nil
}

var errAnswered = fmt.Errorf("câu này đã được trả lời, có thể từ máy khác")

// ReviewChapter is a chapter in the review's picker.
type ReviewChapter struct {
	Pos     int      `json:"pos"`
	Title   string   `json:"title"`
	Count   int      `json:"count"` // items to ask
	Keys    []string `json:"keys"`  // their folded texts, to count a pick of several chapters
	Done    bool     `json:"done"`  // has a card
	Touched bool     `json:"touched"`
}

// Missed is a wrong answer, for the results.
type Missed struct {
	Text    string `json:"text"`
	Meaning string `json:"meaning"`
	Note    string `json:"note,omitempty"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Skipped bool   `json:"skipped,omitempty"`
}

// ReviewState is the review page's state: the picker, the question, or
// the results of the review just finished.
type ReviewState struct {
	Title    string          `json:"title"`
	Chapters []ReviewChapter `json:"chapters"`
	Question *Question       `json:"question,omitempty"`
	Results  *Results        `json:"results,omitempty"`
	Last     *ReviewResult   `json:"last,omitempty"` // the last review finished
}

type Results struct {
	Total    int            `json:"total"`
	Right    int            `json:"right"`
	Skipped  int            `json:"skipped"`
	Mastered int            `json:"mastered"` // ticked known in this review
	Levels   map[int][2]int `json:"levels"`   // level: right, asked
	Missed   []Missed       `json:"missed"`
}

func (b *Book) ReviewState() ReviewState {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.loadDeckLocked()
	b.loadFeedbackLocked()
	r := b.loadReviewLocked()
	st := ReviewState{Title: b.book.Title}
	if n := len(r.History); n > 0 {
		st.Last = &r.History[n-1]
	}
	for i, p := range b.deck.Chapters {
		c := ReviewChapter{Pos: i, Title: p.Title, Done: p.Done}
		for _, ref := range b.reviewableLocked([]int{i}) {
			c.Keys = append(c.Keys, fold(ref.Text))
		}
		c.Count = len(c.Keys)
		c.Touched = len(b.fb.Known[strconv.Itoa(i)]) > 0
		for _, e := range p.Entries {
			c.Touched = c.Touched || e.Added
		}
		st.Chapters = append(st.Chapters, c)
	}
	s := r.Session
	if s == nil {
		return st
	}
	b.skipGoneLocked(s)
	if s.At < len(s.Queue) {
		q, _ := b.questionLocked(s)
		st.Question = &q
		return st
	}
	res := &Results{Levels: map[int][2]int{}}
	for _, a := range s.Answers {
		e, _ := b.entryLocked(a.ReviewRef)
		res.Total++
		lv := res.Levels[e.Level]
		lv[1]++
		if a.OK {
			res.Right++
			lv[0]++
			if x := r.Stats[fold(a.Text)]; x != nil && x.Streak >= Mastered {
				res.Mastered++
			}
		} else {
			if a.Skipped {
				res.Skipped++
			}
			m := Missed{Text: a.Text, Meaning: e.Meaning, Note: e.Note, Skipped: a.Skipped}
			m.Before, m.Text, m.After = b.sentenceLocked(a.Pos, e)
			res.Missed = append(res.Missed, m)
		}
		res.Levels[e.Level] = lv
	}
	st.Results = res
	return st
}

// missedLocked is what the reader still gets wrong in reviews, for the
// next revision of their profile.
func (b *Book) missedLocked() []string {
	r := b.loadReviewLocked()
	var out []string
	seen := map[string]bool{}
	for _, p := range b.deck.Chapters {
		for _, e := range p.Entries {
			k := fold(e.Text)
			if s := r.Stats[k]; s != nil && s.Wrong > 0 && s.Streak == 0 && !seen[k] {
				seen[k] = true
				out = append(out, e.Text)
			}
		}
	}
	return out
}
