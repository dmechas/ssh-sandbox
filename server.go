package main

import (
	"context"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/ssh"
	"github.com/charmbracelet/wish"
	"github.com/charmbracelet/wish/activeterm"
	bm "github.com/charmbracelet/wish/bubbletea"
	"github.com/charmbracelet/wish/logging"
	gossh "golang.org/x/crypto/ssh"

	"ssh-idea-board/store"
	"ssh-idea-board/tui"
)

// Keepalive settings: a session whose client stops answering is dropped,
// so a closed laptop lid doesn't leave a ghost in "Who's here".
var (
	keepaliveInterval = 10 * time.Second
	keepaliveTimeout  = 10 * time.Second
)

const (
	usage        = "Connect with your GitHub username: ssh -p <port> <github-username>@<host>\n"
	noKeyMessage = "This board signs you in with the SSH key on your GitHub account. Create one with: ssh-keygen -t ed25519\n" +
		"then add it at https://github.com/settings/keys\n" + usage
)

// loginExt is the permissions extension holding the GitHub login verified
// for the key that authenticated. Permissions travel with that exact
// key/username pair, unlike context values, which any auth attempt can set.
const loginExt = "github-login"

type ctxKey string

const denyReasonKey ctxKey = "deny-reason"

// Checker decides whether a GitHub login with this key may connect.
type Checker interface {
	Check(ctx context.Context, login string, key gossh.PublicKey) (ok bool, reason string)
}

// newServer builds the SSH server: every connection gets its own idea board
// UI instead of a shell. The SSH username is a GitHub login; the client's key
// must be one of that user's GitHub keys and the user an org member.
func newServer(addr, hostKeyPath string, st *store.Store, gh Checker) (*ssh.Server, error) {
	return wish.NewServer(
		wish.WithAddress(addr),
		wish.WithHostKeyPath(hostKeyPath), // generated on first run
		wish.WithPublicKeyAuth(func(ctx ssh.Context, key ssh.PublicKey) bool {
			// ctx.User() is the username of the first auth attempt; the
			// session checks it still matches (see verifiedLogin).
			login := ctx.User()
			if ok, reason := gh.Check(ctx, login, key); !ok {
				ctx.SetValue(denyReasonKey, reason)
				return false
			}
			perms := ctx.Permissions()
			if perms.Extensions == nil {
				perms.Extensions = map[string]string{}
			}
			perms.Extensions[loginExt] = login
			return true
		}),
		// Accepted only so rejected and key-less clients reach requireMember's
		// explanation instead of a bare "Permission denied".
		wish.WithKeyboardInteractiveAuth(func(ssh.Context, gossh.KeyboardInteractiveChallenge) bool { return true }),
		// Wish runs these last-to-first.
		wish.WithMiddleware(
			bm.Middleware(teaHandler(st)),
			activeterm.Middleware(),
			requireMember,
			logging.Middleware(),
		),
	)
}

// verifiedLogin returns the GitHub login checked during key auth, provided
// the session's final username is that same login.
func verifiedLogin(sess ssh.Session) (string, bool) {
	if sess.PublicKey() == nil {
		return "", false
	}
	login := sess.Permissions().Extensions[loginExt]
	return login, login != "" && login == sess.User()
}

func requireMember(next ssh.Handler) ssh.Handler {
	return func(sess ssh.Session) {
		if _, ok := verifiedLogin(sess); !ok {
			reason, _ := sess.Context().Value(denyReasonKey).(string)
			switch {
			case sess.PublicKey() != nil: // key accepted for a different username
				fmt.Fprint(sess, "Access denied: the username changed during sign-in.\n"+usage)
			case reason != "":
				fmt.Fprint(sess, "Access denied: "+reason+"\n")
			default:
				fmt.Fprint(sess, noKeyMessage)
			}
			sess.Exit(1)
			return
		}
		next(sess)
	}
}

func teaHandler(st *store.Store) bm.Handler {
	return func(sess ssh.Session) (tea.Model, []tea.ProgramOption) {
		login, _ := verifiedLogin(sess) // requireMember ran first
		if _, ok := st.Name(login); !ok {
			if err := st.SetName(login, login); err != nil {
				fmt.Fprintln(sess, "error:", err)
			}
		}
		updates, leave := st.Join(login)
		go func() {
			keepalive(sess)
			leave()
		}()
		m := tui.New(st, login, updates, bm.MakeRenderer(sess))
		return m, []tea.ProgramOption{tea.WithAltScreen()}
	}
}

// keepalive returns when the session ends. Like OpenSSH's ClientAliveInterval,
// it pings the client regularly and closes the connection if a ping goes
// unanswered, so dead clients (closed lid, dropped Wi-Fi) leave promptly
// instead of after the OS gives up on TCP retransmissions.
func keepalive(sess ssh.Session) {
	ctx := sess.Context()
	conn, ok := ctx.Value(ssh.ContextKeyConn).(gossh.Conn)
	if !ok {
		<-ctx.Done()
		return
	}
	ticker := time.NewTicker(keepaliveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		replied := make(chan struct{})
		go func() {
			// Any reply, even "unsupported", proves the client is alive.
			if _, _, err := conn.SendRequest("keepalive@openssh.com", true, nil); err == nil {
				close(replied)
			}
		}()
		select {
		case <-replied:
		case <-ctx.Done():
			return
		case <-time.After(keepaliveTimeout):
			conn.Close() // ends the session; its context is cancelled
			return
		}
	}
}
