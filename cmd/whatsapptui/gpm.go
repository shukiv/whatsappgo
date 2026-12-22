package main

import (
	"encoding/binary"
	"io"
	"net"
	"os"
	"regexp"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"
)

// On the Linux console the mouse belongs to gpm. The console reports no mouse
// to a program whatever mode it is asked for, because gpm never has the
// kernel send such reports. A program gets the mouse by connecting to gpm's
// socket, as libgpm does; this does the same without the C library.

// gpmSocket is where gpm listens for programs (GPM_NODE_CTL in gpm.h).
var gpmSocket = "/dev/gpmctl"

// The event types and buttons of gpm.h.
const (
	gpmMove = 1
	gpmDrag = 2
	gpmDown = 4
	gpmUp   = 8
	gpmHard = 256

	gpmButtonRight  = 1
	gpmButtonMiddle = 2
	gpmButtonLeft   = 4
)

// gpmEventSize is sizeof(Gpm_Event): two bytes and six shorts, three ints,
// and the two shorts of the wheels.
const gpmEventSize = 28

// consoleMouse runs the window with gpm's mouse sent to it on the Linux
// console. With no gpm to connect to, the window has the keys only.
func consoleMouse(term string, send func(tea.Msg), window func() error) error {
	if term != "linux" {
		return window()
	}
	vc, ok := consoleNumber()
	if !ok {
		return window()
	}
	conn, err := dialGPM(gpmSocket, vc)
	if err != nil {
		return window()
	}
	defer conn.Close()
	go readGPM(conn, send)
	return window()
}

var virtualConsole = regexp.MustCompile(`^/dev/tty([0-9]+)$`)

// consoleNumber is the virtual console the window is on, found from the
// terminal behind its input or output, as libgpm finds it.
var consoleNumber = func() (int, bool) {
	for _, fd := range []string{"0", "1", "2"} {
		if name, err := os.Readlink("/proc/self/fd/" + fd); err == nil {
			if vc, ok := vcOf(name); ok {
				return vc, true
			}
		}
	}
	return 0, false
}

// vcOf is the number of a virtual console's device. tty0 is whichever
// console is in front rather than one a program sits on, and gpm takes no
// number above 63.
func vcOf(tty string) (int, bool) {
	match := virtualConsole.FindStringSubmatch(tty)
	if match == nil {
		return 0, false
	}
	vc, err := strconv.Atoi(match[1])
	return vc, err == nil && vc >= 1 && vc <= 63
}

// dialGPM connects to gpm and asks for the mouse on console vc: presses,
// releases, drags and moves (the wheel comes with a move), with no Shift,
// Ctrl or Alt held, so that a click with Shift still selects text as gpm
// does. Moves go on to gpm as well, which keeps drawing the pointer.
func dialGPM(path string, vc int) (net.Conn, error) {
	conn, err := net.Dial("unix", path)
	if err != nil {
		return nil, err
	}
	// Gpm_Connect: eventMask, defaultMask, minMod and maxMod as unsigned
	// shorts, then pid and vc as ints, in the machine's own byte order.
	var request [16]byte
	order := binary.NativeEndian
	order.PutUint16(request[0:], gpmMove|gpmDrag|gpmDown|gpmUp)
	order.PutUint16(request[2:], gpmMove|gpmHard)
	order.PutUint32(request[8:], uint32(os.Getpid()))
	order.PutUint32(request[12:], uint32(vc))
	if _, err := conn.Write(request[:]); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// readGPM sends the window each mouse event gpm reports, until the
// connection closes.
func readGPM(r io.Reader, send func(tea.Msg)) {
	var event [gpmEventSize]byte
	for {
		if _, err := io.ReadFull(r, event[:]); err != nil {
			return
		}
		if msg, ok := gpmMouse(event); ok {
			send(msg)
		}
	}
}

// gpmMouse is a Gpm_Event as Bubble Tea reports the mouse of a terminal
// emulator: columns and rows count from 0, where gpm counts from 1.
func gpmMouse(event [gpmEventSize]byte) (tea.MouseMsg, bool) {
	order := binary.NativeEndian
	x := int(int16(order.Uint16(event[8:])))
	y := int(int16(order.Uint16(event[10:])))
	kind := order.Uint32(event[12:])
	wheel := int16(order.Uint16(event[26:]))
	msg := tea.MouseMsg{X: x - 1, Y: y - 1, Button: gpmButton(event[0])}
	switch {
	case kind&gpmDown != 0:
		msg.Action = tea.MouseActionPress
	case kind&gpmUp != 0:
		msg.Action = tea.MouseActionRelease
	case kind&gpmDrag != 0:
		msg.Action = tea.MouseActionMotion
	case kind&gpmMove != 0 && wheel > 0:
		msg.Action, msg.Button = tea.MouseActionPress, tea.MouseButtonWheelUp
	case kind&gpmMove != 0 && wheel < 0:
		msg.Action, msg.Button = tea.MouseActionPress, tea.MouseButtonWheelDown
	case kind&gpmMove != 0:
		msg.Action = tea.MouseActionMotion
	default:
		return tea.MouseMsg{}, false
	}
	return msg, true
}

func gpmButton(buttons byte) tea.MouseButton {
	switch {
	case buttons&gpmButtonLeft != 0:
		return tea.MouseButtonLeft
	case buttons&gpmButtonMiddle != 0:
		return tea.MouseButtonMiddle
	case buttons&gpmButtonRight != 0:
		return tea.MouseButtonRight
	}
	return tea.MouseButtonNone
}
