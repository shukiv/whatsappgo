//go:build !windows

package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/shukiv/whatsappgo/internal/config"
)

// This test binary stands in for whatsappd when a test starts it with
// WHATSAPPTUI_TEST_DAEMON set: "listen" opens the profile's socket and holds
// it until it is told to stop, "fail" says why it cannot start and exits.
func init() {
	standIn = func() int {
		if os.Getenv("WHATSAPPTUI_TEST_DAEMON") == "fail" {
			fmt.Fprintln(os.Stderr, "open the account database: disk full")
			return 3
		}
		profile := ""
		for at, arg := range os.Args {
			if arg == "--profile" && at+1 < len(os.Args) {
				profile = os.Args[at+1]
			}
		}
		paths, err := config.ResolveProfile(profile)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := os.MkdirAll(filepath.Dir(paths.Socket), 0o700); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		stopped := make(chan os.Signal, 1)
		signal.Notify(stopped, syscall.SIGTERM)
		listener, err := net.Listen("unix", paths.Socket)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		go func() {
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				go func() { _, _ = io.Copy(io.Discard, conn) }()
			}
		}()
		<-stopped
		listener.Close()
		return 0
	}
}

// standInDaemon points the terminal at this test binary as its whatsappd, in
// a runtime directory of its own. The directory is made directly under the
// temporary root, because a socket path longer than about a hundred
// characters cannot be bound, and a test's own directory is longer than that.
func standInDaemon(t *testing.T, mode string) string {
	t.Helper()
	runtime, err := os.MkdirTemp("", "rt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(runtime) })
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", runtime)
	t.Setenv("WHATSAPPGO_BACKEND", self)
	t.Setenv("WHATSAPPTUI_TEST_DAEMON", mode)
	paths, err := config.ResolveProfile("tuitest")
	if err != nil {
		t.Fatal(err)
	}
	return paths.Socket
}

// With nothing on the profile's socket the terminal starts the daemon itself,
// connects once it answers, and stops it again when it is done with it.
func TestTheTerminalStartsTheDaemonWhenNoneAnswers(t *testing.T) {
	socket := standInDaemon(t, "listen")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	connection, started, err := startDaemon(ctx, "tuitest", socket)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(started.process.Args[1:], " ")
	if args != "--profile tuitest --notifications=false --exit-with-parent" {
		t.Fatalf("the daemon was started with %q", args)
	}
	connection.Close()

	started.stop()
	select {
	case <-started.exited:
	default:
		t.Fatal("stop returned while the daemon was still running")
	}
	if again, err := dialDaemon(ctx, socket); err == nil {
		again.Close()
		t.Fatal("the daemon still answers after the terminal stopped it")
	}
}

// A daemon that cannot start says why, and the terminal passes that on rather
// than a bare "no such file".
func TestADaemonThatCannotStartSaysWhy(t *testing.T) {
	socket := standInDaemon(t, "fail")
	_, _, err := startDaemon(context.Background(), "tuitest", socket)
	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("the daemon's reason was lost: %v", err)
	}
}

// With no whatsappd anywhere it would be looked for, the terminal says so.
func TestNoDaemonProgramIsReported(t *testing.T) {
	t.Setenv("WHATSAPPGO_BACKEND", "")
	t.Setenv("PATH", t.TempDir())
	if _, err := daemonProgram(); err == nil || !strings.Contains(err.Error(), "neither beside") {
		t.Fatalf("a missing whatsappd was not reported: %v", err)
	}
}
