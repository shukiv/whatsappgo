package main

import (
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/shukiv/whatsappgo/internal/model"
)

// How long after the last keystroke the other person is told that somebody is
// typing. The desktop client waits the same 700ms, so neither client reports a
// single letter as it is struck.
const typingSettles = 700 * time.Millisecond

// typingMsg is a settled pause, carrying the keystroke it was started for so
// that only the last one counts.
type typingMsg int

func newComposer() textinput.Model {
	input := textinput.New()
	input.Prompt = "› "
	input.Placeholder = "Type a message"
	input.CharLimit = 4096
	return input
}

// enterComposer puts the keyboard in the message box. Opening a conversation
// does this, which is what the desktop client does: clicking a conversation in
// the sidebar leaves the cursor in the message box, ready to answer.
func (a *app) enterComposer() tea.Cmd {
	a.focus = paneConversation
	// The search box lets go of the keys; what was looked for stays in it.
	a.finding = false
	a.find.Blur()
	if a.onlyAdmins {
		return nil
	}
	a.composing = true
	return a.input.Focus()
}

// leaveComposer gives the keyboard back to the conversation, and takes back
// what was said about typing: somebody who stopped to read is not typing.
func (a *app) leaveComposer() tea.Cmd {
	a.composing = false
	a.input.Blur()
	return a.reportTyping(false)
}

func (a *app) composerKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "enter":
		return a.send()
	case "esc":
		// The first press drops what the message was going to be a reply to
		// or a change of; the second gives the keyboard back.
		if a.replyTo != "" || a.editing != "" {
			a.dropAnswer()
			return nil
		}
		return a.leaveComposer()
	case "tab":
		left := a.leaveComposer()
		a.focus = paneChats
		return left
	case "ctrl+o":
		return a.attachMenu()
	case "ctrl+g":
		return a.openEmoji()
	}
	var moved tea.Cmd
	a.input, moved = a.input.Update(msg)
	return tea.Batch(moved, a.noteTyping())
}

// noteTyping starts the wait after a keystroke. Each keystroke starts its own,
// and only the last one to be started reports anything, so a pause is a pause
// in the typing rather than in one key.
func (a *app) noteTyping() tea.Cmd {
	a.typingToken++
	token := a.typingToken
	return tea.Tick(typingSettles, func(time.Time) tea.Msg { return typingMsg(token) })
}

// reportTyping tells the conversation whether somebody here is typing, and
// says so only when the answer has changed. Nothing is reported for a channel,
// which has nobody to tell, or before a conversation is open.
func (a *app) reportTyping(typing bool) tea.Cmd {
	if a.open.JID == "" || strings.HasSuffix(a.open.JID, "@newsletter") {
		a.typing = false
		return nil
	}
	if a.typing == typing {
		return nil
	}
	a.typing = typing
	return a.quiet("chat.typing", map[string]any{"chat_jid": a.open.JID, "typing": typing})
}

// sendingMsg is whether this account may send in a group: not where only
// the group's admins send and it is not one of them. It carries who is in the
// group too, for the line under its name.
type sendingMsg struct {
	generation int
	chat       string
	canSend    bool
	members    string
}

// askSending asks the daemon about a group: whether this account may send in
// it, and who is in it. Any other conversation, and a group whose answer does
// not come, keeps its box.
func (a *app) askSending(chat string, generation int) tea.Cmd {
	if !strings.HasSuffix(chat, "@g.us") {
		return nil
	}
	return func() tea.Msg {
		// The outer field wins over the group's own, so an answer that says
		// nothing about sending is told apart from one that says no.
		var info struct {
			model.GroupInfo
			CanSend *bool `json:"can_send"`
		}
		if err := a.daemon.call(a.ctx, "group.info", map[string]any{"chat_jid": chat}, &info); err != nil {
			return nil
		}
		return sendingMsg{generation: generation, chat: chat, canSend: info.CanSend == nil || *info.CanSend,
			members: memberLine(info.GroupInfo)}
	}
}

// memberLine is who is in a group, as the line under its name says it: how
// many, then their first names, with this account last as "You".
func memberLine(info model.GroupInfo) string {
	count := max(info.ParticipantCount, len(info.Participants))
	if count == 0 {
		return ""
	}
	names := make([]string, 0, len(info.Participants))
	self := false
	for _, member := range info.Participants {
		if member.IsSelf {
			self = true
			continue
		}
		name := firstWord(member.Name)
		switch {
		case name != "":
		case member.Phone != "":
			name = "+" + safeLine(member.Phone)
		default:
			continue
		}
		names = append(names, name)
	}
	if self {
		names = append(names, "You")
	}
	line := plural(count, "member", "members")
	if len(names) > 0 {
		line += " · " + strings.Join(names, ", ")
	}
	return line
}

// sending takes the answer for the conversation it was asked for. A group
// where only admins send loses its box; what was written in it stays, for
// when the group lets everybody send again.
func (a *app) sending(msg sendingMsg) tea.Cmd {
	if msg.generation != a.generation || msg.chat != a.open.JID {
		return nil
	}
	a.onlyAdmins = !msg.canSend
	a.members = msg.members
	if !a.onlyAdmins || !a.composing {
		return nil
	}
	return a.leaveComposer()
}

// send is enter in the message box: a new message, an answer to one, or a
// change to one already sent.
func (a *app) send() tea.Cmd {
	text := strings.TrimSpace(a.input.Value())
	if text == "" || a.open.JID == "" {
		// An empty box is not a message. The desktop client sends nothing
		// here either.
		return nil
	}
	chat, generation := a.open.JID, a.generation
	if edited := a.editing; edited != "" {
		a.input.SetValue("")
		a.editing, a.replyTo = "", ""
		return tea.Batch(a.reportTyping(false), func() tea.Msg {
			if err := a.daemon.call(a.ctx, "message.edit", map[string]any{
				"chat_jid": chat, "message_id": edited, "text": text}, nil); err != nil {
				return failureMsg{err}
			}
			// The daemon announces the change, and that announcement is what
			// puts the new wording on screen, in both clients.
			return nil
		})
	}
	params := map[string]any{"chat_jid": chat, "text": text, "reply_to": a.replyTo}
	// The preview goes only when the page it was resolved for is still named
	// in the message, which is the check the window makes too.
	if a.preview.URL != "" && strings.Contains(text, a.preview.URL) {
		params["link_preview"] = a.preview
	}
	a.input.SetValue("")
	a.replyTo = ""
	a.previewFor, a.preview = "", model.LinkPreview{}
	return tea.Batch(a.reportTyping(false), func() tea.Msg {
		var sent model.Message
		if err := a.daemon.call(a.ctx, "message.send", params, &sent); err != nil {
			return failureMsg{err}
		}
		return oneMessageMsg{generation: generation, chat: chat, message: sent}
	})
}

// replyToSelected starts an answer to the message the keyboard is on.
func (a *app) replyToSelected() tea.Cmd {
	message, ok := a.selectedMessage()
	if !ok || message.Revoked || a.onlyAdmins {
		return nil
	}
	a.replyTo, a.editing = message.ID, ""
	return a.enterComposer()
}

// editSelected starts a change to a message sent from here. Only one of ours
// can be changed, and not one that has been deleted.
func (a *app) editSelected() tea.Cmd {
	message, ok := a.selectedMessage()
	if !ok || !message.FromMe || message.Revoked || a.onlyAdmins {
		return nil
	}
	a.editing, a.replyTo = message.ID, ""
	a.input.SetValue(editableText(message.Body))
	a.input.CursorEnd()
	return a.enterComposer()
}

// composerLines are the rows at the foot of the conversation: what the message
// will answer or change, and the box itself.
func (a *app) composerLines(width int) (rows []string, bar int) {
	a.answerRow = -1
	if a.onlyAdmins {
		said := styleMuted.Render(fitLine("Only admins can send messages.", width))
		return []string{"", lipgloss.PlaceHorizontal(width, lipgloss.Center, said), ""}, -1
	}
	frame := lipgloss.NewStyle().Foreground(colourBarLine)
	if a.composing {
		frame = frame.Foreground(colourBrand)
	}
	inner := max(barLeft+barRight, width-4)
	edge := func(left, right string) string {
		return " " + frame.Render(left+strings.Repeat("─", inner)+right)
	}
	side := frame.Render("│")
	rows = []string{edge("┌", "┐")}
	box := lipgloss.NewStyle().Background(colourBar)
	if a.preview.Title != "" || a.preview.URL != "" {
		shown := safeLine(a.preview.Title)
		if shown == "" {
			shown = safeLine(a.preview.URL)
		}
		line := box.Foreground(colourMuted).Render(" " + fitLine("link: "+shown, inner-2))
		rows = append(rows, " "+side+painted(line, inner, colourBar, colourText)+side)
	}
	if a.editing != "" || a.replyTo != "" {
		// The message it replies to, or the one being changed: who wrote it
		// in green, then what it said, and at the right an × that drops it.
		about, mark := a.replyTo, picture("▎↩ ", "| replying: ")
		if a.editing != "" {
			about, mark = a.editing, picture("▎✎ ", "| changing: ")
		}
		who, said := a.quotedParts(about)
		answer := lipgloss.NewStyle().Background(colourAnswer)
		room := max(0, inner-ansi.StringWidth(mark)-dropWidth)
		who = fitLine(who, room)
		said = fitLine(said, max(0, room-ansi.StringWidth(who)-2))
		line := answer.Foreground(colourBrand).Render(mark) + answer.Foreground(colourBrand).Bold(true).Render(who)
		if said != "" {
			line += answer.Render("  ") + answer.Foreground(colourText).Render(said)
		}
		line += spread(answer, inner-ansi.StringWidth(line)-dropWidth) +
			answer.Foreground(colourMuted).Render(" "+picture("×", "x")+" ")
		a.answerRow = len(rows)
		rows = append(rows, " "+side+painted(line, inner, colourAnswer, colourText)+side)
	}
	words := a.composerBar(inner)
	for _, row := range words {
		rows = append(rows, " "+side+row+side)
	}
	bar = len(rows) - 1
	return append(rows, edge("└", "┘")), bar
}

// dropWidth is the room the reply row gives its × at the right: " × ".
const dropWidth = 3

// dropButton says whether a column of the pane is on the reply row's ×.
func dropButton(column, width int) bool {
	inner := max(barLeft+barRight, width-4)
	return column >= inner-1 && column <= inner+1
}

// dropAnswer stops the message being a reply or a change. Words typed for a
// reply stay in the box, as the design's × leaves them; for a change the box
// held the old wording, so that goes.
func (a *app) dropAnswer() {
	if a.editing != "" {
		a.input.SetValue("")
	}
	a.replyTo, a.editing = "", ""
}

// The message box's row: the prompt on the left, the words in the middle, and
// on the right the buttons that attach, put in an emoji, and send.
const (
	barLeft  = 5 // " │ ❯ "
	barRight = 17
)

// barButtons are the buttons at the right of the box's last row.
func barButtons() (attach, emoji, send string) {
	return "[+]", picture("☺", ":)"), picture("Send ↵", "Send")
}

// composerBar is the box's rows of words, each inner cells wide; the last of
// them holds the buttons. One row grows to as many as three as the words do.
func (a *app) composerBar(inner int) []string {
	box := lipgloss.NewStyle().Background(colourBar)
	attach, emoji, send := barButtons()
	buttons := box.Render(" ") + box.Foreground(colourKey).Render(attach) + box.Render(" ") +
		box.Foreground(colourKey).Render(emoji) + box.Render("  ") +
		box.Foreground(colourBrand).Bold(true).Render(send) + box.Render(" ")
	room := max(4, inner-3-ansi.StringWidth(buttons))
	words := inputRows(a.input.Value(), a.input.Position(), room, 3, a.input.Placeholder, a.composing, box)
	rows := make([]string, len(words))
	for at, row := range words {
		prompt, end := spread(box, 3), spread(box, ansi.StringWidth(buttons))
		if at == 0 {
			prompt = box.Render(" ") + box.Foreground(colourBrand).Bold(true).Render(picture("❯", ">")) + box.Render(" ")
		}
		if at == len(words)-1 {
			end = buttons
		}
		rows[at] = prompt + row + spread(box, room-ansi.StringWidth(row)) + end
	}
	return rows
}

// barButton is what a click on a column of the box's last row reaches.
func (a *app) barButton(column, width int) string {
	attach, emoji, send := barButtons()
	inner := max(barLeft+barRight, width-4)
	// The buttons end a space before the box's right side, which is the
	// pane's last column but one.
	sendAt := 2 + inner - 1 - ansi.StringWidth(send)
	emojiAt := sendAt - 2 - ansi.StringWidth(emoji)
	attachAt := emojiAt - 1 - ansi.StringWidth(attach)
	switch {
	case column >= attachAt && column < attachAt+ansi.StringWidth(attach):
		return "attach"
	case column >= emojiAt && column < emojiAt+ansi.StringWidth(emoji):
		return "emoji"
	case column >= sendAt && column < sendAt+ansi.StringWidth(send):
		return "send"
	}
	return "words"
}

// quoted names a message the way the box above it refers to one.
func (a *app) quoted(id string) string {
	who, said := a.quotedParts(id)
	if who == "" {
		return said
	}
	return who + ": " + said
}

// quotedParts is quoted in its two parts: who wrote the message, and what it
// said. A message no longer in the page has no writer to name.
func (a *app) quotedParts(id string) (who, said string) {
	at := a.indexOf(id)
	if at < 0 {
		return "", "a message"
	}
	message := a.messages[at]
	who = "You"
	if !message.FromMe {
		if who = safeLine(pick(message.SenderContact != "", message.SenderContact, message.SenderName)); who == "" {
			who = safeLine(shortJID(message.SenderJID))
		}
	}
	if said = safeLine(messageBody(message)); said == "" {
		said = "a message"
	}
	return who, said
}
