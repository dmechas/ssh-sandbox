package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/ssh"
	gossh "golang.org/x/crypto/ssh"

	"ssh-idea-board/store"
)

// fakeChecker allows each login exactly the key registered for it.
type fakeChecker struct {
	mu   sync.Mutex
	keys map[string]gossh.PublicKey
}

func (f *fakeChecker) Check(_ context.Context, login string, key gossh.PublicKey) (bool, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k, ok := f.keys[login]
	if !ok || !bytes.Equal(k.Marshal(), key.Marshal()) {
		return false, "fake: " + login + " may not use this key"
	}
	return true, ""
}

// startServer runs the real server on a free local port.
func startServer(t *testing.T) (addr string, st *store.Store, gh *fakeChecker) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	gh = &fakeChecker{keys: map[string]gossh.PublicKey{}}
	srv, err := newServer("127.0.0.1:0", filepath.Join(dir, "hostkey"), st, gh)
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return ln.Addr().String(), st, gh
}

func dial(t *testing.T, addr, user string, auth ...gossh.AuthMethod) *gossh.Client {
	t.Helper()
	c, err := gossh.Dial("tcp", addr, &gossh.ClientConfig{
		User:            user,
		Auth:            auth,
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
		Timeout:         5 * time.Second,
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	return c
}

func newSigner(t *testing.T) gossh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := gossh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

// noAnswers is keyboard-interactive auth that answers nothing: the server
// accepts it only to explain why the client can't come in.
var noAnswers = gossh.KeyboardInteractive(func(string, string, []string, []bool) ([]string, error) {
	return nil, nil
})

// runCommand opens a session without a PTY and returns its output.
func runCommand(t *testing.T, c *gossh.Client) string {
	t.Helper()
	sess, err := c.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	out, _ := sess.CombinedOutput("")
	return string(out)
}

// syncBuf is a goroutine-safe buffer for session output.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func waitFor(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// openTUI connects as a member with a fresh key and a PTY and returns the
// client and a buffer receiving the screen output.
func openTUI(t *testing.T, addr string, gh *fakeChecker, login string) (*gossh.Client, *syncBuf) {
	t.Helper()
	signer := newSigner(t)
	gh.mu.Lock()
	gh.keys[login] = signer.PublicKey()
	gh.mu.Unlock()
	c := dial(t, addr, login, gossh.PublicKeys(signer))
	sess, err := c.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	out := &syncBuf{}
	sess.Stdout = out
	if err := sess.RequestPty("xterm-256color", 40, 100, gossh.TerminalModes{}); err != nil {
		t.Fatal(err)
	}
	if err := sess.Shell(); err != nil {
		t.Fatal(err)
	}
	return c, out
}

func TestKeylessClientGetsFriendlyMessage(t *testing.T) {
	addr, _, _ := startServer(t)
	c := dial(t, addr, "ana", noAnswers)
	defer c.Close()
	if out := runCommand(t, c); !strings.Contains(out, "ssh-keygen -t ed25519") {
		t.Fatalf("output = %q, want key hint", out)
	}
}

func TestRejectedKeyGetsReason(t *testing.T) {
	addr, st, gh := startServer(t)
	gh.keys["ana"] = newSigner(t).PublicKey()
	c := dial(t, addr, "ana", gossh.PublicKeys(newSigner(t)), noAnswers)
	defer c.Close()
	out := runCommand(t, c)
	if !strings.Contains(out, "Access denied: fake: ana may not use this key") {
		t.Fatalf("output = %q, want deny reason", out)
	}
	if n := len(st.Online()); n != 0 {
		t.Fatalf("Online = %d, want 0", n)
	}
}

func TestMemberSeesBoardAsGitHubUser(t *testing.T) {
	addr, st, gh := startServer(t)
	c, out := openTUI(t, addr, gh, "ana")
	defer c.Close()
	waitFor(t, "board", 5*time.Second, func() bool {
		return strings.Contains(out.String(), "@ana")
	})
	if got := st.Online(); len(got) != 1 || got[0] != "ana" {
		t.Fatalf("Online = %v, want [ana]", got)
	}
}

// fakeSession stubs the parts of ssh.Session that verifiedLogin reads.
type fakeSession struct {
	ssh.Session
	user  string
	key   ssh.PublicKey
	perms ssh.Permissions
}

func (f fakeSession) User() string                 { return f.user }
func (f fakeSession) PublicKey() ssh.PublicKey     { return f.key }
func (f fakeSession) Permissions() ssh.Permissions { return f.perms }

func TestVerifiedLoginRequiresMatchingUsername(t *testing.T) {
	key := newSigner(t).PublicKey()
	perms := func(login string) ssh.Permissions {
		return ssh.Permissions{Permissions: &gossh.Permissions{Extensions: map[string]string{loginExt: login}}}
	}
	cases := []struct {
		name string
		sess fakeSession
		want bool
	}{
		{"match", fakeSession{user: "ana", key: key, perms: perms("ana")}, true},
		{"username switched after auth", fakeSession{user: "victim", key: key, perms: perms("ana")}, false},
		{"no key", fakeSession{user: "ana", perms: perms("ana")}, false},
		{"no verified login", fakeSession{user: "ana", key: key, perms: ssh.Permissions{Permissions: &gossh.Permissions{}}}, false},
	}
	for _, tc := range cases {
		if login, ok := verifiedLogin(tc.sess); ok != tc.want || (ok && login != "ana") {
			t.Errorf("%s: got (%q, %v), want ok=%v", tc.name, login, ok, tc.want)
		}
	}
}

func TestDisconnectLeavesOnline(t *testing.T) {
	addr, st, gh := startServer(t)
	c, out := openTUI(t, addr, gh, "ana")
	waitFor(t, "board", 5*time.Second, func() bool {
		return strings.Contains(out.String(), "@ana")
	})
	if n := len(st.Online()); n != 1 {
		t.Fatalf("Online = %d, want 1", n)
	}
	c.Close()
	waitFor(t, "user to leave", 2*time.Second, func() bool { return len(st.Online()) == 0 })
}

// freezableProxy forwards TCP traffic until frozen, after which it silently
// drops everything without closing — like a laptop lid closing.
type freezableProxy struct {
	addr   string
	mu     sync.Mutex
	frozen bool
}

func (p *freezableProxy) freeze() { p.mu.Lock(); p.frozen = true; p.mu.Unlock() }

func (p *freezableProxy) isFrozen() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.frozen }

func startProxy(t *testing.T, target string) *freezableProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	p := &freezableProxy{addr: ln.Addr().String()}
	pipe := func(dst, src net.Conn) {
		buf := make([]byte, 32*1024)
		for {
			n, err := src.Read(buf)
			if err != nil {
				return
			}
			if !p.isFrozen() {
				dst.Write(buf[:n])
			}
		}
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s, err := net.Dial("tcp", target)
			if err != nil {
				c.Close()
				return
			}
			t.Cleanup(func() { c.Close(); s.Close() })
			go pipe(s, c)
			go pipe(c, s)
		}
	}()
	return p
}

func TestUnresponsiveClientIsDropped(t *testing.T) {
	oldI, oldT := keepaliveInterval, keepaliveTimeout
	keepaliveInterval, keepaliveTimeout = 200*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { keepaliveInterval, keepaliveTimeout = oldI, oldT })

	addr, st, gh := startServer(t)
	p := startProxy(t, addr)
	c, out := openTUI(t, p.addr, gh, "ana")
	defer c.Close()
	waitFor(t, "board", 5*time.Second, func() bool {
		return strings.Contains(out.String(), "@ana")
	})
	time.Sleep(time.Second) // a live client must survive several keepalives
	if n := len(st.Online()); n != 1 {
		t.Fatalf("live client dropped: Online = %d, want 1", n)
	}
	p.freeze()
	waitFor(t, "frozen client to be dropped", 3*time.Second, func() bool { return len(st.Online()) == 0 })
}
