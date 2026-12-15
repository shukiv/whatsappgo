package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// startedDaemon is a whatsappd this program started because nothing answered
// on the profile's socket: over ssh, or on a machine where the window is not
// running. It stops when this program does, as the window's daemon stops with
// the window. It has to: started from an AppImage, its program lives inside
// the image, which is unmounted when this program exits.
type startedDaemon struct {
	process *exec.Cmd
	exited  chan struct{}
}

// daemonStartTimeout is how long a started daemon has to open its socket. It
// opens the account databases first, which takes a while on a slow disk.
const daemonStartTimeout = 20 * time.Second

// daemonProgram finds whatsappd the way the desktop client does: where the
// environment points, beside this program, then on PATH.
func daemonProgram() (string, error) {
	candidates := []string{os.Getenv("WHATSAPPGO_BACKEND")}
	if self, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(self), "whatsappd"))
	}
	candidates = append(candidates, "whatsappd")
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if found, err := exec.LookPath(candidate); err == nil {
			return found, nil
		}
	}
	return "", errors.New("whatsappd is neither beside this program nor on PATH")
}

// startDaemon runs whatsappd for the profile and connects to it once its
// socket answers.
func startDaemon(ctx context.Context, profile, socket string) (*daemon, *startedDaemon, error) {
	program, err := daemonProgram()
	if err != nil {
		return nil, nil, err
	}
	// Notifications stay with a window: a daemon started from a terminal may
	// have no desktop to show them on.
	cmd := exec.Command(program, "--profile", profile, "--notifications=false", "--exit-with-parent")
	// The terminal belongs to this program. The daemon reads none of it and
	// draws nothing over the screen; what it says is kept only to explain a
	// start that fails.
	said := &lastWords{}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, said
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	started := &startedDaemon{process: cmd, exited: make(chan struct{})}
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(started.exited)
	}()

	deadline := time.NewTimer(daemonStartTimeout)
	defer deadline.Stop()
	for {
		if connection, err := dialDaemon(ctx, socket); err == nil {
			return connection, started, nil
		}
		select {
		case <-started.exited:
			return nil, nil, fmt.Errorf("whatsappd stopped while starting (%v): %s", waitErr, said.String())
		case <-deadline.C:
			started.stop()
			return nil, nil, fmt.Errorf("whatsappd did not open %s within %s", socket, daemonStartTimeout)
		case <-ctx.Done():
			started.stop()
			return nil, nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// stop ends the daemon this program started and waits for it, so that its
// databases are closed before the terminal is handed back.
func (s *startedDaemon) stop() {
	if s == nil {
		return
	}
	// Windows has no SIGTERM to send; there the only way is to kill it.
	if err := s.process.Process.Signal(syscall.SIGTERM); err != nil {
		_ = s.process.Process.Kill()
	}
	select {
	case <-s.exited:
	case <-time.After(10 * time.Second):
		_ = s.process.Process.Kill()
		<-s.exited
	}
}

// lastWords keeps the end of what the daemon wrote, which is where the reason
// a start failed is. It is read only after the daemon has exited.
type lastWords struct{ kept []byte }

func (w *lastWords) Write(p []byte) (int, error) {
	w.kept = append(w.kept, p...)
	if over := len(w.kept) - 2048; over > 0 {
		w.kept = w.kept[over:]
	}
	return len(p), nil
}

func (w *lastWords) String() string { return strings.TrimSpace(string(w.kept)) }
