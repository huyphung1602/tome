package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Reading on a phone: the browser view, served to the local network, opens
// on a phone that scans the QR code shown here.

// SetPhone lets the reader read on a phone: fn serves the book to the
// local network and returns its address and a QR code of it, as text.
func (m *Model) SetPhone(fn func() (url, qr string, err error)) { m.phoneFn = fn }

type phoneMsg struct {
	url, qr string
	err     error
}

func (m *Model) openPhone() tea.Cmd {
	fn := m.phoneFn
	return func() tea.Msg {
		url, qr, err := fn()
		return phoneMsg{url, qr, err}
	}
}

func (m *Model) phoneOpened(msg phoneMsg) tea.Cmd {
	if msg.err != nil {
		return m.flash("can't read on a phone: " + msg.err.Error())
	}
	m.phoneURL, m.phoneQR, m.overlay = msg.url, msg.qr, overlayPhone
	return nil
}

// drawPhone shows the QR code in the middle of the screen, the address
// under it.
func (m *Model) drawPhone(rows []string) {
	qr := strings.Split(strings.TrimRight(m.phoneQR, "\n"), "\n")
	lines := []string{bold.Render("read on your phone"), ""}
	if len(qr)+10 <= m.h {
		lines = append(lines, qr...)
		lines = append(lines, "")
	}
	lines = append(lines,
		"scan with the camera, on the same Wi-Fi,",
		"or open "+m.phoneURL,
		"",
		faint.Render("it follows tome: same page, bookmarks and word wise"),
		faint.Render("tome must stay open on this computer · any key closes"))
	innerW := 0
	for _, l := range lines {
		innerW = max(innerW, ansi.StringWidth(l))
	}
	innerW = min(innerW, m.w-4)
	b := box(lines, innerW, -1)
	w := ansi.StringWidth(b[0])
	x, y := max(0, (m.w-w)/2), max(0, (m.h-len(b))/2)
	place(rows, b, x, y)
	m.hit = rect{x, y, w, len(b)}
}
