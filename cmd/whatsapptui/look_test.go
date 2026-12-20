package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/shukiv/whatsappgo/internal/model"
	"github.com/shukiv/whatsappgo/internal/rpc"
)

const (
	hikeGroup = "120363000000000009@g.us"
	bob       = "972500000002@s.whatsapp.net"
)

func threeChats() chatsMsg {
	return chatsMsg([]model.Chat{
		{JID: alice, Title: "Alice Example", UnreadCount: 2},
		{JID: hikeGroup, Title: "Weekend Hike", IsGroup: true},
		{JID: bob, Title: "Bob Example"},
	})
}

// listed is the names the list shows, top to bottom.
func listed(current *app) []string {
	names := make([]string, 0, len(current.chats))
	for _, chat := range current.chats {
		names = append(names, chat.Title)
	}
	return names
}

// The tabs above the list narrow it to the conversations with something
// waiting, or to the groups, by key or by a click, and All gives it back.
func TestTheTabsNarrowTheList(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	current := drive(t, threeChats())
	current.focus = paneChats
	for _, c := range []struct {
		key  string
		want string
	}{
		{"2", "Alice Example"},
		{"3", "Weekend Hike"},
		{"1", "Alice Example,Weekend Hike,Bob Example"},
	} {
		current = pump(t, current, press(c.key))
		if got := strings.Join(listed(current), ","); got != c.want {
			t.Fatalf("tab %s lists %q, wanted %q", c.key, got, c.want)
		}
	}
	// A list that arrives again is narrowed again.
	current = pump(t, current, press("3"), threeChats())
	if got := strings.Join(listed(current), ","); got != "Weekend Hike" {
		t.Fatalf("a list that arrived under the Groups tab lists %q", got)
	}
	tabs := searchRows() + 1
	labels := ansi.Strip(strings.Split(current.View(), "\n")[tabs])
	current = pump(t, current, click(ansi.StringWidth(labels[:strings.Index(labels, "Unread")])+1, tabs))
	if current.tab != tabUnread || strings.Join(listed(current), ",") != "Alice Example" {
		t.Fatalf("a click on Unread left tab %d listing %v", current.tab, listed(current))
	}
	if !strings.Contains(ansi.Strip(current.View()), "Alice Example") || strings.Contains(ansi.Strip(current.View()), "Bob Example") {
		t.Fatalf("the window does not draw the narrowed list:\n%s", ansi.Strip(current.View()))
	}
}

// The search box looks as it is typed into: every letter asks again, an
// answer to letters since typed over is dropped, enter opens what was found,
// and esc empties the box and gives the whole list back.
func TestTheSearchBoxFindsAsItIsTypedInto(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	fake := newFakeDaemon().answer("chats.search", []model.Chat{{JID: bob, Title: "Bob Example"}})
	current := driveFake(t, fake, threeChats())
	current = pump(t, current, click(4, 2))
	if !current.finding {
		t.Fatal("a click on the search box did not put the keys in it")
	}
	current = pump(t, current, typed("bo"))
	if asked := fake.only(t, "chats.search"); asked.text("query") != "bo" {
		t.Fatalf("the box looked for %q", asked.text("query"))
	}
	if got := strings.Join(listed(current), ","); got != "Bob Example" {
		t.Fatalf("the list shows %q while looking for bo", got)
	}
	if row := ansi.Strip(strings.Split(current.View(), "\n")[2]); !strings.Contains(row, "bo") {
		t.Fatalf("the box does not show what is typed: %q", row)
	}
	// What was found for fewer letters arrives late, and is not shown.
	current = pump(t, current, foundChatsMsg{query: "b", chats: []model.Chat{{JID: alice, Title: "Alice Example"}}})
	if got := strings.Join(listed(current), ","); got != "Bob Example" {
		t.Fatalf("a late answer replaced the list: %q", got)
	}
	fake.answer("messages.list", model.MessagePage{})
	current = pump(t, current, press("enter"))
	if current.open.JID != bob || current.finding {
		t.Fatalf("enter in the box opened %q, finding %v", current.open.JID, current.finding)
	}
	if !strings.Contains(ansi.Strip(current.View()), "bo") {
		t.Fatal("the box forgot what was looked for once a conversation was opened")
	}
	fake.forget()
	// Out of the message box first: while writing, / is part of the message.
	current = pump(t, current, press("esc"), press("/"), press("esc"))
	if current.finding || current.query != "" || len(fake.calls("chats.list")) != 1 {
		t.Fatalf("esc left the box finding %v with %q, and asked for the list %d times",
			current.finding, current.query, len(fake.calls("chats.list")))
	}
}

// The line under a group's name says how many are in it and who, with this
// account last as You.
func TestAGroupSaysWhoIsInIt(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	fake := newFakeDaemon().answer("messages.list", model.MessagePage{}).
		answer("group.info", model.GroupInfo{JID: hikeGroup, CanSend: true, ParticipantCount: 3,
			Participants: []model.GroupMember{{JID: "me", Name: "Dana Levi", IsSelf: true},
				{JID: alice, Name: "Alice Example"}, {JID: bob, Phone: "972500000002"}}})
	current := driveFake(t, fake, threeChats(), press("j"), press("enter"))
	if current.open.JID != hikeGroup {
		t.Fatalf("the group did not open: %q", current.open.JID)
	}
	head := ansi.Strip(strings.Join(current.conversationHead(60), "\n"))
	if !strings.Contains(head, "Weekend Hike") || !strings.Contains(head, "3 members · Alice, +972500000002, You") {
		t.Fatalf("the head of the group says:\n%s", head)
	}
}

// The line under a person's name says when they were last there, and Online
// while they are; the window asks to be told when they come and go.
func TestAPersonSaysWhenTheyWereLastThere(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	seen := time.Now().Add(-time.Hour).Truncate(time.Minute)
	fake := newFakeDaemon().answer("messages.list", model.MessagePage{}).
		answer("chat.info", model.ChatInfo{Chat: model.Chat{JID: alice}, LastSeen: seen.UnixMilli()})
	current := driveFake(t, fake, threeChats(), press("enter"))
	if asked := fake.only(t, "contact.presence.subscribe"); asked.text("chat_jid") != alice {
		t.Fatalf("the window asked to follow %q", asked.text("chat_jid"))
	}
	head := ansi.Strip(strings.Join(current.conversationHead(60), "\n"))
	want := "Last seen today at " + seen.Format("15:04")
	if seen.Day() != time.Now().Day() {
		want = "Last seen yesterday at " + seen.Format("15:04")
	}
	if !strings.Contains(head, want) {
		t.Fatalf("the head does not say %q:\n%s", want, head)
	}
	current = pump(t, current, eventMsg(rpc.Event{Event: "contact.presence",
		Data: map[string]any{"jid": alice, "unavailable": false, "last_seen": 0}}))
	if head := ansi.Strip(strings.Join(current.conversationHead(60), "\n")); !strings.Contains(head, "Online") {
		t.Fatalf("the head does not say Online:\n%s", head)
	}
	// Somebody else coming online says nothing about this conversation.
	current.online = false
	current = pump(t, current, eventMsg(rpc.Event{Event: "contact.presence",
		Data: map[string]any{"jid": bob, "unavailable": false}}))
	if current.online {
		t.Fatal("another person coming online put Online under Alice's name")
	}
}

// The head's / Search puts the keys in the search box, and its [?] shows the
// keys.
func TestTheHeadsButtonsSearchAndShowTheKeys(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	current := openAlice(t, newFakeDaemon(), aliceMessages())
	listWidth, _, _ := current.layout()
	row := rowOf(t, current, headSearch)
	line := ansi.Strip(strings.Split(current.View(), "\n")[row])
	search := ansi.StringWidth(line[:strings.Index(line, headSearch)])
	current = pump(t, current, click(search+2, row))
	if !current.finding || current.focus != paneChats {
		t.Fatal("the head's / Search did not put the keys in the search box")
	}
	current = pump(t, current, press("esc"))
	help := ansi.StringWidth(line[:strings.Index(line, headHelp)])
	current = pump(t, current, click(help+1, row))
	if current.chooser == nil || current.chooser.title != "Keys" {
		t.Fatalf("the head's [?] did not show the keys (list ends at %d)", listWidth)
	}
}

// Every cell of the window is laid on a ground of the look's own, light or
// dark: no word or space is left on whatever the terminal's own is.
func TestEveryCellOfTheWindowIsPainted(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	coloured(t)
	for _, dark := range []bool{false, true} {
		lipgloss.SetHasDarkBackground(dark)
		current := openAlice(t, newFakeDaemon(), aliceMessages())
		current = pump(t, current, connectedAs("Dana Levi"), press("r"))
		for y, row := range strings.Split(current.View(), "\n") {
			for _, piece := range strings.Split(row, "\x1b[0m") {
				piece = strings.ReplaceAll(strings.ReplaceAll(piece, lrm, ""), ansi.ResetStyle, "")
				if piece != "" && !strings.Contains(piece, "48;2;") {
					t.Fatalf("row %d (dark %v) has a stretch with no ground: %q in\n%q", y, dark, piece, row)
				}
			}
		}
	}
}

// The keys at the foot are named the way the bar writes them, in blue with
// what they do after them; the key that quits is red. They spread across the
// bar when there is room.
func TestTheKeysAtTheFootAreNamedAndColoured(t *testing.T) {
	coloured(t)
	for key, want := range map[string]string{"enter": "Enter", "esc": "Esc", "ctrl+o": "Ctrl+O", "i": "i",
		"j/k": "j/k", "1-3": "1-3", "A": "A", "/": "/"} {
		if got := keyName(key); got != want {
			t.Fatalf("keyName(%q) = %q, wanted %q", key, got, want)
		}
	}
	bar := keyHints(80, "enter send · ctrl+o attach · q quit")
	shown := ansi.Strip(bar)
	if !strings.HasPrefix(shown, " Enter Send") || !strings.HasSuffix(shown, "q Quit") || ansi.StringWidth(shown) != 79 {
		t.Fatalf("the keys read %q (%d cells)", shown, ansi.StringWidth(shown))
	}
	if !strings.Contains(bar, termenv.TrueColor.Color("#0A5FA3").Sequence(false)) ||
		!strings.Contains(bar, termenv.TrueColor.Color("#C62828").Sequence(false)) {
		t.Fatalf("the keys are not blue with the quit key red: %q", bar)
	}
	if narrow := ansi.Strip(keyHints(20, "enter send · ctrl+o attach · q quit")); !strings.Contains(narrow, "Send  Ctrl+O") {
		t.Fatalf("keys with no room to spread are not close together: %q", narrow)
	}
}

// Only one box has the keys. Opening what the search box found hands them to
// the message box, and the search box takes them back from it.
func TestOnlyOneBoxHasTheKeys(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	fake := newFakeDaemon().answer("chats.search", []model.Chat{{JID: bob, Title: "Bob Example"}}).
		answer("messages.list", model.MessagePage{})
	current := driveFake(t, fake, threeChats())
	current = pump(t, current, click(4, 2), typed("bo"))
	current = pump(t, current, click(4, rowOf(t, current, "Bob Example")), typed("hi"))
	if current.open.JID != bob || current.finding || current.input.Value() != "hi" || current.find.Value() != "bo" {
		t.Fatalf("after opening what was found, finding %v, the message box has %q and the search box %q",
			current.finding, current.input.Value(), current.find.Value())
	}
	row := rowOf(t, current, headSearch)
	line := ansi.Strip(strings.Split(current.View(), "\n")[row])
	current = pump(t, current, click(ansi.StringWidth(line[:strings.Index(line, headSearch)])+2, row))
	if !current.finding || current.composing {
		t.Fatalf("the head's / Search left finding %v and writing %v", current.finding, current.composing)
	}
	current = pump(t, current, press("esc"), press("j"))
	if current.input.Value() != "hi" || current.composing {
		t.Fatalf("a key after the search box went into the message box: %q", current.input.Value())
	}
}

// Reactions that do not fit beside the clock take a row of their own rather
// than going missing.
func TestReactionsThatDoNotFitTakeARowOfTheirOwn(t *testing.T) {
	current := drive(t)
	var reactions []model.Reaction
	for _, emoji := range []string{"👍", "😂", "🙏", "🎉", "🔥", "😮", "😢"} {
		reactions = append(reactions, model.Reaction{Emoji: emoji, SenderJID: alice})
	}
	lines := current.messageLines(model.Message{ID: "r1", FromMe: true, Timestamp: noon, Kind: "text", Body: "hi",
		ReadAt: noon, Edited: true, ForwardingScore: 1, Starred: true, Reactions: reactions}, false, 80, false)
	shown := ansi.Strip(strings.Join(lines, "\n"))
	for _, reaction := range reactions {
		if !strings.Contains(shown, reaction.Emoji) {
			t.Fatalf("the reaction %s went missing:\n%s", reaction.Emoji, shown)
		}
	}
	if last := ansi.Strip(lines[len(lines)-1]); strings.Contains(last, "👍") || !strings.Contains(last, "edited") {
		t.Fatalf("the last row is %q, not the clock and the marks alone", last)
	}
}

// The reactions on a bubble read as the design has them: each emoji with its
// count apart from it, and room between one emoji and the next.
func TestReactionsHaveRoomBetweenThem(t *testing.T) {
	got := reactionLine(model.Message{Reactions: []model.Reaction{
		{Emoji: "👍", SenderJID: alice}, {Emoji: "👍", SenderJID: "972500000003@s.whatsapp.net"}, {Emoji: "🙌", SenderJID: alice}}})
	if got != "👍 2  🙌" {
		t.Fatalf("the reactions read %q", got)
	}
	// And they stand a row off the words above them.
	lines := drive(t).messageLines(model.Message{ID: "r2", Timestamp: noon, Kind: "text", Body: "hi",
		Reactions: []model.Reaction{{Emoji: "👍", SenderJID: alice}}}, false, 80, false)
	shown := make([]string, len(lines))
	for at, line := range lines {
		shown[at] = strings.Trim(ansi.Strip(line), " ▏")
	}
	if len(shown) != 3 || shown[0] != "hi" || shown[1] != "" || !strings.HasPrefix(shown[2], "👍") {
		t.Fatalf("the reactions are not a row below the words: %q", shown)
	}
}

// A name that is only spaces of one kind or another is no name: nothing in
// the list or under a group's name falls over on it.
func TestANameOfSpacesIsNoName(t *testing.T) {
	for _, name := range []string{"", "   ", "\u00a0", "\u2003\u3000", "\u200d"} {
		if got := firstWord(name); strings.TrimSpace(got) != got || (got != "" && strings.Fields(got) == nil) {
			t.Fatalf("firstWord(%q) = %q", name, got)
		}
		preview := chatPreview(model.Chat{JID: hikeGroup, IsGroup: true, LastMessagePreview: "hi",
			LastMessageSenderName: name, LastMessageSenderJID: "972501234567@s.whatsapp.net"})
		if !strings.HasSuffix(preview, ": hi") {
			t.Fatalf("a writer named %q reads as %q", name, preview)
		}
		_ = memberLine(model.GroupInfo{ParticipantCount: 1, Participants: []model.GroupMember{{Name: name}}})
	}
	if got := firstWord("\u3000Dana Levi"); got != "Dana" {
		t.Fatalf("firstWord of a name after a wide space is %q", got)
	}
}

// The row the keys are on in the list has a mark beside it, which shows where
// a terminal has no colours to tint it with.
func TestTheListRowTheKeysAreOnIsMarked(t *testing.T) {
	current := drive(t, threeChats())
	current.focus = paneChats
	current = pump(t, current, press("j"))
	rows := current.chatRow(current.chats[1], 1, 40, time.Now())
	if !strings.HasPrefix(ansi.Strip(rows[headNameRow]), "›") {
		t.Fatalf("the row the keys are on has no mark: %q", ansi.Strip(rows[headNameRow]))
	}
	for _, at := range []int{0, 2} {
		if strings.Contains(ansi.Strip(rows[at]), "›") {
			t.Fatalf("the mark is on more than the name's row: %q", ansi.Strip(rows[at]))
		}
	}
	if other := ansi.Strip(current.chatRow(current.chats[0], 0, 40, time.Now())[headNameRow]); strings.HasPrefix(other, "›") {
		t.Fatalf("a row the keys are not on is marked: %q", other)
	}
}

// screenRow is the row of the window, without its colours, that has text in
// it, and where on that row the text starts.
func screenRow(t *testing.T, current *app, text string) (row string, x, y int) {
	t.Helper()
	for y, row := range strings.Split(ansi.Strip(current.View()), "\n") {
		if at := strings.Index(row, text); at >= 0 {
			return row, ansi.StringWidth(row[:at]), y
		}
	}
	t.Fatalf("%q is not on screen:\n%s", text, ansi.Strip(current.View()))
	return "", 0, 0
}

// The bubble the keys are on carries a "↩ Reply" tag at its top right, as the
// design has on the bubble under the mouse, and a click on it starts a reply
// to that message. While writing it is not there.
func TestTheSelectedBubbleHasAReplyTag(t *testing.T) {
	current := openAlice(t, newFakeDaemon(), aliceMessages())
	if got := strings.Count(ansi.Strip(current.View()), "↩ Reply"); got != 1 {
		t.Fatalf("%d reply tags, wanted one on the bubble the keys are on:\n%s", got, ansi.Strip(current.View()))
	}
	_, x, y := screenRow(t, current, "↩ Reply")
	current = pump(t, current, click(x+2, y))
	if current.replyTo != "m1" || !current.composing {
		t.Fatalf("a click on the tag did not start a reply to m1: %q, writing %v", current.replyTo, current.composing)
	}
	if strings.Contains(ansi.Strip(current.View()), "↩ Reply") {
		t.Fatal("the tag stays while writing")
	}
}

// The reply tag follows the mouse, as the design's does: over another bubble
// it is on that one, it stays while the mouse goes up onto it, and a click
// answers that message. With the mouse on no bubble, or after a key, it is
// back on the bubble the keys are on. While writing it shows only under the
// mouse.
func TestTheReplyTagFollowsTheMouse(t *testing.T) {
	current := openAlice(t, newFakeDaemon(), aliceMessages())
	tagAt := func(want int) (x, y int) {
		t.Helper()
		if got := strings.Count(ansi.Strip(current.View()), "↩ Reply"); got != want {
			t.Fatalf("%d reply tags, wanted %d:\n%s", got, want, ansi.Strip(current.View()))
		}
		if want == 0 {
			return 0, 0
		}
		_, x, y = screenRow(t, current, "↩ Reply")
		return x, y
	}
	_, m2x, m2y := screenRow(t, current, "on my way")
	_, _, m1y := screenRow(t, current, "see you there")

	current = pump(t, current, move(m2x, m2y))
	x, y := tagAt(1)
	if y != m2y-1 {
		t.Fatalf("the tag is on row %d, not above the bubble under the mouse on row %d", y, m2y)
	}
	// A move that leaves the tag where it is never reaches the window, which
	// would draw everything again for it; one onto another bubble does, and
	// so does a click.
	_, _, m3y := screenRow(t, current, "I am outside")
	if stillHover(current, move(m2x+1, m2y)) != nil || stillHover(current, move(x+2, y)) != nil {
		t.Fatal("a move within the bubble under the mouse, or onto its tag, is passed on")
	}
	if stillHover(current, move(m2x, m3y)) == nil || stillHover(current, click(m2x, m2y)) == nil {
		t.Fatal("a move onto another bubble, or a click, is dropped")
	}
	current = pump(t, current, move(x+2, y))
	if x2, y2 := tagAt(1); x2 != x || y2 != y {
		t.Fatalf("the tag moved from %d,%d to %d,%d as the mouse went onto it", x, y, x2, y2)
	}
	current = pump(t, current, move(1, m2y))
	if _, y := tagAt(1); y != m1y-1 {
		t.Fatalf("with the mouse on the list the tag is on row %d, not above the keys' bubble on row %d", y, m1y)
	}
	current = pump(t, current, move(m2x, m2y))
	tagAt(1)
	current = pump(t, current, press("g"))
	if _, y := tagAt(1); y != m1y-1 {
		t.Fatalf("after a key the tag is on row %d, not above the keys' bubble on row %d", y, m1y)
	}
	current = pump(t, current, move(m2x, m2y))
	tagAt(1)
	current = pump(t, current, wheel(m2x, m2y, true))
	if _, y := tagAt(1); y != m1y-1 {
		t.Fatalf("after the wheel the tag is on row %d, not above the keys' bubble on row %d", y, m1y)
	}

	current = pump(t, current, move(m2x, m2y))
	x, y = tagAt(1)
	current = pump(t, current, move(x+2, y))
	tagAt(1)
	current = pump(t, current, click(x+2, y))
	if current.replyTo != "m2" || !current.composing {
		t.Fatalf("a click on the tag over m2 started a reply to %q, writing %v", current.replyTo, current.composing)
	}

	_, m3x, m3y := screenRow(t, current, "I am outside")
	current = pump(t, current, move(m3x, m3y))
	tagAt(1)
	current = pump(t, current, move(1, m3y))
	tagAt(0)
}

// With the keys' bubble held at the top of the window, the tag going to the
// bubble under the mouse leaves every message where it was, and so does the
// mouse crossing the rows between two bubbles, where the tag stays put.
func TestTheMessagesStayStillAsTheTagFollowsTheMouse(t *testing.T) {
	page := model.MessagePage{}
	for i := range 30 {
		page.Messages = append(page.Messages, model.Message{ID: fmt.Sprintf("p%02d", i), ChatJID: alice,
			SenderJID: alice, SenderName: "Alice Example", FromMe: i%2 == 1, Timestamp: noon + int64(i)*60_000,
			Kind: "text", Body: fmt.Sprintf("message %02d", i)})
	}
	current := openAlice(t, newFakeDaemon(), page)
	current = pump(t, current, press("j"), press("j"), press("j"))
	view := ansi.Strip(current.View())
	top := current.top
	if top == 0 || strings.Count(view, "↩ Reply") != 1 {
		t.Fatalf("the keys' bubble is not held below the top of the conversation (top %d):\n%s", top, view)
	}
	_, x, y := screenRow(t, current, "message 05")
	current = pump(t, current, move(x, y))
	current.View()
	if current.top != top || current.tagFor != 5 {
		t.Fatalf("the mouse on message 05 moved the window from %d to %d, tag on %d", top, current.top, current.tagFor)
	}
	for row, shown := range current.hits {
		if shown.line && shown.message < 0 && !shown.tag {
			current = pump(t, current, move(x, row+1))
			current.View()
			if current.top != top || current.tagFor != 5 {
				t.Fatalf("the mouse between two bubbles moved the window from %d to %d, tag on %d", top, current.top, current.tagFor)
			}
			return
		}
	}
	t.Fatal("no row between two bubbles is on screen")
}

// While a message is being changed no reply tag is offered, not even under
// the mouse: a reply started then would send the changed words as the answer.
func TestNoReplyTagWhileChangingAMessage(t *testing.T) {
	current := openAlice(t, newFakeDaemon(), aliceMessages())
	current = pump(t, current, press("j"), press("e"))
	if current.editing != "m2" {
		t.Fatalf("not changing m2 but %q", current.editing)
	}
	_, x, y := screenRow(t, current, "see you there")
	current = pump(t, current, move(x, y))
	if view := ansi.Strip(current.View()); strings.Contains(view, "↩ Reply") {
		t.Fatalf("a reply tag is offered while m2 is being changed:\n%s", view)
	}
}

// The reply row says who wrote the message and what it said, and its × drops
// the reply but keeps what was typed, as the design's does; esc does the same.
// A change that is dropped takes its wording with it, since that was the old
// message's.
func TestTheReplyRowsCrossDropsTheReply(t *testing.T) {
	current := openAlice(t, newFakeDaemon(), aliceMessages())
	current = pump(t, current, press("r"), typed("on it"))
	row, _, y := screenRow(t, current, "▎↩ Alice Example  see you there")
	if !strings.HasSuffix(strings.TrimRight(row, " \u200e"), "× │") {
		t.Fatalf("the reply row does not end in its ×: %q", row)
	}
	for _, line := range strings.Split(current.View(), "\n") {
		if ansi.StringWidth(line) != current.width {
			t.Fatalf("a row is %d cells in a window of %d: %q", ansi.StringWidth(line), current.width, ansi.Strip(line))
		}
	}
	current = pump(t, current, click(ansi.StringWidth(row[:strings.LastIndex(row, "×")]), y))
	if current.replyTo != "" || current.input.Value() != "on it" || !current.composing {
		t.Fatalf("the × left the reply %q and the box %q", current.replyTo, current.input.Value())
	}
	current = pump(t, current, press("esc"), press("r"), typed(" now"), press("esc"))
	if current.replyTo != "" || current.input.Value() != "on it now" {
		t.Fatalf("esc left the reply %q and the box %q", current.replyTo, current.input.Value())
	}
	current = pump(t, current, press("esc"), press("j"), press("e"))
	if current.editing != "m2" {
		t.Fatalf("not changing m2 but %q", current.editing)
	}
	current = pump(t, current, press("esc"))
	if current.editing != "" || current.input.Value() != "" {
		t.Fatalf("a dropped change left %q in the box", current.input.Value())
	}

	current = pump(t, current, press("esc"), press("k"), press("r"))
	plain = true
	t.Cleanup(func() { plain = false })
	screenRow(t, current, "| replying: Alice Example  see you there")
	if !strings.Contains(ansi.Strip(current.View()), " x │") {
		t.Fatalf("a plain terminal has no x to drop the reply:\n%s", ansi.Strip(current.View()))
	}
}

// A message that was read and changed reads "✓✓ · edited", as one that
// arrived and was changed does; the blue of the ticks says it was read.
func TestReadAndEditedMarksReadAlike(t *testing.T) {
	coloured(t)
	lines := drive(t).messageLines(model.Message{ID: "e1", FromMe: true, Timestamp: noon, Kind: "text", Body: "hi",
		ReadAt: noon, Edited: true}, false, 80, false)
	if last := ansi.Strip(lines[len(lines)-1]); !strings.Contains(last, "✓✓ · edited") {
		t.Fatalf("the marks read %q", last)
	}
}
