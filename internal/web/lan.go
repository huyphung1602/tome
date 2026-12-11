package web

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"rsc.io/qr"
)

// The local network: a phone on the same Wi-Fi reads the book, or the
// vocabulary cards, by scanning a QR code.

// serverConf is what stays between runs: the token, and the port phones
// connect to, so a phone can bookmark the address.
type serverConf struct {
	Token string `json:"token"`
	Port  int    `json:"port"`
}

// SetStateFile keeps the server's token and phone port in path. Call it
// before the server starts.
func (s *Server) SetStateFile(path string) { s.mu.Lock(); s.conf = path; s.mu.Unlock() }

func (s *Server) loadConf() serverConf {
	var c serverConf
	if s.conf != "" {
		if data, err := os.ReadFile(s.conf); err == nil {
			json.Unmarshal(data, &c)
		}
	}
	if len(c.Token) < 32 {
		c.Token = ""
	}
	return c
}

func (s *Server) saveConf(c serverConf) {
	if s.conf == "" {
		return
	}
	data, _ := json.Marshal(c)
	os.MkdirAll(filepath.Dir(s.conf), 0o755)
	tmp := s.conf + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		os.Rename(tmp, s.conf)
	}
}

// lanIP finds the address phones reach; tests replace it.
var lanIP = LANIP

// Phone serves the reader to the local network as well, starting on first
// use, and returns its address there and the port. The server must be
// open (Open or Warm).
func (s *Server) Phone() (url string, port int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.srv == nil {
		return "", 0, fmt.Errorf("nothing is being read")
	}
	ip := lanIP()
	if ip == "" {
		return "", 0, fmt.Errorf("this computer isn't on a network")
	}
	if s.lan == nil {
		c := s.loadConf()
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", c.Port))
		if err != nil && c.Port != 0 {
			ln, err = net.Listen("tcp", ":0") // the saved port is taken
		}
		if err != nil {
			return "", 0, err
		}
		c.Token, c.Port = s.token, ln.Addr().(*net.TCPAddr).Port
		s.saveConf(c)
		s.lan = ln
		go s.srv.Serve(ln) // the same handler, the same token
	}
	port = s.lan.Addr().(*net.TCPAddr).Port
	return fmt.Sprintf("http://%s:%d/%s/", ip, port, s.token), port, nil
}

// LANIP is this machine's private IPv4 address, preferring Wi-Fi.
func LANIP() string {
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

// QRSVG draws a QR code for the page.
func QRSVG(s string) string {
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
