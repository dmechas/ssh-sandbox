ssh idea board
==============

An app you open with `ssh`.

A live, shared idea board for the office. No install, no signup,
no browser. Anyone with a terminal types one command:

```
ssh -p 2222 <office-ip>
```

Your SSH key is your identity.

---

# What it looks like

Three people connected at once:

```
╭────────────────────────────────────────────────────────────╮
│  ssh-idea-board                                            │
│                                                            │
│ Welcome, Ana  key BEmXP6EMEO…                              │
│ ● 3 people connected                                       │
│                                                            │
│  Ideas  Who's here  How this works                         │
│                                                            │
│   ▲ 3   Lunch & learn: SSH apps in Go  — Maya              │
│ ▸ ▲ 2   Friday demo slot for side projects  — Ana          │
│   ▲ 1   Office playlist for the speakers  — Tomás          │
│   ▲ 0   Move standup to 9:45  — Maya                       │
│                                                            │
│ n new · ↑↓ move · space vote · tab switch · q quit         │
╰────────────────────────────────────────────────────────────╯
```

---

# How it works

Same SSH, different program on the other end.

Normally SSH hands you a shell. Here the server is our own Go program.

```
colleague's laptop        host machine          per connection
┌──────────────┐  :2222  ┌──────────────┐      ┌──────────────┐
│ plain `ssh`  │ ──────▶ │  Wish SSH    │ ───▶ │ Bubble Tea   │
│ any terminal │         │  server      │      │ UI           │
└──────────────┘         └──────────────┘      └──────┬───────┘
                                                      ▼
                                              one shared store
                                                (data.json)
```

A vote on one laptop shows up on every other screen straight away.

---

# Three things to notice

**Your key is your login**

SSH already proves who you are with your key. The board stores your
name against the key's fingerprint. No passwords anywhere.

**No shell, ever**

The server never runs a shell. A connection can only use the board,
so there's no machine access to leak.

**Ghosts get dropped**

The server pings each client every 10 seconds. Close your laptop lid
and you leave "Who's here" within about 20 seconds.

---

# In the wild: terminal.shop

```
ssh terminal.shop
```

- A coffee shop you buy from over SSH
- Browse, add to cart and check out in the terminal
- Built in Go with Wish and Bubble Tea, the same stack as this board
- The first batch sold out after launch in 2024

---

# In the wild: pico.sh

```
ssh pico.sh
```

Developer services run entirely over SSH. Sign up in its terminal
dashboard with just your key.

Its **pipe** service turns SSH into a Unix pipe between machines:

```bash
# machine A sends
cat doc.md | ssh pipe.pico.sh pub thedoc

# machine B receives
ssh pipe.pico.sh sub thedoc > ./important.md
```

Topics are private to your key. To share with a colleague:

```bash
cat doc.md | ssh pipe.pico.sh pub -a <their-user> thedoc
ssh pipe.pico.sh sub <your-user>/thedoc > ./important.md
```

---

# Built with

- **Wish**: the SSH server, on Charm's fork of gliderlabs/ssh
- **Bubble Tea**: the terminal UI, one program per connection
- **Lip Gloss**: colours, borders and layout

All by Charm: github.com/charmbracelet

And these slides? Also an SSH app: github.com/ivantsepp/ssh-slides

---

# Try it

```
ssh -p 2222 <office-ip>
```

No SSH key yet? Create one first:

```
ssh-keygen -t ed25519
```

Thanks!
