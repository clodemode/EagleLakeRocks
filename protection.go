package main

import (
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// --- sign-in limit -------------------------------------------------------

const (
	maxTries  = 10
	tryWindow = 15 * time.Minute
)

// tryLimit counts wrong passwords per network, in memory. The zero value works.
type tryLimit struct {
	mu   sync.Mutex
	seen map[netip.Prefix]tries
	now  func() time.Time // tests set it; nil = time.Now
}

type tries struct {
	n     int
	until time.Time
}

// take spends one try before the password is checked, so guesses sent at the
// same moment all count. When none is left it says how long to wait.
func (l *tryLimit) take(from netip.Prefix) (wait time.Duration, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now
	if l.now != nil {
		now = l.now
	}
	// Round(0) drops the monotonic clock, which stands still while Fly has the
	// machine suspended.
	t := now().Round(0)
	if l.seen == nil {
		l.seen = map[netip.Prefix]tries{}
	}
	if len(l.seen) >= 10000 { // keep a flood of addresses from filling memory
		for k, v := range l.seen {
			if !t.Before(v.until) {
				delete(l.seen, k)
			}
		}
	}
	e := l.seen[from]
	if !t.Before(e.until) {
		e = tries{until: t.Add(tryWindow)}
	}
	if e.n >= maxTries {
		return e.until.Sub(t), false
	}
	e.n++
	l.seen[from] = e
	return 0, true
}

func (l *tryLimit) clear(from netip.Prefix) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.seen, from)
}

// clientNet is the visitor's IPv4 address, or the /64 network an IPv6 visitor
// has to itself. Fly's proxy sets Fly-Client-IP and overwrites a sent one.
func clientNet(r *http.Request) netip.Prefix {
	s := r.Header.Get("Fly-Client-IP")
	if s == "" {
		s, _, _ = net.SplitHostPort(r.RemoteAddr)
	}
	ip, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{} // unknown visitors share one count
	}
	ip = ip.Unmap().WithZone("")
	bits := 32
	if ip.Is6() {
		bits = 64
	}
	p, _ := ip.Prefix(bits)
	return p
}

// --- security headers ----------------------------------------------------

// The two outside hosts serve the map tiles. Leaflet's blank image is a data:
// URL. OpenStreetMap refuses tiles without a Referer, so the origin is sent.
const contentPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; " +
	"img-src 'self' data: https://*.tile.openstreetmap.org https://server.arcgisonline.com; " +
	"form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range map[string]string{
			"Content-Security-Policy":   contentPolicy,
			"X-Content-Type-Options":    "nosniff",
			"X-Frame-Options":           "DENY",
			"Referrer-Policy":           "strict-origin-when-cross-origin",
			"Strict-Transport-Security": "max-age=31536000",
		} {
			w.Header().Set(k, v)
		}
		h.ServeHTTP(w, r)
	})
}

// --- giving up root ------------------------------------------------------

const runAs = 65532 // "nonroot", by convention

// giveUpRoot hands the data directory to an ordinary user and becomes that
// user. The container has to start as root because the volume, and any file
// `fly ssh sftp` puts on it, belongs to root. Does nothing when not root.
func giveUpRoot(dataDir string) error {
	if os.Getuid() != 0 {
		return nil
	}
	if err := os.Chown(dataDir, runAs, runAs); err != nil {
		return err
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Type()&fs.ModeType != 0 {
			continue // not lost+found, and never through a link
		}
		if err := os.Lchown(filepath.Join(dataDir, e.Name()), runAs, runAs); err != nil {
			return err
		}
	}
	if err := syscall.Setgroups(nil); err != nil {
		return fmt.Errorf("setgroups: %w", err)
	}
	if err := syscall.Setgid(runAs); err != nil {
		return fmt.Errorf("setgid: %w", err)
	}
	if err := syscall.Setuid(runAs); err != nil {
		return fmt.Errorf("setuid: %w", err)
	}
	return nil
}
