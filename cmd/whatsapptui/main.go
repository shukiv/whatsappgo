// Command whatsapptui is WhatsAppGo in a terminal. It is a second front end
// on the same daemon the desktop client uses, not a second implementation of
// WhatsApp: everything it shows and everything it does arrives over the same
// socket, so a fix in the daemon reaches both at once.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"regexp"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/shukiv/whatsappgo/internal/config"
)

var validProfile = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func main() {
	profile := flag.String("profile", "default", "account profile to open")
	socket := flag.String("socket", "", "daemon socket (default: the profile's own)")
	flag.Parse()

	if err := run(*profile, *socket); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(profile, socket string) error {
	// The profile names a directory and a socket, so it is checked here
	// rather than handed to the filesystem as typed.
	if !validProfile.MatchString(profile) {
		return fmt.Errorf("not a profile name: %q", profile)
	}
	// Only the profile's own socket is this program's to start a daemon for.
	// One named with --socket belongs to whoever is meant to be listening on it.
	named := socket != ""
	if !named {
		paths, err := config.ResolveProfile(profile)
		if err != nil {
			return err
		}
		socket = paths.Socket
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	connection, err := dialDaemon(ctx, socket)
	if err != nil {
		if named {
			return fmt.Errorf("connect to %s: %w", socket, err)
		}
		// No window is running this profile, so the terminal runs it
		// itself: over ssh, or on a machine with no desktop at all.
		var started *startedDaemon
		connection, started, err = startDaemon(ctx, profile, socket)
		if err != nil {
			return fmt.Errorf("start whatsappd for profile %q: %w", profile, err)
		}
		defer started.stop()
	}
	defer connection.Close()

	// Whether the terminal is light or dark picks the bubbles' colours. The
	// terminal is asked once, before the program takes the screen over: its
	// answer arrives on the same input as the keys.
	lipgloss.HasDarkBackground()
	plain = plainTerminal(os.Getenv)

	// The mouse is read as well as the keys: a click on a conversation, a
	// message or an item of a list does what the keys would do with it. The
	// terminal also says where the mouse moves, for the bubble under it to
	// offer a reply.
	program := tea.NewProgram(newApp(ctx, connection, profile),
		tea.WithAltScreen(), tea.WithMouseAllMotion(), tea.WithFilter(stillHover), tea.WithContext(ctx))
	return layingOutOurselves(os.Stdout, func() error {
		return consoleMouse(os.Getenv("TERM"), program.Send, func() error {
			final, err := program.Run()
			// A voice note still playing stops with the window.
			if window, ok := final.(*app); ok {
				window.stopPlaying()
			}
			return err
		})
	})
}
