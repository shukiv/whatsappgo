package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/shukiv/whatsappgo/internal/model"
)

// gpmEvent is a Gpm_Event as gpm writes it to a program, x and y counted from
// 1 (gpm.h: buttons, modifiers, vc, dx, dy, x, y, type, clicks, margin, wdx,
// wdy).
func gpmEvent(buttons byte, kind uint32, x, y, wheel int16) []byte {
	event := make([]byte, gpmEventSize)
	order := binary.NativeEndian
	event[0] = buttons
	order.PutUint16(event[8:], uint16(x))
	order.PutUint16(event[10:], uint16(y))
	order.PutUint32(event[12:], kind)
	order.PutUint16(event[26:], uint16(wheel))
	return event
}

// fakeGPM listens where gpm would and hands over each program that connects.
func fakeGPM(t *testing.T) (string, <-chan net.Conn) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gpmctl")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	conns := make(chan net.Conn, 4)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conns <- conn
		}
	}()
	return path, conns
}

// gpm is asked for the mouse on the window's console the way libgpm asks:
// presses, releases, drags and moves, none with Shift, Ctrl or Alt held, and
// moves passed on as well, so that gpm keeps drawing the pointer.
func TestGPMIsAskedForTheMouseOfThisConsole(t *testing.T) {
	path, conns := fakeGPM(t)
	conn, err := dialGPM(path, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	server := <-conns
	defer server.Close()
	server.SetReadDeadline(time.Now().Add(5 * time.Second))
	var request [16]byte
	if _, err := io.ReadFull(server, request[:]); err != nil {
		t.Fatal(err)
	}
	order := binary.NativeEndian
	got := [6]uint32{
		uint32(order.Uint16(request[0:])), uint32(order.Uint16(request[2:])),
		uint32(order.Uint16(request[4:])), uint32(order.Uint16(request[6:])),
		order.Uint32(request[8:]), order.Uint32(request[12:]),
	}
	// GPM_MOVE 1, GPM_DRAG 2, GPM_DOWN 4, GPM_UP 8 and GPM_HARD 256 in gpm.h.
	want := [6]uint32{1 | 2 | 4 | 8, 1 | 256, 0, 0, uint32(os.Getpid()), 3}
	if got != want {
		t.Fatalf("Gpm_Connect was %v, want %v", got, want)
	}
}

// Each event gpm reports reaches the window as Bubble Tea reports the mouse of
// a terminal emulator, counted from 0. The wheel comes with a move.
func TestGPMEventsReachTheWindow(t *testing.T) {
	var stream []byte
	for _, event := range [][]byte{
		gpmEvent(4, 4|16, 3, 5, 0),  // left button down, a single click
		gpmEvent(4, 8|16, 3, 5, 0),  // and up
		gpmEvent(1, 4, 10, 2, 0),    // right button down
		gpmEvent(2, 4, 1, 1, 0),     // middle button down
		gpmEvent(4, 2, 4, 5, 0),     // dragged with the left button held
		gpmEvent(0, 1, 7, 8, 1),     // wheel up
		gpmEvent(0, 1, 7, 8, -1),    // wheel down
		gpmEvent(0, 1, 9, 6, 0),     // the mouse moves
		gpmEvent(0, 512, 9, 6, 0),   // GPM_ENTER alone, nothing for the window
		gpmEvent(4, 4, 1, 1, 0)[:9], // and the connection ends mid-event
	} {
		stream = append(stream, event...)
	}
	var got []tea.MouseMsg
	readGPM(bytes.NewReader(stream), func(msg tea.Msg) { got = append(got, msg.(tea.MouseMsg)) })
	want := []tea.MouseMsg{
		{X: 2, Y: 4, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress},
		{X: 2, Y: 4, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease},
		{X: 9, Y: 1, Button: tea.MouseButtonRight, Action: tea.MouseActionPress},
		{X: 0, Y: 0, Button: tea.MouseButtonMiddle, Action: tea.MouseActionPress},
		{X: 3, Y: 4, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion},
		{X: 6, Y: 7, Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress},
		{X: 6, Y: 7, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress},
		{X: 8, Y: 5, Button: tea.MouseButtonNone, Action: tea.MouseActionMotion},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the window got\n%+v\nwant\n%+v", got, want)
	}
}

// On the Linux console the window gets gpm's mouse. With no gpm it runs on the
// keys alone, and gpm is not asked from a terminal emulator or from a console
// that is not a virtual one.
func TestTheLinuxConsoleTakesTheMouseFromGPM(t *testing.T) {
	path, conns := fakeGPM(t)
	oldSocket, oldNumber := gpmSocket, consoleNumber
	t.Cleanup(func() { gpmSocket, consoleNumber = oldSocket, oldNumber })
	gpmSocket = path
	consoleNumber = func() (int, bool) { return 2, true }

	got := make(chan tea.Msg, 1)
	err := consoleMouse("linux", func(msg tea.Msg) { got <- msg }, func() error {
		var server net.Conn
		select {
		case server = <-conns:
		case <-time.After(5 * time.Second):
			t.Error("gpm was not asked")
			return errors.New("window closed")
		}
		defer server.Close()
		if _, err := io.ReadFull(server, make([]byte, 16)); err != nil {
			t.Error(err)
		}
		server.Write(gpmEvent(4, 4|16, 2, 3, 0))
		select {
		case msg := <-got:
			mouse, _ := msg.(tea.MouseMsg)
			if mouse.X != 1 || mouse.Y != 2 || mouse.Button != tea.MouseButtonLeft || mouse.Action != tea.MouseActionPress {
				t.Errorf("the click reached the window as %+v", msg)
			}
		case <-time.After(5 * time.Second):
			t.Error("no click reached the window")
		}
		return errors.New("window closed")
	})
	if err == nil || err.Error() != "window closed" {
		t.Fatalf("the window ended with %v", err)
	}

	notAsked := func(why string) {
		t.Helper()
		select {
		case <-conns:
			t.Fatalf("gpm was asked %s", why)
		case <-time.After(100 * time.Millisecond):
		}
	}
	ran := false
	consoleMouse("xterm-256color", func(tea.Msg) {}, func() error { ran = true; return nil })
	notAsked("from a terminal emulator")
	consoleNumber = func() (int, bool) { return 0, false }
	consoleMouse("linux", func(tea.Msg) {}, func() error { return nil })
	notAsked("from outside a virtual console")

	consoleNumber = func() (int, bool) { return 2, true }
	gpmSocket = filepath.Join(t.TempDir(), "no-gpm")
	ranWithout := false
	if err := consoleMouse("linux", func(tea.Msg) {}, func() error { ranWithout = true; return nil }); err != nil || !ran || !ranWithout {
		t.Fatalf("without gpm the window ran %v (%v)", ranWithout, err)
	}
}

// The console the window is on comes from its device's name; gpm serves
// virtual consoles 1 to 63 only.
func TestTheConsoleNumberComesFromItsDevice(t *testing.T) {
	for tty, want := range map[string]int{
		"/dev/tty3": 3, "/dev/tty63": 63,
		"/dev/tty0": 0, "/dev/tty64": 0, "/dev/pts/3": 0, "/dev/ttyS0": 0, "/dev/tty3x": 0,
	} {
		vc, ok := vcOf(tty)
		if ok != (want != 0) || (ok && vc != want) {
			t.Errorf("%s gave %d %v, want %d", tty, vc, ok, want)
		}
	}
}

// A click gpm reports opens the conversation under it, from the bytes gpm
// sends to what the window does with them.
func TestAClickFromGPMOpensAConversation(t *testing.T) {
	bob := "972500000002@s.whatsapp.net"
	fake := newFakeDaemon().answer("messages.list", model.MessagePage{})
	current := driveFake(t, fake, chatsMsg([]model.Chat{
		{JID: alice, Title: "Alice Example"}, {JID: bob, Title: "Bob Example"}}))
	row := rowOf(t, current, "Bob Example")
	mouse, ok := gpmMouse([gpmEventSize]byte(gpmEvent(4, 4|16, 3, int16(row+1), 0)))
	if !ok || mouse.X != 2 || mouse.Y != row || mouse.Button != tea.MouseButtonLeft || mouse.Action != tea.MouseActionPress {
		t.Fatalf("gpm's click at 3,%d was read as %+v", row+1, mouse)
	}
	current = pump(t, current, mouse)
	if asked := fake.only(t, "messages.list"); asked.text("chat_jid") != bob {
		t.Fatalf("the click opened %v", asked.params)
	}
	if current.open.JID != bob {
		t.Fatal("Bob's conversation is not open")
	}
}
