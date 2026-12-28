package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// narrowAlice is a 50-column window, as a phone's terminal is, with Alice's
// conversation in the list and nothing open.
func narrowAlice(t *testing.T) *app {
	t.Helper()
	fake := newFakeDaemon().answer("messages.list", aliceMessages())
	current := driveFake(t, fake, statusMsg(status{LoggedIn: true, State: "connected", UserJID: me}), aliceChat())
	current.width = 50
	return current
}

func listShown(current *app) bool { return strings.Contains(current.View(), "Search chats") }
func chatShown(current *app) bool { return strings.Contains(current.View(), "‹") }

// Under 80 columns the window shows the list or the conversation, never both
// side by side, and esc goes back from the conversation to the list.
func TestANarrowWindowShowsOnePaneAtATime(t *testing.T) {
	current := narrowAlice(t)
	if !listShown(current) || chatShown(current) {
		t.Fatalf("a narrow window with nothing open should show the list alone:\n%s", current.View())
	}
	current = pump(t, current, press("enter"))
	if listShown(current) || !chatShown(current) || !strings.Contains(current.View(), "Alice Example") {
		t.Fatalf("opening a chat in a narrow window should show the conversation alone:\n%s", current.View())
	}
	// The first esc only leaves the message box; the conversation stays.
	current = pump(t, current, press("esc"))
	if !chatShown(current) {
		t.Fatalf("leaving the message box should keep the conversation on screen:\n%s", current.View())
	}
	current = pump(t, current, press("esc"))
	if !listShown(current) || chatShown(current) {
		t.Fatalf("esc from the conversation should go back to the list:\n%s", current.View())
	}
	if current.open.JID != alice {
		t.Fatalf("going back to the list closed the conversation: open is %q", current.open.JID)
	}
}

// The arrow at the left of the conversation's head, and the square beside it,
// go back to the list for a mouse or a finger.
func TestTheArrowInANarrowConversationGoesBackToTheList(t *testing.T) {
	// The terminal draws the window before the click lands on it.
	current := pump(t, narrowAlice(t), press("enter"), press("esc"))
	_ = current.View()
	current = pump(t, current, click(0, 1+headNameRow))
	if !listShown(current) {
		t.Fatalf("a click on the arrow should go back to the list:\n%s", current.View())
	}
	current = pump(t, current, press("enter"), press("esc"))
	_ = current.View()
	current = pump(t, current, click(squareWidth, 1))
	if !listShown(current) {
		t.Fatalf("a click on the square should go back to the list:\n%s", current.View())
	}
}

// A menu opened from the list is drawn in the conversation's pane, so a
// narrow window shows that pane while the menu is up.
func TestAMenuOpenedFromTheNarrowListIsShown(t *testing.T) {
	current := pump(t, narrowAlice(t), press("?"))
	if current.chooser == nil {
		t.Fatal("? did not open the keys")
	}
	if listShown(current) {
		t.Fatalf("the keys opened from the list should take the window:\n%s", current.View())
	}
	current = pump(t, current, press("esc"))
	if !listShown(current) {
		t.Fatalf("closing the keys should bring the list back:\n%s", current.View())
	}
}

// From 80 columns up the list and the conversation stay side by side.
func TestAWideWindowKeepsBothPanes(t *testing.T) {
	current := pump(t, narrowAlice(t), press("enter"), press("esc"))
	current.width = narrowWidth
	if !listShown(current) || !strings.Contains(current.View(), "see you there") {
		t.Fatalf("an 80-column window should show the list beside the conversation:\n%s", current.View())
	}
	if chatShown(current) {
		t.Fatalf("a wide window should not draw the back arrow:\n%s", current.View())
	}
}

// Every row of a narrow window fits it, with the list and with the
// conversation shown, down to a very small terminal.
func TestANarrowWindowStaysInsideItsWidth(t *testing.T) {
	list := narrowAlice(t)
	chat := pump(t, narrowAlice(t), press("enter"), press("esc"))
	for _, current := range []*app{list, chat} {
		for width := 20; width < narrowWidth; width++ {
			current.width = width
			view := current.View()
			for _, row := range strings.Split(view, "\n") {
				if got := ansi.StringWidth(row); got > width {
					t.Fatalf("a row is %d columns in a %d-column window: %q", got, width, row)
				}
			}
			if rows := strings.Count(view, "\n") + 1; rows != current.height {
				t.Fatalf("at %d columns the window was drawn %d rows tall, not %d", width, rows, current.height)
			}
		}
	}
}
