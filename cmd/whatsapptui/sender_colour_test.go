package main

import (
	"strings"
	"testing"

	"github.com/muesli/termenv"

	"github.com/shukiv/whatsappgo/internal/model"
)

// In a group each writer's name has its own colour, the same one every time,
// so who said what can be followed at a glance (GitHub issue #48).
func TestEachWriterInAGroupHasTheirOwnColour(t *testing.T) {
	coloured(t)
	current := drive(t)
	bob := "972500000002@s.whatsapp.net"
	nameRow := func(sender, name string) string {
		return current.messageLines(model.Message{ID: name, SenderJID: sender, SenderName: name,
			Timestamp: noon, Kind: "text", Body: "hello"}, true, 60, false)[0]
	}
	// Alice's and Bob's addresses fall on the 8th and 3rd colours. The
	// terminal library writes them in its own rounding, so ask it how.
	written := func(hex string) string { return termenv.TrueColor.Color(hex).Sequence(false) }
	if row := nameRow(alice, "Alice Example"); !strings.Contains(row, written("#8A5A00")) {
		t.Fatalf("Alice's name is not in her colour: %q", row)
	}
	if row := nameRow(bob, "Bob Example"); !strings.Contains(row, written("#A84F00")) {
		t.Fatalf("Bob's name is not in his colour: %q", row)
	}
	if nameRow(alice, "Alice Example") != nameRow(alice, "Alice Example") {
		t.Fatal("Alice's name came out differently the second time")
	}
	// The desktop client picks the same way: its test checks this address
	// against the same colour, so a person looks alike in both.
	if senderColour("123456789012345@lid") != senderColours[8] {
		t.Fatal("the pick no longer matches the desktop client's")
	}
}
