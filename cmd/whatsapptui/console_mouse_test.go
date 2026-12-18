package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/shukiv/whatsappgo/internal/model"
)

// consoleClick is what the Linux console sends for a click once gpm runs and
// the window has asked for mode 1000: ESC [ M, then the button, the column
// and the row, each counted from a space (mouse_report in the kernel's vt.c).
func consoleClick(button, x, y int) string {
	return fmt.Sprintf("\x1b[M%c%c%c", rune(' '+button), rune('!'+x), rune('!'+y))
}

// firstMouse is a program that keeps the first mouse report it reads.
type firstMouse struct{ got *tea.MouseMsg }

func (m firstMouse) Init() tea.Cmd { return nil }
func (m firstMouse) View() string  { return "" }
func (m firstMouse) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if mouse, ok := msg.(tea.MouseMsg); ok && m.got.Action == 0 && m.got.Button == 0 {
		*m.got = mouse
		return m, tea.Quit
	}
	return m, nil
}

// readByBubbleTea passes input through Bubble Tea's own input reader, the one
// the window reads the terminal with, and returns the mouse report it makes
// of it.
func readByBubbleTea(t *testing.T, input string) tea.MouseMsg {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var got tea.MouseMsg
	program := tea.NewProgram(firstMouse{got: &got}, tea.WithInput(strings.NewReader(input)),
		tea.WithOutput(io.Discard), tea.WithContext(ctx), tea.WithoutSignalHandler())
	if _, err := program.Run(); err != nil {
		t.Fatalf("reading %q: %v", input, err)
	}
	return got
}

// The console is asked for the one mode it reports clicks in, and given its
// old setting back after the window; other terminals are left alone.
func TestTheLinuxConsoleIsAskedForClicks(t *testing.T) {
	var out bytes.Buffer
	ran := false
	err := consoleMouse(&out, "linux", func() error {
		ran = true
		if out.String() != "\x1b[?1000h" {
			t.Errorf("before the window: %q", out.String())
		}
		return errors.New("window closed")
	})
	if !ran || err == nil || err.Error() != "window closed" {
		t.Fatalf("the window ran %v and ended with %v", ran, err)
	}
	if out.String() != "\x1b[?1000h\x1b[?1000l" {
		t.Fatalf("the console got %q", out.String())
	}
	out.Reset()
	if err := consoleMouse(&out, "xterm-256color", func() error { return nil }); err != nil || out.Len() != 0 {
		t.Fatalf("a terminal emulator got %q (%v)", out.String(), err)
	}
}

// A click on the Linux console opens the conversation under it, from the
// bytes the console sends to what the window does with them.
func TestAClickOnTheLinuxConsoleOpensAConversation(t *testing.T) {
	bob := "972500000002@s.whatsapp.net"
	fake := newFakeDaemon().answer("messages.list", model.MessagePage{})
	current := driveFake(t, fake, chatsMsg([]model.Chat{
		{JID: alice, Title: "Alice Example"}, {JID: bob, Title: "Bob Example"}}))
	row := rowOf(t, current, "Bob Example")
	mouse := readByBubbleTea(t, consoleClick(0, 2, row))
	if mouse.X != 2 || mouse.Y != row || mouse.Button != tea.MouseButtonLeft || mouse.Action != tea.MouseActionPress {
		t.Fatalf("the console's click at 2,%d was read as %+v", row, mouse)
	}
	current = pump(t, current, mouse)
	if asked := fake.only(t, "messages.list"); asked.text("chat_jid") != bob {
		t.Fatalf("the click opened %v", asked.params)
	}
	if current.open.JID != bob {
		t.Fatal("Bob's conversation is not open")
	}
}
