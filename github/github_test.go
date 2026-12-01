package github

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	gossh "golang.org/x/crypto/ssh"
)

func newKey(t *testing.T) gossh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := gossh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// fakeGitHub serves /users/{login}/keys and the org membership endpoints.
type fakeGitHub struct {
	mu       sync.Mutex
	keys     map[string][]gossh.PublicKey // login → keys; missing = 404
	members  map[string]bool              // visible with a member token
	public   map[string]bool              // public members
	outsider bool                         // token owner isn't an org member: /members redirects
	fail     bool                         // every request returns 500
	requests []string
	auth     []string
}

func (f *fakeGitHub) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.requests = append(f.requests, r.URL.Path)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		if f.fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		switch {
		case len(parts) == 3 && parts[0] == "users" && parts[2] == "keys":
			keys, ok := f.keys[parts[1]]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			var out []map[string]any
			for i, k := range keys {
				out = append(out, map[string]any{"id": i, "key": strings.TrimSpace(string(gossh.MarshalAuthorizedKey(k)))})
			}
			json.NewEncoder(w).Encode(out)
		case len(parts) == 4 && parts[0] == "orgs" && parts[1] == "reaktor" && parts[2] == "members":
			if f.outsider {
				w.Header().Set("Location", "/orgs/reaktor/public_members/"+parts[3])
				w.WriteHeader(http.StatusFound)
				return
			}
			if f.members[parts[3]] {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case len(parts) == 4 && parts[0] == "orgs" && parts[1] == "reaktor" && parts[2] == "public_members":
			if f.public[parts[3]] {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func (f *fakeGitHub) reqs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

func setup(t *testing.T, f *fakeGitHub, token string) *Checker {
	t.Helper()
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	c := New("reaktor", token)
	c.BaseURL = srv.URL
	return c
}

func TestMemberWithMatchingKeyAllowed(t *testing.T) {
	k := newKey(t)
	f := &fakeGitHub{keys: map[string][]gossh.PublicKey{"ana": {newKey(t), k}}, members: map[string]bool{"ana": true}}
	c := setup(t, f, "tok")
	if ok, reason := c.Check(context.Background(), "ana", k); !ok {
		t.Fatalf("denied: %s", reason)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, a := range f.auth {
		if a != "Bearer tok" {
			t.Fatalf("Authorization = %q, want Bearer tok", a)
		}
	}
	if !contains(f.requests, "/orgs/reaktor/members/ana") {
		t.Fatalf("token should use /members: %v", f.requests)
	}
}

func TestKeyNotOnGitHubDenied(t *testing.T) {
	f := &fakeGitHub{keys: map[string][]gossh.PublicKey{"ana": {newKey(t)}}, members: map[string]bool{"ana": true}}
	c := setup(t, f, "tok")
	ok, reason := c.Check(context.Background(), "ana", newKey(t))
	if ok || !strings.Contains(reason, "github.com/ana.keys") {
		t.Fatalf("ok=%v reason=%q", ok, reason)
	}
}

func TestUnknownUserDenied(t *testing.T) {
	f := &fakeGitHub{keys: map[string][]gossh.PublicKey{}}
	c := setup(t, f, "tok")
	ok, reason := c.Check(context.Background(), "ghost", newKey(t))
	if ok || !strings.Contains(reason, "ghost") {
		t.Fatalf("ok=%v reason=%q", ok, reason)
	}
}

func TestNonMemberDenied(t *testing.T) {
	k := newKey(t)
	f := &fakeGitHub{keys: map[string][]gossh.PublicKey{"bob": {k}}}
	c := setup(t, f, "tok")
	ok, reason := c.Check(context.Background(), "bob", k)
	if ok || !strings.Contains(reason, "reaktor") {
		t.Fatalf("ok=%v reason=%q", ok, reason)
	}
}

func TestNoTokenUsesPublicMembers(t *testing.T) {
	k := newKey(t)
	f := &fakeGitHub{
		keys:    map[string][]gossh.PublicKey{"ana": {k}, "bob": {k}},
		members: map[string]bool{"ana": true, "bob": true},
		public:  map[string]bool{"ana": true},
	}
	c := setup(t, f, "")
	if ok, reason := c.Check(context.Background(), "ana", k); !ok {
		t.Fatalf("public member denied: %s", reason)
	}
	ok, reason := c.Check(context.Background(), "bob", k)
	if ok || !strings.Contains(reason, "public") {
		t.Fatalf("private member without token: ok=%v reason=%q", ok, reason)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, a := range f.auth {
		if a != "" {
			t.Fatalf("no token, but Authorization = %q", a)
		}
		if strings.Contains(f.requests[i], "/members/") {
			t.Fatalf("no token should not use /members: %v", f.requests)
		}
	}
}

func TestOutsiderTokenFallsBackToPublic(t *testing.T) {
	k := newKey(t)
	f := &fakeGitHub{keys: map[string][]gossh.PublicKey{"ana": {k}}, public: map[string]bool{"ana": true}, outsider: true}
	c := setup(t, f, "tok")
	if ok, reason := c.Check(context.Background(), "ana", k); !ok {
		t.Fatalf("denied: %s", reason)
	}
}

func TestInvalidLoginMakesNoRequest(t *testing.T) {
	f := &fakeGitHub{}
	c := setup(t, f, "tok")
	for _, login := range []string{"", "-ana", "ana-", "a--b", "../orgs", "ana/keys", "a b", strings.Repeat("a", 40)} {
		if ok, _ := c.Check(context.Background(), login, newKey(t)); ok {
			t.Fatalf("login %q allowed", login)
		}
	}
	if r := f.reqs(); len(r) != 0 {
		t.Fatalf("requests made for invalid logins: %v", r)
	}
}

func TestResultsAreCached(t *testing.T) {
	k := newKey(t)
	f := &fakeGitHub{keys: map[string][]gossh.PublicKey{"ana": {k}}, members: map[string]bool{"ana": true}}
	c := setup(t, f, "tok")
	c.Check(context.Background(), "ana", k)
	n := len(f.reqs())
	c.Check(context.Background(), "ana", k)
	c.Check(context.Background(), "ana", newKey(t)) // other key, same user
	if got := len(f.reqs()); got != n {
		t.Fatalf("requests went from %d to %d; want cached", n, got)
	}
}

func TestGitHubErrorsDenyAndAreNotCached(t *testing.T) {
	k := newKey(t)
	f := &fakeGitHub{keys: map[string][]gossh.PublicKey{"ana": {k}}, members: map[string]bool{"ana": true}, fail: true}
	c := setup(t, f, "tok")
	ok, reason := c.Check(context.Background(), "ana", k)
	if ok || !strings.Contains(reason, "GitHub") {
		t.Fatalf("ok=%v reason=%q", ok, reason)
	}
	f.mu.Lock()
	f.fail = false
	f.mu.Unlock()
	if ok, reason := c.Check(context.Background(), "ana", k); !ok {
		t.Fatalf("error was cached: %s", reason)
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
