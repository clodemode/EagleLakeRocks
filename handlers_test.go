package main

// features/rock_writes.feature, one test per scenario. Standard library only.

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

const testPassword = "only-for-this-test"

type site struct {
	t       *testing.T
	app     *App
	handler http.Handler
	cookie  *http.Cookie // nil = no session
	rock    Rock         // on lake "eagle"
	second  Rock         // on lake "eagle"
}

func ptr[T any](v T) *T { return &v }

func newSite(t *testing.T) *site {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "rocks.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	for _, slug := range []string{"eagle", "other"} {
		if _, err := store.db.Exec(`INSERT INTO lake (name,slug) VALUES (?,?)`, slug, slug); err != nil {
			t.Fatal(err)
		}
	}
	lake, err := store.LakeBySlug("eagle")
	if err != nil {
		t.Fatal(err)
	}
	s := &site{t: t,
		rock: Rock{LakeID: lake.ID, MarkerID: "T1", Nickname: "first", Status: "marked",
			Latitude: ptr(1.5), Longitude: ptr(2.5), Source: "test"},
		second: Rock{LakeID: lake.ID, MarkerID: "T2", Nickname: "second", Status: "candidate",
			Latitude: ptr(3.5), Longitude: ptr(4.5), Source: "test"}}
	for _, r := range []*Rock{&s.rock, &s.second} {
		if err := store.CreateRock(r); err != nil {
			t.Fatal(err)
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	s.app = &App{store: store,
		auth: &Auth{passwordHash: hash, signingKey: []byte("test key"), enabled: true},
		tmpl: template.Must(template.New("").Funcs(tmplFuncs).ParseFS(templateFS, "templates/*.html"))}
	s.handler = s.app.routes()
	return s
}

func signedIn(t *testing.T) *site {
	s := newSite(t)
	w := httptest.NewRecorder()
	s.app.auth.Issue(w, false)
	s.cookie = w.Result().Cookies()[0]
	return s
}

func (s *site) do(method, path, contentType, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	if s.cookie != nil {
		r.AddCookie(s.cookie)
	}
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return w
}

func (s *site) form(path string, v url.Values) *httptest.ResponseRecorder {
	return s.do("POST", path, "application/x-www-form-urlencoded", v.Encode())
}

func (s *site) move(path, body string) *httptest.ResponseRecorder {
	return s.do("POST", path, "application/json", body)
}

func (s *site) wantCode(what string, w *httptest.ResponseRecorder, code int) {
	s.t.Helper()
	if w.Code != code {
		s.t.Errorf("%s answered %d, want %d: %s", what, w.Code, code, strings.TrimSpace(w.Body.String()))
	}
}

func (s *site) wantRock(want Rock) {
	s.t.Helper()
	got, err := s.app.store.Rock(want.ID)
	if err != nil {
		s.t.Errorf("rock %s: %v", want.MarkerID, err)
		return
	}
	if !reflect.DeepEqual(*got, want) {
		s.t.Errorf("rock %s is\n%+v, want\n%+v", want.MarkerID, *got, want)
	}
}

func (s *site) wantUnchanged() {
	s.t.Helper()
	s.wantRock(s.rock)
	s.wantRock(s.second)
	if n := s.app.store.count(); n != 2 {
		s.t.Errorf("%d rocks, want 2", n)
	}
}

func rockPath(lake string, id int64, action string) string {
	return "/" + lake + "/rock/" + strconv.FormatInt(id, 10) + "/" + action
}

var validForm = url.Values{"marker_id": {"T9"}, "nickname": {"changed"}}

const validMove = `{"latitude":10.25,"longitude":20.25}`

func TestAVisitorCannotCreateUpdateMoveOrDelete(t *testing.T) {
	s := newSite(t)
	s.wantCode("create", s.form("/eagle/rock/", validForm), 401)
	s.wantCode("update", s.form(rockPath("eagle", s.rock.ID, "update"), validForm), 401)
	s.wantCode("move", s.move(rockPath("eagle", s.rock.ID, "move"), validMove), 401)
	s.wantCode("delete", s.form(rockPath("eagle", s.rock.ID, "delete"), nil), 401)
	s.wantUnchanged()
}

func TestUpdatingARockSavesEveryFieldOnTheForm(t *testing.T) {
	s := signedIn(t)
	exports := []string{"/api/eagle/rocks.geojson", "/api/eagle/rocks.csv"}
	for _, path := range exports {
		if !strings.Contains(s.do("GET", path, "", "").Body.String(), "T1") {
			t.Fatalf("%s does not list the rock before it is hidden", path)
		}
	}
	s.wantCode("update", s.form(rockPath("eagle", s.rock.ID, "update"), url.Values{
		"marker_id": {"T1b"}, "nickname": {"renamed"}, "local_name": {"local"},
		"latitude": {"11.5"}, "longitude": {"12.5"}, "size_m": {"4"}, "depth_ft": {"2.5"},
		"status": {"missing"}, "dedication": {"made-up text"}, "verified": {"on"}, "hidden": {"on"},
	}), 302)
	s.wantRock(Rock{ID: s.rock.ID, LakeID: s.rock.LakeID, MarkerID: "T1b", Nickname: "renamed",
		LocalName: "local", Latitude: ptr(11.5), Longitude: ptr(12.5), SizeM: ptr(4), DepthFt: ptr(2.5),
		Status: "missing", Verified: true, Hidden: true, Dedication: "made-up text", Source: "test"})
	s.wantRock(s.second)
	for _, path := range exports {
		body := s.do("GET", path, "", "").Body.String()
		if strings.Contains(body, "T1b") || !strings.Contains(body, "T2") {
			t.Errorf("%s should list T2 and not the hidden T1b: %s", path, body)
		}
	}
}

func TestDeletingARockRemovesOnlyThatRock(t *testing.T) {
	s := signedIn(t)
	s.wantCode("delete", s.form(rockPath("eagle", s.rock.ID, "delete"), nil), 302)
	if _, err := s.app.store.Rock(s.rock.ID); err == nil {
		t.Error("the deleted rock is still there")
	}
	s.wantRock(s.second)
}

func TestChangingARockThroughAnotherLakesAddressIsA404(t *testing.T) {
	s := signedIn(t)
	s.wantCode("update", s.form(rockPath("other", s.rock.ID, "update"), validForm), 404)
	s.wantCode("move", s.move(rockPath("other", s.rock.ID, "move"), validMove), 404)
	s.wantCode("delete", s.form(rockPath("other", s.rock.ID, "delete"), nil), 404)
	s.wantUnchanged()
}

func TestChangingARockThatDoesNotExistIsA404(t *testing.T) {
	s := signedIn(t)
	s.wantCode("update", s.form(rockPath("eagle", 9999, "update"), validForm), 404)
	s.wantCode("move", s.move(rockPath("eagle", 9999, "move"), validMove), 404)
	s.wantCode("delete", s.form(rockPath("eagle", 9999, "delete"), nil), 404)
	s.wantUnchanged()
}

func TestMovingARockChangesOnlyItsPosition(t *testing.T) {
	s := signedIn(t)
	s.wantCode("move", s.move(rockPath("eagle", s.rock.ID, "move"), validMove), 200)
	s.rock.Latitude, s.rock.Longitude = ptr(10.25), ptr(20.25)
	s.wantUnchanged()
}

func TestANextAddressThatLeavesTheSiteIsRefusedAtSignIn(t *testing.T) {
	s := newSite(t)
	for next, want := range map[string]string{
		"//evil.example": "/", `/\evil.example`: "/", "https://evil.example": "/", "": "/",
		"/\t/evil.example": "/", "///evil.example": "/", "/eagle/": "/eagle/",
	} {
		w := s.form("/login", url.Values{"password": {testPassword}, "next": {next}})
		s.wantCode("sign-in", w, 302)
		if got := w.Header().Get("Location"); got != want {
			t.Errorf("next %q redirects to %q, want %q", next, got, want)
		}
	}
}

func TestAnOversizedBodyIsRefused(t *testing.T) {
	s := signedIn(t)
	big := strings.Repeat("x", 65<<10)
	form := url.Values{"marker_id": {"T9"}, "password": {testPassword}, "nickname": {big}}
	s.wantCode("sign-in", s.form("/login", form), 413)
	s.wantCode("create", s.form("/eagle/rock/", form), 413)
	s.wantCode("update", s.form(rockPath("eagle", s.rock.ID, "update"), form), 413)
	s.wantCode("move", s.move(rockPath("eagle", s.rock.ID, "move"),
		`{"note":"`+big+`","latitude":10.25,"longitude":20.25}`), 413)
	s.wantUnchanged()
}

// features/dedications.feature

func (s *site) dedicate() {
	s.t.Helper()
	s.rock.Dedication, s.second.Dedication = "made-up name one", "made-up name two"
	for _, r := range []*Rock{&s.rock, &s.second} {
		if err := s.app.store.UpdateRock(r); err != nil {
			s.t.Fatal(err)
		}
	}
}

func TestNothingThatListsTheRocksHoldsADedication(t *testing.T) {
	for who, s := range map[string]*site{"a visitor": newSite(t), "an editor": signedIn(t)} {
		s.dedicate()
		for _, path := range []string{"/eagle/", "/api/eagle/rocks.geojson", "/api/eagle/rocks.csv"} {
			w := s.do("GET", path, "", "")
			s.wantCode(path, w, 200)
			body := w.Body.String()
			for _, r := range []Rock{s.rock, s.second} {
				if !strings.Contains(body, r.MarkerID) {
					t.Errorf("%s opens %s: rock %s is not listed", who, path, r.MarkerID)
				}
				if strings.Contains(body, r.Dedication) {
					t.Errorf("%s opens %s: it holds the dedication of %s", who, path, r.MarkerID)
				}
			}
		}
	}
}

func TestARocksOwnPageShowsItsDedicationAndNoOther(t *testing.T) {
	s := newSite(t)
	s.dedicate()
	w := s.do("GET", rockPath("eagle", s.rock.ID, ""), "", "")
	s.wantCode("rock page", w, 200)
	if body := w.Body.String(); !strings.Contains(body, `<dd class="dedication">`+s.rock.Dedication) {
		t.Error("the page does not show the rock's own dedication")
	} else if strings.Contains(body, s.second.Dedication) {
		t.Error("the page holds another rock's dedication")
	}
}
