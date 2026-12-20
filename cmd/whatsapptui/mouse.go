package main

import (
	"fmt"
	"io"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// consoleMouse runs the window with the Linux console reporting clicks. The
// console ignores the mouse modes Bubble Tea asks for (1003 and 1006): it
// reports only in the old way, mode 1000, and only while gpm runs. Bubble Tea
// reads those reports too. The console has no wheel reports to give.
func consoleMouse(out io.Writer, term string, window func() error) error {
	if term != "linux" {
		return window()
	}
	fmt.Fprint(out, ansi.SetNormalMouseMode)
	defer fmt.Fprint(out, ansi.ResetNormalMouseMode)
	return window()
}

// hit is what one row of the conversation pane showed when it was drawn: a
// message, an item of a list being offered, or the message box.
type hit struct {
	message  int
	item     int
	composer bool
	// One of the message bar's rows, whose buttons are told apart by column.
	bar bool
	// The row of the conversation's head with its buttons.
	head bool
	// The row above the selected bubble that holds its reply tag, and the
	// message box's reply row, whose × drops the reply.
	tag, drop bool
	// A row of the conversation itself, which is between two bubbles when it
	// belongs to no message.
	line bool
}

var nothing = hit{message: -1, item: -1}

// hoverAfter is, for the mouse moving with no button held, the message it is
// then over, which carries the reply tag; moved is false for anything else.
// The rows between two bubbles belong to no message, and one of them holds the
// tag, so there the tag stays where it is: the mouse can reach it, and it does
// not jump back to the keys' bubble on the way from one bubble to the next.
func (a *app) hoverAfter(msg tea.MouseMsg) (hover string, moved bool) {
	if msg.Action != tea.MouseActionMotion || msg.Button != tea.MouseButtonNone {
		return "", false
	}
	listWidth, _, _ := a.layout()
	row := msg.Y - 1
	switch {
	case msg.X <= listWidth || row < 0 || row >= len(a.hits) || a.prompt != nil || a.chooser != nil || a.picker != nil:
		return "", true
	case a.hits[row].line && a.hits[row].message < 0:
		return a.hover, true
	case a.hits[row].message >= 0 && a.hits[row].message < len(a.messages):
		return a.messages[a.hits[row].message].ID, true
	}
	return "", true
}

// stillHover drops a move of the mouse that leaves the reply tag where it
// is. The mouse reports every cell it crosses, and each report the window
// takes is a whole frame drawn again: tens of milliseconds in a long
// conversation.
func stillHover(model tea.Model, msg tea.Msg) tea.Msg {
	if a, ok := model.(*app); ok {
		if mouse, ok := msg.(tea.MouseMsg); ok {
			if hover, moved := a.hoverAfter(mouse); moved && hover == a.hover {
				return nil
			}
		}
	}
	return msg
}

// mouse does with a click what the keys would do with the thing clicked on,
// and turns the wheel into moving up and down. A click on a conversation opens
// it, a click on a message puts the keys on it, a click on an item of a list
// chooses it, and a click on the message box starts typing.
func (a *app) mouse(msg tea.MouseMsg) tea.Cmd {
	listWidth, paneWidth, paneHeight := a.layout()
	// The title is the first row of the window, so the panes start on the
	// second.
	row := msg.Y - 1
	if hover, moved := a.hoverAfter(msg); moved {
		a.hover = hover
		return nil
	}
	if row < 0 || row >= paneHeight || a.prompt != nil {
		return nil
	}
	inList := msg.X < listWidth
	inPane := msg.X > listWidth
	// The emoji panel answers the mouse itself, by where it drew things.
	if a.picker != nil && a.chooser == nil {
		if !inPane {
			return nil
		}
		return a.pickerMouse(msg, row, msg.X-listWidth-1)
	}

	switch msg.Button {
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
		a.hover = ""
		step := tea.KeyMsg{Type: tea.KeyDown}
		if msg.Button == tea.MouseButtonWheelUp {
			step = tea.KeyMsg{Type: tea.KeyUp}
		}
		switch {
		case a.chooser != nil:
			return a.chooserKey(step)
		case inList:
			return a.chatsKey(step)
		case inPane && a.open.JID != "":
			return a.conversationKey(step)
		}
		return nil
	case tea.MouseButtonLeft:
		if msg.Action != tea.MouseActionPress {
			return nil
		}
		// A click anywhere but the search box takes the keys out of it.
		if a.finding && (!inList || row >= searchRows()) {
			a.finding = false
			a.find.Blur()
		}
	default:
		return nil
	}

	if a.chooser != nil {
		if inPane && row < len(a.hits) && a.hits[row].item >= 0 {
			a.chooser.cursor = a.hits[row].item
			return a.chooseHere()
		}
		return nil
	}
	if inList {
		// Above the conversations are the search box and the tabs, and below
		// them the account, whose [?] shows the keys. Each conversation is
		// several rows tall, and a click on any of them opens it; the rows
		// left over below the last whole one are nobody's.
		top, foot := a.listFrame(listWidth, paneHeight)
		switch {
		case row < searchRows() && top > 0:
			return a.startFinding()
		case row == searchRows() && top > 0:
			if tab := a.tabAt(msg.X); tab >= 0 {
				a.chooseTab(tab)
			}
			return nil
		case row < top:
			return nil
		case row >= paneHeight-foot:
			if row == paneHeight-foot+1+headNameRow && msg.X >= listWidth-1-len("[?]") && msg.X < listWidth-1 {
				return a.help()
			}
			return nil
		}
		shown := (row - top) / chatRowHeight
		at := a.chatTop + shown
		if shown >= chatsShown(paneHeight-top-foot) || at >= len(a.chats) {
			return nil
		}
		a.selected = at
		var left tea.Cmd
		if a.composing {
			left = a.leaveComposer()
		}
		return tea.Batch(left, a.openChat(a.chats[at]), a.enterComposer())
	}
	if !inPane || row >= len(a.hits) || a.open.JID == "" {
		return nil
	}
	column := msg.X - listWidth - 1
	switch shown := a.hits[row]; {
	case shown.head:
		switch a.headButton(msg.X-listWidth-1, paneWidth) {
		case "search":
			return a.startFinding()
		case "help":
			return a.help()
		}
		return nil
	case shown.tag && column >= a.tagFrom && column < a.tagTo:
		// The tag may be on the bubble under the mouse rather than the one
		// the keys are on; the keys go to the message it answers.
		a.cursor = a.tagFor
		return a.replyToSelected()
	case shown.composer:
		if shown.drop && dropButton(column, paneWidth) {
			a.dropAnswer()
			return nil
		}
		if shown.bar {
			switch a.barButton(msg.X-listWidth-1, paneWidth) {
			case "attach":
				return a.attachMenu()
			case "emoji":
				return a.openEmoji()
			case "send":
				return a.send()
			}
		}
		return a.enterComposer()
	case shown.message >= 0 && shown.message < len(a.messages):
		a.cursor = shown.message
		a.focus = paneConversation
		var left tea.Cmd
		if a.composing {
			left = a.leaveComposer()
		}
		// A click on a voice note plays it, and another stops it.
		if a.messages[shown.message].Kind == "audio" {
			return tea.Batch(left, a.openSelected())
		}
		return left
	}
	return nil
}
