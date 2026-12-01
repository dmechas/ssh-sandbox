# ssh-idea-board

A tiny demo of serving an app over SSH, the way `ssh terminal.shop` does.
Colleagues connect with a plain `ssh` command and land in a live, shared idea
board instead of a shell. There's no install and no signup: they sign in as their
GitHub user, and only members of the GitHub organization you choose get in.

## Run it

```sh
GITHUB_TOKEN=$(gh auth token) go run . -org my-org   # listens on 0.0.0.0:2222
go run . -org my-org -addr :3000   # or pick another port (also: SSH_DEMO_ADDR=:3000)
```

`-org` is required: only members of that GitHub organization can connect.
`GITHUB_TOKEN` lets the server see *private* org memberships. Use a token with
`read:org` scope (a classic PAT or `gh auth token`) belonging to a member of the
org. Without it, only people who made their membership public
(`github.com/orgs/<org>/people` → "Public") can join; the server warns about this at startup.

On first run the server creates its own host key in `.ssh/id_ed25519`.
Ideas, votes and names are saved in `data.json`.

## Let colleagues connect

1. Find your address on the office network:
   - macOS: `ipconfig getifaddr en0`
   - Linux: `hostname -I`
2. Allow inbound TCP on port 2222 in your firewall (on macOS: System Settings → Network → Firewall).
3. Colleagues run:

   ```sh
   ssh -p 2222 <their-github-username>@<your-ip>
   ```

   The key they connect with must be one of the keys on their GitHub account
   (`https://github.com/<username>.keys`).

   On their first connection SSH asks whether to trust the server's key. That's expected; they answer `yes`.

Anyone who can't come in gets told why: no SSH key, a key that isn't on their
GitHub account, an unknown username, or not being a member of the org.

## Using it

| Key | Action |
| --- | --- |
| `tab` / `1` `2` `3` | Ideas · Who's here · How this works |
| `n` | New idea (`enter` to add, `esc` to cancel) |
| `↑` `↓` / `k` `j` | Move selection |
| `space` | Vote / un-vote |
| `q` / `ctrl+c` | Quit |

## Reset

Stop the server and delete `data.json`. Delete `.ssh/` too if you want a new
host key, though colleagues will then get a "host key changed" warning.

## How it works

- [Wish](https://github.com/charmbracelet/wish) runs the SSH server. The SSH username
  is a GitHub login: the server fetches that user's public keys and org membership from
  the GitHub API (`github/`, cached for a few minutes) and accepts the client's key only
  if it's one of them. SSH itself proves the client holds the matching private key.
  The GitHub login is the user's ID and display name.
- Instead of starting a shell, each connection runs its own
  [Bubble Tea](https://github.com/charmbracelet/bubbletea) program (`tui/`).
- All sessions share one `store.Store` (`store/`). Every change notifies every
  session so the board updates live.

```sh
go test -race ./...
```
