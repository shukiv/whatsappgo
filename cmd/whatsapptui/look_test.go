package main

import (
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
