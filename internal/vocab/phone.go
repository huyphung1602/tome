package vocab

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"path/filepath"

	"github.com/huyphung1602/tome/internal/web"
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
	if ip := web.LANIP(); ip != "" {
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

// Feedback is what the reader ticked on the cards: the items they
// already knew, by chapter position.
type Feedback struct {
	Known map[string][]string `json:"known"`
}
