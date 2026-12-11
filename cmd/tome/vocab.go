package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/huyphung1602/tome/internal/epub"
	"github.com/huyphung1602/tome/internal/library"
	"github.com/huyphung1602/tome/internal/state"
	"github.com/huyphung1602/tome/internal/ui"
	"github.com/huyphung1602/tome/internal/vocab"
	"github.com/huyphung1602/tome/internal/web"
)

// vocabCmd runs `tome vocab`: a page in the browser to mark a chapter,
// see the profile Claude made from it, and get every chapter's card.
func vocabCmd(args []string) error {
	fs := flag.NewFlagSet("vocab", flag.ContinueOnError)
	model := fs.String("model", vocab.Model(), "model for the cards (TOME_MODEL sets the default)")
	chapter := fs.Int("chapter", 0, "chapter to read and mark, counting from 1 (default: the first long one)")
	noOpen := fs.Bool("no-open", false, "print the address instead of opening the browser")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: tome vocab [-model sonnet] [-chapter N] [-no-open] [book.epub | directory]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err == flag.ErrHelp {
		return nil
	} else if err != nil {
		os.Exit(2)
	}
	if fs.NArg() > 1 {
		fs.Usage()
		os.Exit(2)
	}
	dir, err := state.Dir()
	if err != nil {
		return err
	}
	file, err := pickBook(fs.Arg(0), dir)
	if err != nil || file == "" {
		return err
	}
	book, err := epub.Open(file)
	if err != nil {
		return err
	}
	key, err := state.Key(file)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	app, err := vocab.New(ctx, dir, key, book, *chapter-1, vocab.Claude(*model))
	if err != nil {
		return err
	}
	app.Log = func(format string, a ...any) { fmt.Printf("  "+format+"\n", a...) }
	url, err := app.Serve()
	if err != nil {
		return err
	}
	fmt.Printf("tome vocab · %s\n  %s\n", book.Title, url)
	if phone := app.Phone(); phone != "" {
		fmt.Printf("\n  cards on a phone on this Wi-Fi:\n  %s\n\n%s\n", phone, web.QRText(phone))
	}
	fmt.Println("  ctrl+c to stop")
	if !*noOpen {
		if err := web.OpenBrowser(url); err != nil {
			fmt.Println("  couldn't open the browser:", err)
		}
	}
	<-ctx.Done()
	fmt.Println()
	return nil
}

// pickBook returns arg if it is a book, or lets the reader pick one from
// the directory it names (home if empty), like plain `tome` does. An
// empty path means they left without picking.
func pickBook(arg, stateDir string) (string, error) {
	home, _ := os.UserHomeDir()
	root := home
	if arg != "" {
		fi, err := os.Stat(arg)
		if err != nil {
			return "", err
		}
		if !fi.IsDir() {
			return arg, nil
		}
		if root, err = filepath.Abs(arg); err != nil {
			return "", err
		}
	}
	if root == "" {
		return "", fmt.Errorf("no home directory; pass a book or a directory")
	}
	p := ui.NewPicker(library.Scan(root), state.Recent(stateDir), root, home,
		"pick a book to make vocabulary cards for", state.LoadPrefs(stateDir).ReadHeight)
	p.SetCards(hasCards(stateDir))
	if _, err := tea.NewProgram(p, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run(); err != nil {
		return "", err
	}
	return p.Chosen, nil
}
