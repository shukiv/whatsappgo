package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/skip2/go-qrcode"

	"github.com/shukiv/whatsappgo/internal/rpc"
)

// What a WhatsApp QR code carries is about this long: a reference from the
// server and three keys, comma separated.
var linkCode = "2@" + strings.Repeat("Ab3dEf6hIj", 9) + "," + strings.Repeat("k", 43) + "=," +
	strings.Repeat("m", 43) + "=," + strings.Repeat("n", 43) + "="

var unlinked = statusMsg(status{LoggedIn: false, State: "disconnected"})

// A profile with no phone opens on the linking screen and asks WhatsApp for a
// QR code at once, as the window does. Over ssh there is no window to link
// it from.
func TestAProfileWithNoPhoneShowsAQRCodeToScan(t *testing.T) {
	fake := newFakeDaemon()
	current := driveFake(t, fake, unlinked)
	fake.only(t, "pairing.start")
	if !current.linking() || !strings.Contains(current.View(), "Asking WhatsApp for a code") {
		t.Fatalf("an unlinked profile did not open on the linking screen:\n%s", current.View())
	}

	current.width, current.height = 120, 50
	current = pump(t, current, eventMsg(rpc.Event{Event: "pairing.qr", Data: map[string]any{"code": linkCode}}))
	view := current.View()
	if !strings.Contains(view, "scan") || !strings.ContainsAny(view, "▀▄█") {
		t.Fatalf("the QR code was not drawn:\n%s", view)
	}
	if !strings.Contains(current.hints(), "p phone number") || !strings.Contains(ansi.Strip(view), "p Phone number") {
		t.Fatalf("the footer does not offer the other way to link:\n%s", view)
	}
}

// A window too small for the code says how big it has to be, rather than
// drawing a code cut off at the edge that no phone can read.
func TestAQRCodeTooBigForTheWindowSaysSo(t *testing.T) {
	current := driveFake(t, newFakeDaemon(), unlinked,
		eventMsg(rpc.Event{Event: "pairing.qr", Data: map[string]any{"code": linkCode}}))
	view := current.View()
	if !strings.Contains(view, "needs a window at least") || strings.ContainsAny(view, "▀▄█") {
		t.Fatalf("a 90x24 window drew a code that does not fit:\n%s", view)
	}
	// A window of the size asked for does draw it.
	var wide, tall int
	if _, err := fmt.Sscanf(view[strings.Index(view, "at least"):], "at least %d columns wide and %d rows tall", &wide, &tall); err != nil {
		t.Fatal(err)
	}
	current.width, current.height = wide, tall
	if view := current.View(); !strings.ContainsAny(view, "▀▄█") {
		t.Fatalf("a %dx%d window, the size asked for, did not draw the code:\n%s", wide, tall, view)
	}
}

// The code is drawn dark on light whatever the terminal's own colours, and
// each character stands for the two squares above each other that it shows.
// Reading the drawing back gives the code's own squares, which is what a
// phone needs to read it.
func TestTheQRCodeIsDrawnDarkOnLight(t *testing.T) {
	before := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(before) })

	drawn := qrLines(linkCode)
	if !strings.Contains(drawn, "38;2;0;0;0") || !strings.Contains(drawn, "48;2;255;255;255") {
		t.Fatalf("the code is not set black on white: %q", drawn[:min(80, len(drawn))])
	}
	code, err := qrcode.New(linkCode, qrcode.Low)
	if err != nil {
		t.Fatal(err)
	}
	squares := code.Bitmap()
	rows := strings.Split(ansi.Strip(drawn), "\n")
	t.Logf("a code of %d characters draws %d columns by %d rows", len(linkCode), ansi.StringWidth(rows[0]), len(rows))
	shown := map[[2]bool]rune{{true, true}: '█', {true, false}: '▀', {false, true}: '▄', {false, false}: ' '}
	for y, row := range rows {
		for x, drawnAs := range []rune(row) {
			top, bottom := squares[2*y][x], 2*y+1 < len(squares) && squares[2*y+1][x]
			if want := shown[[2]bool{top, bottom}]; drawnAs != want {
				t.Fatalf("row %d column %d is %q; the squares there are dark %v above and %v below", y, x, drawnAs, top, bottom)
			}
		}
	}
}

// Linking by phone number: the number as people write it is sent as digits,
// and the code WhatsApp gives for it is shown to be typed on the phone.
func TestLinkingWithAPhoneNumberShowsTheCodeToType(t *testing.T) {
	fake := newFakeDaemon().answer("pairing.phone", map[string]string{"code": "ABCD-EFGH"})
	current := driveFake(t, fake, unlinked, press("p"), press("+33 6 12-34 56 78"), press("enter"))
	if got := fake.only(t, "pairing.phone").text("phone"); got != "33612345678" {
		t.Fatalf("the number was sent as %q", got)
	}
	view := current.View()
	if !strings.Contains(view, "ABCD-EFGH") || !strings.Contains(view, "Link with phone number instead") {
		t.Fatalf("the code to type was not shown:\n%s", view)
	}
}

// Something that is not a phone number is pointed out, not sent to WhatsApp.
func TestSomethingThatIsNotANumberIsNotSent(t *testing.T) {
	fake := newFakeDaemon()
	current := driveFake(t, fake, unlinked, press("p"), press("call me"), press("enter"))
	if asked := fake.calls("pairing.phone"); len(asked) != 0 {
		t.Fatalf("%q was sent as a phone number", asked[0].text("phone"))
	}
	if !strings.Contains(current.View(), "not a phone number") {
		t.Fatalf("the mistake was not pointed out:\n%s", current.View())
	}
}

func TestPhoneDigits(t *testing.T) {
	for typed, want := range map[string]string{
		"33612345678":         "33612345678",
		"+33 6 12 34 56 78":   "33612345678",
		"+1 (555) 123-4567":   "15551234567",
		" 972.50.123.4567 ":   "972501234567",
		"12345":               "",
		"1234567890123456":    "",
		"33612345678; rm -rf": "",
		"٣٣٦١٢٣٤٥٦٧٨":         "",
	} {
		got, ok := phoneDigits(typed)
		if got != want || ok != (want != "") {
			t.Errorf("phoneDigits(%q) = %q, %v; want %q", typed, got, ok, want)
		}
	}
}

// Codes run out after a while. The screen says so, and c asks for new ones.
func TestAnExpiredQRCodeCanBeRenewed(t *testing.T) {
	fake := newFakeDaemon()
	current := driveFake(t, fake, unlinked,
		eventMsg(rpc.Event{Event: "pairing.qr", Data: map[string]any{"code": linkCode}}),
		eventMsg(rpc.Event{Event: "pairing.state", Data: map[string]any{"state": "timeout"}}))
	if !strings.Contains(current.View(), "expired") {
		t.Fatalf("an expired code was not reported:\n%s", current.View())
	}
	fake.forget()
	pump(t, current, press("c"))
	fake.only(t, "pairing.start")
}

// Once the phone has linked, the conversations it brings are read and the
// usual window takes over.
func TestLinkingEndsInTheConversations(t *testing.T) {
	fake := newFakeDaemon()
	current := driveFake(t, fake, unlinked)
	fake.forget()
	current = pump(t, current, eventMsg(rpc.Event{Event: "pairing.success"}),
		statusMsg(status{LoggedIn: true, State: "connected", UserName: "Mat"}))
	if current.linking() {
		t.Fatalf("the linking screen stayed up after linking:\n%s", current.View())
	}
	if len(fake.calls("chats.list")) == 0 {
		t.Fatalf("the conversations were not read after linking: %v", fake.calls(""))
	}
}

// A phone code belongs to the exchange the QR codes started. When they run
// out, WhatsApp drops the connection and the code stops working, so the
// screen stops showing it and offers a new one.
func TestAPhoneCodeThatStoppedWorkingIsTakenAway(t *testing.T) {
	fake := newFakeDaemon().answer("pairing.phone", map[string]string{"code": "ABCD-EFGH"})
	current := driveFake(t, fake, unlinked, press("p"), press("33612345678"), press("enter"),
		eventMsg(rpc.Event{Event: "pairing.state", Data: map[string]any{"state": "timeout"}}))
	view := current.View()
	if strings.Contains(view, "ABCD-EFGH") || !strings.Contains(view, "Press p for a new one") {
		t.Fatalf("a dead phone code is still shown:\n%s", view)
	}
}

// A profile that already has a phone - started over ssh, with no window -
// opens on its conversations and never asks to link again.
func TestALinkedProfileNeverAsksToLink(t *testing.T) {
	fake := newFakeDaemon()
	current := driveFake(t, fake, statusMsg(status{LoggedIn: true, State: "connecting"}))
	if current.linking() || len(fake.calls("pairing.start")) != 0 {
		t.Fatalf("a linked profile was asked to link: %v", fake.calls(""))
	}
}
