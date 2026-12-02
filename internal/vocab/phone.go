package vocab

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"sort"
	"strings"

	"rsc.io/qr"
)

// The cards are also served to the local network, so a phone on the same
// Wi-Fi can open them in its browser: iPhones only preview an HTML file
// sent to them, without running its script. The address keeps the same
// port and token between runs, so the phone can bookmark it.

type serverConf struct {
	Token string `json:"token"`
	Port  int    `json:"port"`
}

// Serve listens on every interface, behind a random token kept in the
// state folder, and returns the page's address on this machine.
func (a *App) Serve() (string, error) {
	path := filepath.Join(a.dir, "server.json")
	var conf serverConf
	readJSON(path, &conf)
	if len(conf.Token) < 24 {
		tok := make([]byte, 12)
		rand.Read(tok)
		conf.Token = hex.EncodeToString(tok)
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", conf.Port))
	if err != nil && conf.Port != 0 {
		ln, err = net.Listen("tcp", ":0") // the saved port is taken
	}
	if err != nil {
		return "", err
	}
	conf.Port = ln.Addr().(*net.TCPAddr).Port
	writeJSON(path, conf)
	srv := &http.Server{Handler: http.StripPrefix("/"+conf.Token, a)}
	go srv.Serve(ln)
	go func() { <-a.ctx.Done(); srv.Close() }()
	if ip := lanIP(); ip != "" {
		a.mu.Lock()
		a.phone = fmt.Sprintf("http://%s:%d/%s/cards", ip, conf.Port, conf.Token)
		a.mu.Unlock()
	}
	return fmt.Sprintf("http://127.0.0.1:%d/%s/", conf.Port, conf.Token), nil
}

// Phone is the cards' address for a phone on the same network, empty
// when this machine has no network address.
func (a *App) Phone() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.phone
}

// lanIP is this machine's private IPv4 address, preferring Wi-Fi.
func lanIP() string {
	ifs, _ := net.Interfaces()
	sort.SliceStable(ifs, func(i, j int) bool { return ifs[i].Name == "en0" && ifs[j].Name != "en0" })
	for _, it := range ifs {
		if it.Flags&net.FlagUp == 0 || it.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := it.Addrs()
		for _, ad := range addrs {
			if n, ok := ad.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
				return n.IP.String()
			}
		}
	}
	return ""
}

// QRText draws a QR code for the terminal with half blocks, two modules
// per character, dark on light so phones read it on any theme.
func QRText(s string) string {
	c, err := qr.Encode(s, qr.L)
	if err != nil {
		return ""
	}
	dark := func(x, y int) bool { return x >= 0 && y >= 0 && x < c.Size && y < c.Size && c.Black(x, y) }
	var b strings.Builder
	for y := -2; y < c.Size+2; y += 2 {
		b.WriteString("  \x1b[30;47m")
		for x := -2; x < c.Size+2; x++ {
			switch top, bot := dark(x, y), dark(x, y+1); {
			case top && bot:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bot:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString("\x1b[0m\n")
	}
	return b.String()
}

// qrSVG draws a QR code for the page.
func qrSVG(s string) string {
	c, err := qr.Encode(s, qr.L)
	if err != nil {
		return ""
	}
	n := c.Size + 8
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, n, n, n, n)
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if c.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+4, y+4)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}

// Feedback is what the reader ticked on the cards: the items they
// already knew, by chapter position.
type Feedback struct {
	Known map[string][]string `json:"known"`
}
