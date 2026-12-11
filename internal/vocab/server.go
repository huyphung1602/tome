package vocab

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/huyphung1602/tome/internal/epub"
	"github.com/huyphung1602/tome/internal/web"
)

//go:embed app.html
var appPage string

//go:embed cards.html
var cardsPage string

//go:embed print.html
var printPage string

//go:embed review.html
var reviewPage string

// App runs `tome vocab` for one book: the calibration page, the profile,
// and the cards, served on localhost behind a random token.
type App struct {
	*Book

	calib     int // position in chapters of the chapter to read
	cal       Calibration
	analyzing bool
	recal     bool   // the reader asked to calibrate again
	err       string // the last failure, for the page
	phone     string // the cards' address on the local network
}

// New prepares the app; calib is the chapter to read, as a position in
// Chapters(book), or -1 for the first long one.
func New(ctx context.Context, stateDir, key string, book *epub.Book, calib int, ask Ask) (*App, error) {
	b, err := Open(ctx, stateDir, key, book, ask)
	if err != nil {
		return nil, err
	}
	return Attach(b, calib)
}

// Attach makes the page for a book already open, as tome does for the
// book being read so the page and Word Wise share one set of cards.
func Attach(b *Book, calib int) (*App, error) {
	a := &App{Book: b}
	if err := a.SetCalib(calib); err != nil {
		return nil, err
	}
	return a, nil
}

// SetCalib picks the chapter to read and mark, as a position in the
// chapters, or -1 for the first long one.
func (a *App) SetCalib(calib int) error {
	chs := a.chapters
	if calib < 0 {
		calib = 0
		for i, c := range chs {
			if c.Words >= 1500 {
				calib = i
				break
			}
		}
	}
	if calib >= len(chs) {
		return fmt.Errorf("the book has %d chapters", len(chs))
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calib, a.cal = calib, Calibration{}
	var cal Calibration
	if readJSON(filepath.Join(a.dir, "calibration.json"), &cal) && cal.Book == a.book.Title && cal.Chapter == chs[calib].Index {
		a.cal = cal
	}
	return nil
}

// Calibrate opens the page at the marking step, on the book's first long
// chapter. With a profile already, the marks revise it rather than start
// over.
func (a *App) Calibrate() {
	a.SetCalib(-1)
	a.mu.Lock()
	a.recal = a.profile != nil
	a.mu.Unlock()
}

// generate cards the chapters from position from to position to (the
// end if negative); redo makes them again even if they are done.
func (a *App) generate(from, to int, redo bool) {
	a.mu.Lock()
	a.err = ""
	if to < 0 || to >= len(a.chapters) {
		to = len(a.chapters) - 1
	}
	var todo []int
	for i := max(from, 0); i <= to; i++ {
		if redo || !a.deck.Chapters[i].Done {
			todo = append(todo, i)
		}
	}
	a.mu.Unlock()
	a.start(todo, redo)
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	post := r.Method == http.MethodPost
	switch p := r.URL.Path; {
	case p == "/" && !post:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, strings.Replace(appPage, "/*FONTS*/", web.FontFaces(""), 1))
	case p == "/cards" && !post:
		// served, the page keeps its ticks here instead of in the browser
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(strings.Replace(string(a.render(cardsPage)), "/*LIVE*/false", "true", 1)))
	case p == "/qr.svg" && !post:
		w.Header().Set("Content-Type", "image/svg+xml")
		url := a.Phone()
		if r.URL.Query().Get("p") == "review" { // the review, not the cards
			url = strings.TrimSuffix(url, "cards") + "review"
		}
		fmt.Fprint(w, web.QRSVG(url))
	case p == "/api/fb" && !post:
		a.mu.Lock()
		data, _ := json.Marshal(a.fb)
		a.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	case p == "/api/known" && post:
		var req struct {
			Chapter int    `json:"chapter"`
			Text    string `json:"text"`
			Known   bool   `json:"known"`
		}
		if body(w, r, &req) {
			a.SetKnown(req.Chapter, req.Text, req.Known)
		}
	case p == "/api/add" && post:
		var req struct {
			Chapter int      `json:"chapter"`
			Texts   []string `json:"texts"`
		}
		if !body(w, r, &req) {
			return
		}
		res, err := a.Add(req.Chapter, req.Texts)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(res)
	case p == "/api/remove" && post:
		var req struct {
			Chapter int    `json:"chapter"`
			Text    string `json:"text"`
		}
		if body(w, r, &req) && !a.Remove(req.Chapter, req.Text) {
			http.Error(w, "only items you added can be removed", http.StatusBadRequest)
		}
	case p == "/api/relevel" && post:
		if !a.Relevel() {
			http.Error(w, "nothing to go on", http.StatusBadRequest)
		}
	case p == "/print" && !post:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(a.render(printPage))
	case strings.HasPrefix(p, "/fonts/") && !post:
		data, err := web.Font(strings.TrimPrefix(p, "/fonts/"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "font/woff2")
		w.Write(data)
	case p == "/api/state" && !post:
		a.writeState(w)
	case p == "/api/chapter" && !post:
		a.writeChapter(w, r)
	case p == "/api/marks" && post:
		var c Calibration
		if !body(w, r, &c) {
			return
		}
		a.saveMarks(c)
	case p == "/api/analyze" && post:
		var req struct{ Note string }
		if !body(w, r, &req) {
			return
		}
		a.analyze(req.Note)
	case p == "/api/recalibrate" && post:
		a.mu.Lock()
		a.recal = true
		a.mu.Unlock()
	case p == "/api/generate" && post:
		var req struct {
			From int  `json:"from"`
			To   *int `json:"to"` // last chapter position, the end if left out
			Redo bool `json:"redo"`
		}
		if !body(w, r, &req) {
			return
		}
		to := -1
		if req.To != nil {
			to = *req.To
		}
		a.generate(req.From, to, req.Redo)
	case p == "/review" && !post:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, strings.Replace(reviewPage, "/*FONTS*/", web.FontFaces(""), 1))
	case p == "/api/review" && !post:
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(a.ReviewState())
	case p == "/api/review/start" && post:
		var req struct {
			Chapters []int `json:"chapters"`
			Retry    bool  `json:"retry"`
		}
		if !body(w, r, &req) {
			return
		}
		if err := a.StartReview(req.Chapters, req.Retry); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
	case p == "/api/review/answer" && post:
		var req struct {
			At     int `json:"at"` // the question's position, 0-based
			Choice int `json:"choice"`
		}
		if !body(w, r, &req) {
			return
		}
		v, err := a.AnswerReview(req.At, req.Choice)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	case p == "/api/review/end" && post:
		a.EndReview()
	case p == "/api/export" && !post:
		data, err := a.Export()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", exportName(a.book.Title)))
		w.Write(data)
	case p == "/api/import" && post:
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
		if err == nil {
			err = a.Import(data)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
	case p == "/api/reveal" && post:
		reveal(filepath.Join(a.bookDir, "cards.html"))
	default:
		http.NotFound(w, r)
	}
}

func body(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(v); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

type chapterState struct {
	Title   string `json:"title"`
	First   int    `json:"first,omitempty"`
	Last    int    `json:"last,omitempty"`
	Status  string `json:"status"` // waiting, working, done, failed
	Count   int    `json:"count"`
	Err     string `json:"err,omitempty"`
	Stale   bool   `json:"stale,omitempty"`   // made with an older profile
	Touched bool   `json:"touched,omitempty"` // the reader ticked or added something: read
}

func (a *App) writeState(w http.ResponseWriter) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := struct {
		Stage    string         `json:"stage"`
		Title    string         `json:"title"`
		Author   string         `json:"author"`
		Profile  *Profile       `json:"profile"`
		Marks    Calibration    `json:"calibration"`
		Chapter  string         `json:"chapter"`
		Chapters []chapterState `json:"chapters"`
		Err      string         `json:"err,omitempty"`
		Folder   string         `json:"folder"`
		Phone    string         `json:"phone"`
		Known    int            `json:"known"`  // card items ticked as known in this book
		Added    int            `json:"added"`  // items the reader added
		Missed   int            `json:"missed"` // items still wrong in reviews
	}{Title: a.book.Title, Author: a.book.Author, Profile: a.profile, Marks: a.cal,
		Chapter: a.chapters[a.calib].Title, Err: a.err, Folder: a.bookDir, Phone: a.phone}
	known, added := a.evidenceLocked()
	st.Known, st.Added, st.Missed = len(known), len(added), len(a.missedLocked())
	done, busy := 0, false
	for i, p := range a.deck.Chapters {
		cs := chapterState{Title: p.Title, First: p.First, Last: p.Last, Count: len(p.Entries), Status: "waiting"}
		cs.Stale = p.Done && a.profile != nil && a.profile.Made.After(p.Made)
		cs.Touched = len(a.fb.Known[strconv.Itoa(i)]) > 0
		for _, e := range p.Entries {
			cs.Touched = cs.Touched || e.Added
		}
		switch {
		case a.working[i]:
			cs.Status, busy = "working", true
		case a.failed[i] != "":
			cs.Status, cs.Err = "failed", a.failed[i]
		case p.Done:
			cs.Status = "done"
			done++
		}
		st.Chapters = append(st.Chapters, cs)
	}
	switch {
	case a.analyzing:
		st.Stage = "analyzing"
	case a.profile == nil || a.recal:
		st.Stage = "calibrate"
	case busy:
		st.Stage = "generating"
	case done > 0:
		st.Stage = "cards"
	default:
		st.Stage = "profile"
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(st)
}

func (a *App) saveMarks(c Calibration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c.Book, c.Chapter = a.book.Title, a.chapters[a.calib].Index
	a.cal = c
	writeJSON(filepath.Join(a.dir, "calibration.json"), c)
}

// analyze works out the profile from the calibration, or revises it with
// the reader's note, in the background.
func (a *App) analyze(note string) {
	a.mu.Lock()
	if a.analyzing {
		a.mu.Unlock()
		return
	}
	a.analyzing, a.err = true, ""
	var text string
	var marks []Mark
	prev := a.profile
	if a.recal || prev == nil {
		// only the part they read: unmarked text they never reached isn't known
		ch := a.chapters[a.calib]
		n := min(max(a.cal.ReadTo, 1), len(ch.Paras))
		ch.Paras = ch.Paras[:n]
		text, marks = ch.Text(), a.cal.Marks
	}
	a.mu.Unlock()
	go func() {
		a.Log("analyzing your marks…")
		p, err := Analyze(a.ctx, a.Ask, text, marks, prev, note)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.analyzing = false
		if err != nil {
			a.err = "Không phân tích được: " + err.Error()
			a.Log("%s", a.err)
			return
		}
		p.Made = time.Now()
		a.profile, a.recal = &p, false
		writeJSON(filepath.Join(a.dir, "profile.json"), p)
		a.Log("profile: %s, about %d words", p.Level, p.VocabSize)
		if a.OnProfile != nil {
			go a.OnProfile()
		}
	}()
}

// writeChapter sends a chapter to read in the page: the calibration
// chapter, or ?i=N with where its card items are, to add to its card.
func (a *App) writeChapter(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	pos := a.calib
	if q := r.URL.Query().Get("i"); q != "" {
		n, err := strconv.Atoi(q)
		if err != nil || n < 0 || n >= len(a.chapters) {
			http.NotFound(w, r)
			return
		}
		pos = n
	}
	ch := a.chapters[pos]
	type spot struct { // byte offsets in the paragraph
		Para int `json:"para"`
		At   int `json:"at"`
		Len  int `json:"len"`
	}
	var covered []spot
	starts := make([]int, len(ch.Paras))
	off := 0
	for i, p := range ch.Paras {
		starts[i] = off
		off += len(p.Text) + 1
	}
	for _, e := range a.deck.Chapters[pos].Entries {
		for i := len(starts) - 1; i >= 0; i-- {
			if starts[i] <= e.At {
				covered = append(covered, spot{i, e.At - starts[i], len(e.Text)})
				break
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		Chapter
		Pos     int    `json:"pos"`
		Covered []spot `json:"covered"`
	}{ch, pos, covered})
}

// reveal shows a file in the system's file manager.
func reveal(path string) {
	switch runtime.GOOS {
	case "darwin":
		exec.Command("open", "-R", path).Start()
	case "windows":
		exec.Command("explorer", "/select,", path).Start()
	default:
		exec.Command("xdg-open", filepath.Dir(path)).Start()
	}
}
