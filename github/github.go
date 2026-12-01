// Package github decides whether an SSH client may connect: the login must
// be a GitHub user whose published SSH keys include the client's key, and
// that user must be a member of a given GitHub organization.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"sync"
	"time"

	gossh "golang.org/x/crypto/ssh"
)

// GitHub logins: 1–39 alphanumerics or single hyphens, not at either end.
var validLogin = regexp.MustCompile(`^[A-Za-z0-9](?:-?[A-Za-z0-9]){0,38}$`)

// ValidName reports whether s is a well-formed GitHub user or organization name.
func ValidName(s string) bool { return validLogin.MatchString(s) }

const (
	allowedTTL = 10 * time.Minute
	deniedTTL  = time.Minute
)

var errUnavailable = errors.New("couldn't reach GitHub, try again in a moment")

// Checker verifies GitHub identity and org membership, caching answers per login.
type Checker struct {
	BaseURL string // GitHub API root; overridable for tests
	Org     string
	Token   string // optional; without it only public members are visible

	client      *http.Client
	mu          sync.Mutex
	cache       map[string]entry
	warnedToken sync.Once
}

type entry struct {
	exists  bool
	keys    [][]byte // wire-format public keys
	member  bool
	expires time.Time
}

// New returns a Checker for org. token may be empty.
func New(org, token string) *Checker {
	return &Checker{
		BaseURL: "https://api.github.com",
		Org:     org,
		Token:   token,
		client: &http.Client{
			Timeout: 5 * time.Second,
			// /orgs/{org}/members redirects when the token can't see private
			// members; we handle that ourselves instead of following it.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		cache: map[string]entry{},
	}
}

// Check reports whether key belongs to GitHub user login and login is a
// member of the org. When it isn't, reason explains why, for the user.
func (c *Checker) Check(ctx context.Context, login string, key gossh.PublicKey) (ok bool, reason string) {
	if !validLogin.MatchString(login) {
		return false, fmt.Sprintf("%q isn't a GitHub username. Connect with: ssh <github-username>@<host>", login)
	}
	e, err := c.lookup(ctx, login)
	if err != nil {
		return false, err.Error()
	}
	if !e.exists {
		return false, fmt.Sprintf("there's no GitHub user %q", login)
	}
	if !hasKey(e.keys, key.Marshal()) {
		return false, fmt.Sprintf("this SSH key isn't on github.com/%s.keys. Add it at https://github.com/settings/keys", login)
	}
	if !e.member {
		if c.Token == "" {
			return false, fmt.Sprintf("%s isn't a public member of github.com/%s. Make your membership public at https://github.com/orgs/%s/people", login, c.Org, c.Org)
		}
		return false, fmt.Sprintf("%s isn't a member of github.com/%s", login, c.Org)
	}
	return true, ""
}

func hasKey(keys [][]byte, k []byte) bool {
	for _, x := range keys {
		if bytes.Equal(x, k) {
			return true
		}
	}
	return false
}

func (c *Checker) lookup(ctx context.Context, login string) (entry, error) {
	c.mu.Lock()
	e, ok := c.cache[login]
	c.mu.Unlock()
	if ok && time.Now().Before(e.expires) {
		return e, nil
	}

	e, err := c.fetch(ctx, login)
	if err != nil {
		return entry{}, err
	}
	ttl := deniedTTL
	if e.exists && e.member {
		ttl = allowedTTL
	}
	e.expires = time.Now().Add(ttl)
	c.mu.Lock()
	c.cache[login] = e
	c.mu.Unlock()
	return e, nil
}

func (c *Checker) fetch(ctx context.Context, login string) (entry, error) {
	keys, exists, err := c.keys(ctx, login)
	if err != nil || !exists {
		return entry{}, err
	}
	member, err := c.member(ctx, login)
	if err != nil {
		return entry{}, err
	}
	return entry{exists: true, keys: keys, member: member}, nil
}

func (c *Checker) keys(ctx context.Context, login string) (keys [][]byte, exists bool, err error) {
	resp, err := c.get(ctx, "/users/"+login+"/keys")
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, false, nil
	default:
		log.Printf("github: keys for %s: HTTP %d", login, resp.StatusCode)
		return nil, false, errUnavailable
	}
	var body []struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		log.Printf("github: keys for %s: %v", login, err)
		return nil, false, errUnavailable
	}
	for _, k := range body {
		pk, _, _, _, err := gossh.ParseAuthorizedKey([]byte(k.Key))
		if err != nil {
			continue // a key type we don't understand can't match anyway
		}
		keys = append(keys, pk.Marshal())
	}
	return keys, true, nil
}

func (c *Checker) member(ctx context.Context, login string) (bool, error) {
	if c.Token != "" {
		resp, err := c.get(ctx, "/orgs/"+c.Org+"/members/"+login)
		if err != nil {
			return false, err
		}
		resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusNoContent:
			return true, nil
		case http.StatusNotFound:
			return false, nil
		case http.StatusFound:
			c.warnedToken.Do(func() {
				log.Printf("github: GITHUB_TOKEN's owner isn't a member of %s; only public members can join", c.Org)
			})
		default:
			log.Printf("github: membership of %s: HTTP %d", login, resp.StatusCode)
			return false, errUnavailable
		}
	}
	resp, err := c.get(ctx, "/orgs/"+c.Org+"/public_members/"+login)
	if err != nil {
		return false, err
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNoContent:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	default:
		log.Printf("github: public membership of %s: HTTP %d", login, resp.StatusCode)
		return false, errUnavailable
	}
}

func (c *Checker) get(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		log.Printf("github: GET %s: %v", path, err)
		return nil, errUnavailable
	}
	return resp, nil
}
