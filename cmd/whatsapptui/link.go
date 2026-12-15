package main

import (
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/skip2/go-qrcode"

	"github.com/shukiv/whatsappgo/internal/rpc"
)

// Linking this computer to a phone, for a profile that has none yet: a QR
// code to scan, or a code to type on the phone, the same two ways the window
// offers. The daemon does the linking either way; this only shows it.

// linkState is how far linking has got.
type linkState struct {
	asked bool   // pairing.start has been sent
	qr    string // what the QR code on screen carries, from pairing.qr
	phone string // the code to type on the phone, from pairing.phone
	note  string // what the daemon last said about it
}

type (
	linkStartedMsg struct{ err error }
	phoneCodeMsg   struct {
		code string
		err  error
	}
)

// linking is whether the window shows the linking screen instead of the
// conversations: the daemon has said how the account is, and it has no phone.
func (a *app) linking() bool {
	return a.statusKnown && !a.status.LoggedIn
}

// startLinking asks the daemon for QR codes. They arrive as pairing.qr
// events, a new one every so often until one is scanned or they run out.
func (a *app) startLinking() tea.Cmd {
	return func() tea.Msg {
		err := a.daemon.call(a.ctx, "pairing.start", nil, nil)
		// The window may be linking this profile already. Its codes reach this
		// program as well, so there is nothing to report.
		if err != nil && strings.Contains(err.Error(), "already in progress") {
			err = nil
		}
		return linkStartedMsg{err}
	}
}

// phonePrompt asks for the number to link, which WhatsApp then sends a code
// for, to be typed on the phone instead of scanning.
func (a *app) phonePrompt() tea.Cmd {
	return a.type_("Link with which phone number?",
		"The whole number with its country code: 33612345678, or +33 6 12 34 56 78.", "",
		func(typed string) tea.Cmd {
			if strings.TrimSpace(typed) == "" {
				return nil
			}
			number, ok := phoneDigits(typed)
			if !ok {
				return func() tea.Msg {
					return failureMsg{errors.New("That is not a phone number: digits only, with the country code first.")}
				}
			}
			return func() tea.Msg {
				var answer struct {
					Code string `json:"code"`
				}
				err := a.daemon.call(a.ctx, "pairing.phone", map[string]any{"phone": number}, &answer)
				return phoneCodeMsg{code: answer.Code, err: err}
			}
		})
}

// phoneDigits takes a number as people write it and keeps its digits, which
// is all WhatsApp takes. Spaces, dashes, dots, brackets and a leading plus are
// how numbers are written; anything else is a mistake to point out, not to
// send. An international number has at most 15 digits.
func phoneDigits(typed string) (string, bool) {
	var digits strings.Builder
	for _, r := range strings.TrimSpace(typed) {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case strings.ContainsRune("+ -.()", r):
		default:
			return "", false
		}
	}
	if digits.Len() < 7 || digits.Len() > 15 {
		return "", false
	}
	return digits.String(), true
}

// linkKey handles the keys of the linking screen.
func (a *app) linkKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "q":
		return tea.Quit
	case "p":
		return a.phonePrompt()
	case "c":
		// Back to the QR code, asking for new ones if they ran out.
		a.link.phone, a.link.note = "", ""
		if a.link.qr == "" {
			a.link.asked = true
			return a.startLinking()
		}
	}
	return nil
}

// linkAnnouncement follows the daemon's news about linking.
func (a *app) linkAnnouncement(evt rpc.Event) {
	switch evt.Event {
	case "pairing.qr":
		var shown struct {
			Code string `json:"code"`
		}
		if eventData(evt, &shown) && shown.Code != "" {
			a.link.qr, a.link.note = shown.Code, ""
		}
	case "pairing.state":
		// Anything but a code or success ends the exchange: the codes ran out,
		// or WhatsApp turned this device down.
		var said struct {
			State string `json:"state"`
		}
		eventData(evt, &said)
		a.link.qr = ""
		switch {
		case a.link.phone != "":
			// The exchange the phone code belongs to is the one that ended:
			// when the QR codes run out WhatsApp drops the connection, and
			// the code goes with it.
			a.link.phone = ""
			a.link.note = "The phone code stopped working before it was typed. Press p for a new one."
		case said.State == "timeout":
			a.link.note = "The QR code expired. Press c for a new one."
		default:
			a.link.note = "Linking stopped (" + safeLine(said.State) + "). Press c to start again."
		}
	case "pairing.error":
		var about struct {
			Message string `json:"message"`
		}
		eventData(evt, &about)
		a.link.qr = ""
		a.link.note = "Linking failed: " + safeLine(about.Message) + ". Press c to start again."
	case "pairing.success":
		a.link.note = "Linked. Loading the conversations…"
	}
}

// linkingLines draws the linking screen across the whole window, since the
// QR code is wider than the conversation pane.
func (a *app) linkingLines(width, height int) string {
	if a.prompt != nil {
		return a.promptLines(width)
	}
	lines := []string{styleTitle.Render("Link this computer to your phone"), ""}
	switch {
	case a.link.phone != "":
		lines = append(lines,
			"On the phone, open WhatsApp > Linked devices > Link a device >",
			"Link with phone number instead, and type this code:",
			"",
			"    "+styleTitle.Render(safeLine(a.link.phone)),
			"",
			styleMuted.Render("c  show a QR code instead"))
	case a.link.qr != "":
		code := qrLines(a.link.qr)
		wide, tall := lipgloss.Width(code), lipgloss.Height(code)
		// The text around the code takes six rows, and the window's title and
		// key help two more, which is the size to ask the reader for.
		if wide > width || tall+6 > height {
			lines = append(lines,
				fmt.Sprintf("The QR code needs a window at least %d columns wide and %d rows tall.", wide, tall+8),
				"Make this one bigger, or link with a phone number instead.")
		} else {
			lines = append(lines, "On the phone, open WhatsApp > Linked devices > Link a device, and scan:", "", code)
		}
		lines = append(lines, "", styleMuted.Render("p  link with a phone number instead"))
	default:
		lines = append(lines, styleMuted.Render("Asking WhatsApp for a code…"),
			"", styleMuted.Render("p  link with a phone number instead"))
	}
	if a.link.note != "" {
		lines = append(lines, "", a.link.note)
	}
	return strings.Join(lines, "\n")
}

// qrLines draws a QR code with half blocks, two rows of it to a line of text.
// The colours are set rather than left to the terminal: a scanner reads dark
// squares on a light ground, and a dark terminal would draw them the other
// way round. A terminal with no colours gets the code drawn for its ground.
func qrLines(content string) string {
	code, err := qrcode.New(content, qrcode.Low)
	if err != nil {
		return "The QR code could not be drawn: " + safeLine(err.Error())
	}
	if lipgloss.ColorProfile() == termenv.Ascii {
		return strings.TrimRight(code.ToSmallString(!lipgloss.HasDarkBackground()), "\n")
	}
	dark := lipgloss.NewStyle().Foreground(lipgloss.Color("#000000")).Background(lipgloss.Color("#ffffff"))
	return dark.Render(strings.TrimRight(code.ToSmallString(true), "\n"))
}
