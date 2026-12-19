package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/shukiv/whatsappgo/internal/model"
)

// drawsBeyondPlain is the first character in a view that a plain terminal
// cannot draw: a direction mark, a braille dot, or a picture of the message
// bar.
func drawsBeyondPlain(view string) rune {
	for _, r := range view {
		if r == '\u200e' || (r >= 0x2800 && r <= 0x28ff) || strings.ContainsRune("📎🙂➤🎤▄▀▏▕▎❯☺↵▰⌕●↩✎", r) {
			return r
		}
	}
	return 0
}

// In TWin and the Linux console the window draws with what their fonts have.
// An older TWin shows each direction mark as a box and gives it a cell, which
// pushed every row past the edge; neither has the half blocks of the squares,
// nor the pictures of the message box. Every row still fits the terminal, and
// the squares keep their initials.
func TestAPlainTerminalGetsNoMarksNorBraille(t *testing.T) {
	fake := newFakeDaemon().answer("messages.list", aliceMessages())
	chats := chatsMsg([]model.Chat{{JID: alice, Title: "Alice Example", UnreadCount: 2},
		{JID: "972500000003@s.whatsapp.net", Title: "Bob Example", LastMessagePreview: "Audio", LastMessageDuration: 42}})
	current := driveFake(t, fake, chats, press("enter"), typed("hi"))
	if drawsBeyondPlain(current.View()) == 0 {
		t.Fatal("an ordinary terminal lost its marks or discs, so this test checks nothing")
	}

	plain = true
	t.Cleanup(func() { plain = false })
	view := current.View()
	if r := drawsBeyondPlain(view); r != 0 {
		t.Fatalf("a plain terminal is given %U:\n%s", r, view)
	}
	for at, line := range strings.Split(view, "\n") {
		if cells := ansi.StringWidth(line); cells > current.width {
			t.Fatalf("row %d is %d cells in a terminal %d wide:\n%s", at, cells, current.width, view)
		}
	}
	if !strings.Contains(ansi.Strip(view), " AE ") || !strings.Contains(ansi.Strip(view), " [+] :)  Send ") ||
		!strings.Contains(ansi.Strip(view), "voice 0:42") || !strings.Contains(ansi.Strip(view), " > hi") {
		t.Fatalf("the square lost its initials or the box its buttons:\n%s", view)
	}
}

// TWin says so in TWDISPLAY, whatever it puts in TERM; the Linux console is
// TERM=linux.
func TestPlainTerminals(t *testing.T) {
	for _, each := range []struct {
		env  map[string]string
		want bool
	}{
		{map[string]string{"TWDISPLAY": ":0", "TERM": "xterm-256color"}, true},
		{map[string]string{"TERM": "linux"}, true},
		{map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor"}, false},
		{map[string]string{}, false},
	} {
		if got := plainTerminal(func(name string) string { return each.env[name] }); got != each.want {
			t.Errorf("%v: plain %v, want %v", each.env, got, each.want)
		}
	}
}
