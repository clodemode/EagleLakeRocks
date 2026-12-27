package main

// features/site_protection.feature, one test per scenario. Standard library only.

import (
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func (s *site) signIn(from, password string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/login", strings.NewReader(url.Values{"password": {password}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Fly-Client-IP", from)
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return w
}

func (s *site) guess(n int, from func(i int) string) {
	s.t.Helper()
	for i := range n {
		s.wantCode("a wrong password", s.signIn(from(i), "wrong"), 401)
	}
}

func always(ip string) func(int) string { return func(int) string { return ip } }

func TestTenWrongPasswordsCloseSignInToThatAddressForFifteenMinutes(t *testing.T) {
	s := newSite(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s.app.auth.tries.now = func() time.Time { return now }
	s.guess(10, always("192.0.2.1"))
	w := s.signIn("192.0.2.1", testPassword)
	s.wantCode("the right password after ten wrong ones", w, 429)
	if got := w.Header().Get("Retry-After"); got != "900" {
		t.Errorf("Retry-After is %q, want 900", got)
	}
	if !strings.Contains(w.Body.String(), "15 minutes") {
		t.Error("the page does not say when to try again")
	}
	s.wantCode("another address", s.signIn("192.0.2.2", testPassword), 302)
	now = now.Add(15*time.Minute - time.Second)
	s.wantCode("a second too early", s.signIn("192.0.2.1", testPassword), 429)
	now = now.Add(time.Second)
	s.wantCode("fifteen minutes later", s.signIn("192.0.2.1", testPassword), 302)
}

func TestGuessesSentAtTheSameMomentAreAllCounted(t *testing.T) {
	s := newSite(t)
	var mu sync.Mutex
	var wg sync.WaitGroup
	codes := map[int]int{}
	for range 50 {
		wg.Go(func() {
			c := s.signIn("192.0.2.1", "wrong").Code
			mu.Lock()
			defer mu.Unlock()
			codes[c]++
		})
	}
	wg.Wait()
	if codes[401] != 10 || codes[429] != 40 {
		t.Errorf("answers %v, want 10 of 401 and 40 of 429", codes)
	}
}

func TestOneHomeNetworkCountsAsOneAddress(t *testing.T) {
	s := newSite(t)
	s.guess(10, func(i int) string { return "2001:db8:0:1::" + strconv.Itoa(i+1) })
	s.wantCode("the same network", s.signIn("2001:db8:0:1:ffff::1", testPassword), 429)
	s.wantCode("another network", s.signIn("2001:db8:0:2::1", testPassword), 302)
}

func TestSigningInClearsTheCount(t *testing.T) {
	s := newSite(t)
	for range 2 {
		s.guess(9, always("192.0.2.1"))
		s.wantCode("the right password", s.signIn("192.0.2.1", testPassword), 302)
	}
}

func TestEveryAnswerCarriesTheSecurityHeadersAndNoPageNeedsAnInlineScript(t *testing.T) {
	s := signedIn(t)
	inline := regexp.MustCompile(`(?i)<script(?:\s+type="application/json"[^>]*)?>|<[^>]*\son[a-z]+\s*=`)
	for path, code := range map[string]int{
		"/": 200, "/login": 200, "/eagle/": 200, rockPath("eagle", s.rock.ID, ""): 200,
		"/api/eagle/rocks.geojson": 200, "/api/eagle/rocks.csv": 200,
		"/static/js/map.js": 200, "/healthz": 200, "/nothing-here": 404,
	} {
		w := s.do("GET", path, "", "")
		s.wantCode(path, w, code)
		for name, want := range map[string]string{
			"Content-Security-Policy": "script-src 'self';", "X-Content-Type-Options": "nosniff",
			"X-Frame-Options": "DENY", "Referrer-Policy": "strict-origin-when-cross-origin",
			"Strict-Transport-Security": "max-age=",
		} {
			if got := w.Header().Get(name); !strings.Contains(got, want) {
				t.Errorf("%s: %s is %q, want it to hold %q", path, name, got, want)
			}
		}
		if strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			for _, tag := range inline.FindAllString(w.Body.String(), -1) {
				if !strings.Contains(tag, "application/json") {
					t.Errorf("%s holds %q", path, tag)
				}
			}
		}
	}
}

func TestTheServerGivesUpRootAndStillSavesToAVolumeThatRootOwns(t *testing.T) {
	if dir := os.Getenv("ELR_TEST_ROOT_DIR"); dir != "" { // the child process
		if err := giveUpRoot(dir); err != nil {
			t.Fatal(err)
		}
		if groups, err := os.Getgroups(); os.Getuid() == 0 || os.Getgid() == 0 || err != nil || len(groups) > 0 {
			t.Fatalf("uid %d, gid %d, groups %v, %v", os.Getuid(), os.Getgid(), groups, err)
		}
		store, err := OpenStore(filepath.Join(dir, "rocks.sqlite3"))
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		rock := Rock{LakeID: 1, MarkerID: "T1", Status: "marked"}
		if err := store.CreateRock(&rock); err != nil {
			t.Fatal(err)
		}
		if got, err := store.Rock(rock.ID); err != nil || got.MarkerID != "T1" {
			t.Fatalf("read back %+v, %v", got, err)
		}
		return
	}
	if os.Getuid() != 0 {
		t.Skip("needs root: run the tests in the golang image")
	}
	dir, err := os.MkdirTemp("", "elr") // t.TempDir sits in a folder only root can enter
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	store, err := OpenStore(filepath.Join(dir, "rocks.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO lake (id,name,slug) VALUES (1,'eagle','eagle')`); err != nil {
		t.Fatal(err)
	}
	store.Close()
	c := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
	c.Env = append(os.Environ(), "ELR_TEST_ROOT_DIR="+dir)
	if out, err := c.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- PASS") {
		t.Errorf("%v\n%s", err, out)
	}
}
