// Command tome is a minimal terminal EPUB reader.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/huyphung1602/tome/internal/clipboard"
	"github.com/huyphung1602/tome/internal/epub"
	"github.com/huyphung1602/tome/internal/kitty"
	"github.com/huyphung1602/tome/internal/library"
	"github.com/huyphung1602/tome/internal/state"
	"github.com/huyphung1602/tome/internal/ui"
	"github.com/huyphung1602/tome/internal/vocab"
	"github.com/huyphung1602/tome/internal/web"
)

// version is set at build time with -ldflags "-X main.version=v1.2.3".
var version = ""

const usage = `usage: tome [book.epub | directory]

  With no argument, tome lists recently read books and every EPUB under
  your home directory; with a directory, only books under it.

  j/k ↓/↑      scroll           space/b    page down/up
  g/G          start/end        n/p        next/prev chapter
  t            toggle contents  tab        focus contents (enter jumps)
  < / >        contents narrower/wider (or drag its border)
  i            view image on screen (or click it)
  m  ?         menu, keybinds
  q            save position, back to the book list (ctrl+c quits)

  TOME_IMAGES=inline|modal|off  override image support detection

  tome vocab [-model sonnet] [-chapter N] [book.epub | directory]
               vocabulary cards for reading the printed book: mark what
               you don't understand in one chapter, then Claude Code
               makes a card of hard words and phrases for every chapter

  -v, --version  print version`

func main() {
	args := os.Args[1:]
	if len(args) == 1 && (args[0] == "-v" || args[0] == "--version") {
		fmt.Println("tome", buildVersion())
		return
	}
	if len(args) > 0 && args[0] == "vocab" {
		if err := vocabCmd(args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, "tome vocab:", err)
			os.Exit(1)
		}
		return
	}
	if len(args) > 1 || len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err := run(args); err != nil {
		fmt.Fprintln(os.Stderr, "tome:", err)
		os.Exit(1)
	}
}

// buildVersion prefers the release version, then the module version
// recorded by `go install ...@vX`, then "dev".
func buildVersion() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}

type app struct {
	web      *web.Server // started on the first "open in browser", shared by every book
	stateDir string
	caps     kitty.Caps
	images   string // TOME_IMAGES
}

func run(args []string) error {
	dir, err := state.Dir()
	if err != nil {
		return err
	}
	a := &app{web: web.New(), stateDir: dir, images: os.Getenv("TOME_IMAGES")}
	a.web.SetStateFile(filepath.Join(dir, "web.json")) // a phone's address stays the same
	defer a.web.Close()
	// also asks for the terminal's colors, which the browser view follows
	a.caps = kitty.Probe(time.Second)
	a.web.SetTheme(web.Theme{FG: a.caps.Colors.FG, BG: a.caps.Colors.BG, Palette: a.caps.Colors.Palette})

	home, _ := os.UserHomeDir()
	root := home
	if len(args) == 1 {
		fi, err := os.Stat(args[0])
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			_, err := a.read(args[0], false)
			return err
		}
		if root, err = filepath.Abs(args[0]); err != nil {
			return err
		}
	}
	if root == "" {
		return fmt.Errorf("no home directory; pass a book or a directory")
	}

	lib := library.Scan(root)
	notice := ""
	for {
		p := ui.NewPicker(lib, state.Recent(dir), root, home, notice, state.LoadPrefs(dir).ReadHeight)
		p.SetGarden(state.Reading(dir, ""), state.LoadPrefs(dir).Goal(), a.setGoal)
		p.SetCards(hasCards(dir))
		if _, err := tea.NewProgram(p, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run(); err != nil {
			return err
		}
		if p.Chosen == "" {
			return nil
		}
		notice = ""
		quitAll, err := a.read(p.Chosen, true)
		if err != nil {
			notice = "couldn't open " + filepath.Base(p.Chosen) + ": " + err.Error()
		}
		if quitAll {
			return nil
		}
	}
}

// setGoal saves the garden's daily goal in minutes.
func (a *app) setGoal(minutes int) {
	pr := state.LoadPrefs(a.stateDir)
	pr.DailyMinutes = minutes
	state.SavePrefs(a.stateDir, pr)
}

// read opens one book until the user closes it; quitAll reports ctrl+c.
// fromList means q returns to the book picker.
func (a *app) read(file string, fromList bool) (quitAll bool, err error) {
	book, err := epub.Open(file)
	if err != nil {
		return false, err
	}
	key, err := state.Key(file)
	if err != nil {
		return false, err
	}
	abs, _ := filepath.Abs(file)
	opened := time.Now().Unix()
	// sidebar width and visibility are app-wide, not per book
	pos := state.Load(a.stateDir, key)
	prefs := state.LoadPrefs(a.stateDir)
	pos.HideTOC, pos.TOCWidth, pos.ReadHeight = prefs.HideTOC, prefs.TOCWidth, prefs.ReadHeight
	hinted := prefs.Hinted
	var saveErr error
	m := ui.New(book, pos, func(p state.Position) {
		if p.ReadingOnly {
			if err := state.AddReading(a.stateDir, key, p.ReadingAdd); err != nil {
				saveErr = err
			}
			return
		}
		pr := state.LoadPrefs(a.stateDir)
		pr.HideTOC, pr.TOCWidth, pr.ReadHeight, pr.Hinted = p.HideTOC, p.TOCWidth, p.ReadHeight, true
		if err := state.SavePrefs(a.stateDir, pr); err != nil {
			saveErr = err
		}
		p.HideTOC, p.TOCWidth, p.ReadHeight = false, 0, 0
		p.Path, p.Title, p.Author, p.Opened = abs, book.Title, book.Author, opened
		// add the new time to what the file holds now: another window may
		// have saved its own meanwhile
		p.Reading = state.MergeReading(state.Load(a.stateDir, key).Reading, p.ReadingAdd)
		if err := state.Save(a.stateDir, key, p); err != nil {
			saveErr = err
		}
	})
	m.SetBookList(fromList)
	// Word Wise: the book's vocabulary cards, made as the reader goes
	vctx, stopVocab := context.WithCancel(context.Background())
	defer stopVocab()
	words, _ := vocab.Open(vctx, a.stateDir, key, book, vocab.Claude(vocab.Model()))
	// on by itself for a book that has cards, until the reader says otherwise
	wwOn := words != nil && words.HasCards()
	if prefs.WordWise != nil {
		wwOn = *prefs.WordWise
	}
	m.SetWordWise(words, ui.WWPrefs{On: wwOn, Level: prefs.WordWiseLvl, Margin: prefs.WordWiseNote}, func(p ui.WWPrefs) {
		pr := state.LoadPrefs(a.stateDir)
		pr.WordWise, pr.WordWiseLvl, pr.WordWiseNote = &p.On, p.Level, p.Margin
		state.SavePrefs(a.stateDir, pr)
	})
	m.SetGarden(state.Reading(a.stateDir, key), prefs.Goal(), a.setGoal)
	m.SetWebGarden(func(books map[string]map[string]int, goal int, today string) {
		a.web.SetGarden(web.Garden{Books: books, Goal: goal, Today: today})
	})
	a.web.SetReadHeight(prefs.ReadHeight)
	m.SetWebSync(a.web.Position)
	m.SetWebBookmarks(a.web.SetBookmarks) // bookmarks are shared with the browser view
	a.web.Warm(book)                      // the first "open in browser" shouldn't wait for the server
	m.SetWeb(func(chapter, block int) (bool, error) {
		url, err := a.web.Open(book)
		if err != nil {
			return false, err
		}
		url = fmt.Sprintf("%s#p%d-%d", url, chapter, block) // opens at this paragraph
		clipboard.Write(url)                                // a fallback when the browser doesn't come to the front
		if a.web.Connected() {
			// a tab already follows tome; don't open another one
			a.web.Position(chapter, block)
			return true, nil
		}
		return false, web.OpenBrowser(url)
	})
	if !hinted { // first run: say where the keys are
		m.ShowHint()
		prefs.Hinted = true
		state.SavePrefs(a.stateDir, prefs)
	}
	m.SetPhone(func() (string, string, error) {
		url, _, err := a.web.Phone()
		return url, web.QRText(url), err
	})
	m.SetClipboard(clipboard.Write)
	switch a.images {
	case "off":
	case "inline", "modal":
		m.EnableImages(os.Stdout, a.images == "inline", a.caps.CellW, a.caps.CellH)
	default:
		if a.caps.Graphics {
			m.EnableImages(os.Stdout, true, a.caps.CellW, a.caps.CellH)
		}
	}
	prog := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithReportFocus())
	// the browser view underlines the same words, and ticks and adds there
	var wwMu sync.Mutex
	webWW := m.WordWise()
	pushVocab := func() {
		wwMu.Lock()
		p := webWW
		wwMu.Unlock()
		a.web.SetVocab(words.WebJSON(p.On, p.Level, p.Margin))
	}
	m.SetWebVocab(func(p ui.WWPrefs) {
		wwMu.Lock()
		webWW = p
		wwMu.Unlock()
		pushVocab()
	})
	pushVocab()
	if words != nil {
		words.OnChange = func(spine int) {
			prog.Send(ui.VocabChanged{Spine: spine})
			pushVocab()
		}
		words.OnProfile = func() {
			prog.Send(ui.VocabProfile{})
			pushVocab()
		}
		// the vocabulary page (marking, level, paper cards), served by this
		// tome for this book while it is open
		var pageMu sync.Mutex // opened from commands, which run concurrently
		var page *vocab.App
		var pageURL string
		m.SetVocabPage(func(spine int, calibrate bool) error {
			pageMu.Lock()
			defer pageMu.Unlock()
			if page == nil {
				p, err := vocab.Attach(words, -1)
				if err != nil {
					return err
				}
				if pageURL, err = p.Serve(); err != nil {
					return err
				}
				page = p
			}
			if calibrate {
				page.Calibrate()
			}
			return web.OpenBrowser(pageURL)
		})
		a.web.SetOnVocabPage(func() { prog.Send(ui.WebVocabPage{}) })
	}
	a.web.SetOnWordWise(func(on bool, level int, margin bool) {
		prog.Send(ui.WebWordWise{On: on, Level: level, Margin: margin})
	})
	a.web.SetOnKnown(func(spine int, text string) {
		if words != nil {
			words.SetKnown(words.Pos(spine), text, true)
		}
	})
	a.web.SetOnRemove(func(spine int, text string) bool {
		return words != nil && words.Remove(words.Pos(spine), text)
	})
	a.web.SetOnAdd(func(spine int, text string) (string, error) {
		if words == nil {
			return "", fmt.Errorf("this book has no chapters to card")
		}
		res, err := words.Add(words.Pos(spine), []string{text})
		if err != nil {
			return "", err
		}
		return res.Message(), nil
	})
	// the browser's scrolling moves the book here too
	a.web.SetOnPosition(func(chapter, block int) { prog.Send(ui.WebPos{Chapter: chapter, Block: block}) })
	a.web.SetOnBookmark(func(chapter, block int) { prog.Send(ui.WebBookmark{Chapter: chapter, Block: block}) })
	a.web.SetOnGoal(func(minutes int) { prog.Send(ui.WebGoal{Minutes: minutes}) })
	a.web.SetOnActive(func() { prog.Send(ui.WebActive{}) })
	_, err = prog.Run()
	a.web.SetOnPosition(nil)
	a.web.SetOnBookmark(nil)
	a.web.SetOnGoal(nil)
	a.web.SetOnActive(nil)
	a.web.SetOnWordWise(nil)
	a.web.SetOnKnown(nil)
	a.web.SetOnAdd(nil)
	a.web.SetOnRemove(nil)
	a.web.SetOnVocabPage(nil)
	os.Stdout.Write(m.CleanupGraphics())
	if err != nil {
		return true, err
	}
	if saveErr != nil {
		return true, fmt.Errorf("saving position: %w", saveErr)
	}
	return m.QuitAll(), nil
}

// hasCards tells the book picker which books have vocabulary cards.
func hasCards(stateDir string) func(path string) bool {
	return func(path string) bool {
		key, err := state.Key(path)
		return err == nil && vocab.HasCards(stateDir, key)
	}
}
