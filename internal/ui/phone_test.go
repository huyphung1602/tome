package ui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/huyphung1602/tome/internal/state"
)

func TestReadOnPhone(t *testing.T) {
	m := New(testBook(), state.Position{}, nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 36})
	entry := func() int {
		for i, e := range m.menuEntries() {
			if e.label == "read on phone" {
				return i
			}
		}
		return -1
	}
	if entry() >= 0 {
		t.Fatal("menu offers the phone without a server")
	}
	calls := 0
	m.SetPhone(func() (string, string, error) {
		calls++
		return "http://192.168.1.9:4321/tok/", "▀▄QR▄▀\n▄▀QR▀▄", nil
	})
	i := entry()
	if i < 0 {
		t.Fatalf("no menu entry: %+v", m.menuEntries())
	}
	m.Update(m.activateMenu(i)())
	if m.overlay != overlayPhone || calls != 1 {
		t.Fatalf("overlay %d, %d calls", m.overlay, calls)
	}
	v := plain(m.View())
	for _, want := range []string{"▀▄QR▄▀", "http://192.168.1.9:4321/tok/", "same Wi-Fi"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q in:\n%s", want, v)
		}
	}
	keys(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.overlay != overlayNone {
		t.Error("esc did not close it")
	}
	// no network: it says so
	m.SetPhone(func() (string, string, error) { return "", "", errors.New("this computer isn't on a network") })
	m.Update(m.activateMenu(entry())())
	if m.overlay != overlayNone || !strings.Contains(m.notice, "isn't on a network") {
		t.Errorf("overlay %d, notice %q", m.overlay, m.notice)
	}
}
