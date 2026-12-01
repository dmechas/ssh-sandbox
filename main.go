// Command ssh-idea-board serves a live, multi-user idea board over SSH.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/charmbracelet/ssh"

	"ssh-idea-board/github"
	"ssh-idea-board/store"
)

func main() {
	defaultAddr := "0.0.0.0:2222"
	if env := os.Getenv("SSH_DEMO_ADDR"); env != "" {
		defaultAddr = env
	}
	addr := flag.String("addr", defaultAddr, "listen address (env SSH_DEMO_ADDR)")
	dataPath := flag.String("data", "data.json", "where ideas and names are saved")
	hostKey := flag.String("hostkey", ".ssh/id_ed25519", "server host key (created if missing)")
	org := flag.String("org", "", "GitHub organization whose members may connect (required)")
	flag.Parse()

	if !github.ValidName(*org) {
		fmt.Fprintln(os.Stderr, "error: -org must be a GitHub organization name, e.g. -org my-org")
		flag.Usage()
		os.Exit(2)
	}

	if err := run(*addr, *dataPath, *hostKey, *org, os.Getenv("GITHUB_TOKEN")); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(addr, dataPath, hostKey, org, token string) error {
	st, err := store.Open(dataPath)
	if err != nil {
		return err
	}
	if token == "" {
		fmt.Printf("Warning: GITHUB_TOKEN not set, so only public members of %s can join.\n", org)
	}
	srv, err := newServer(addr, hostKey, st, github.New(org, token))
	if err != nil {
		return err
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()

	_, port, _ := net.SplitHostPort(addr)
	fmt.Printf("Listening on %s — members of github.com/%s connect with: ssh -p %s <github-username>@<this-machine>\n", addr, org, port)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	select {
	case err := <-errc:
		return err
	case <-sig:
	}
	fmt.Println("Shutting down…")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, ssh.ErrServerClosed) {
		return err
	}
	return nil
}
