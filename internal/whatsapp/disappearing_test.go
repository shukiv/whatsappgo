package whatsapp

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	waEvents "go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/shukiv/whatsappgo/internal/gateway"
	"github.com/shukiv/whatsappgo/internal/model"
	localstore "github.com/shukiv/whatsappgo/internal/store"
)

// In a timed chat every message carries the timer, whatever it holds, or the
// other side's app keeps it for ever.
func TestWithExpirationMarksEveryKindOfContent(t *testing.T) {
	text := &waE2E.Message{Conversation: proto.String("hello")}
	withExpiration(text, 86400, 1700)
	if text.Conversation != nil || text.GetExtendedTextMessage().GetText() != "hello" ||
		text.GetExtendedTextMessage().GetContextInfo().GetExpiration() != 86400 ||
		text.GetExtendedTextMessage().GetContextInfo().GetEphemeralSettingTimestamp() != 1700 {
		t.Fatalf("plain text was not marked: %v", text)
	}
	quoted := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("re"),
		ContextInfo: &waE2E.ContextInfo{StanzaID: proto.String("quoted")}}}
	withExpiration(quoted, 604800, 0)
	if info := quoted.GetExtendedTextMessage().GetContextInfo(); info.GetStanzaID() != "quoted" || info.GetExpiration() != 604800 || info.EphemeralSettingTimestamp != nil {
		t.Fatalf("a reply lost its quote or was not marked: %v", info)
	}
	picture := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String("look")}}
	withExpiration(picture, 7776000, 0)
	if picture.GetImageMessage().GetContextInfo().GetExpiration() != 7776000 {
		t.Fatalf("a picture was not marked: %v", picture)
	}
	viewOnce := &waE2E.Message{ViewOnceMessage: &waE2E.FutureProofMessage{Message: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{}}}}
	withExpiration(viewOnce, 86400, 0)
	if viewOnce.GetViewOnceMessage().GetMessage().GetImageMessage().GetContextInfo().GetExpiration() != 86400 {
		t.Fatalf("a view-once picture was not marked: %v", viewOnce)
	}
	poll := &waE2E.Message{PollCreationMessageV3: &waE2E.PollCreationMessage{Name: proto.String("Lunch?")}}
	withExpiration(poll, 86400, 0)
	if poll.GetPollCreationMessageV3().GetContextInfo().GetExpiration() != 86400 {
		t.Fatalf("a poll was not marked: %v", poll)
	}
	untimed := &waE2E.Message{Conversation: proto.String("hello")}
	withExpiration(untimed, 0, 1700)
	if untimed.GetConversation() != "hello" || untimed.ExtendedTextMessage != nil {
		t.Fatalf("a chat without a timer changed the message: %v", untimed)
	}
	if info := messageContextInfo(&waE2E.Message{ImageMessage: &waE2E.ImageMessage{}}, false); info != nil {
		t.Fatalf("reading made a context: %v", info)
	}
}

// The chat's timer follows what either person sets, as their apps report
// it, and a member of a group cannot set the group's with a message.
func TestChatTimerFollowsTheNewerChange(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	c := &Client{store: st, baseCtx: ctx, subs: make(map[uint64]func(gateway.Event))}
	var updates []string
	c.Subscribe(func(evt gateway.Event) {
		if evt.Name == "chat.updated" {
			data, _ := evt.Data.(map[string]any)
			updates = append(updates, data["jid"].(string))
		}
	})
	person := types.NewJID("15550000001", types.DefaultUserServer)
	group := types.NewJID("120363000000000001", types.GroupServer)
	sentAt := int64(0)
	change := func(chat types.JID, id string, seconds uint32, setAt int64) {
		sent := setAt
		if sentAt != 0 {
			sent = sentAt
		}
		c.handleMessage(&waEvents.Message{
			Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: chat, Sender: person}, ID: types.MessageID(id), Timestamp: time.Unix(sent, 0)},
			Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
				Type: waE2E.ProtocolMessage_EPHEMERAL_SETTING.Enum(), EphemeralExpiration: proto.Uint32(seconds),
				EphemeralSettingTimestamp: proto.Int64(setAt),
			}},
		})
	}
	kept := func(chat types.JID) int64 {
		seconds, _, err := st.ChatDisappearing(ctx, chat.String())
		if err != nil {
			t.Fatal(err)
		}
		return seconds
	}
	change(person, "on", 86400, 1000)
	change(person, "late-off", 0, 900)
	change(group, "member", 604800, 1000)
	if kept(person) != 86400 || kept(group) != 0 || len(updates) != 1 || updates[0] != person.String() {
		t.Fatalf("after the changes: person %d, group %d, updates %v", kept(person), kept(group), updates)
	}
	// A message set under a newer timer brings it along; this one was sent
	// from the account's phone, so nothing is notified.
	c.handleMessage(&waEvents.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: person, Sender: types.NewJID("15550000099", types.DefaultUserServer), IsFromMe: true},
			ID: "timed", Timestamp: time.Unix(2100, 0)},
		Message: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("hi"),
			ContextInfo: &waE2E.ContextInfo{Expiration: proto.Uint32(604800), EphemeralSettingTimestamp: proto.Int64(2000)}}},
	})
	if kept(person) != 604800 {
		t.Fatalf("a message under a newer timer left the chat at %d", kept(person))
	}
	// A setting stamped later than its message cannot lock the timer: it
	// counts as set when the message was sent, so a later change still wins.
	sentAt = 4000
	change(person, "ahead", 86400, 1<<40)
	if seconds, setAt, _ := st.ChatDisappearing(ctx, person.String()); seconds != 86400 || setAt != 4000 {
		t.Fatalf("a setting from the future was kept as %d set at %d", seconds, setAt)
	}
	sentAt = 0
	change(person, "later", 0, 5000)
	change(person, "absurd", 1<<31, 6000)
	if kept(person) != 0 {
		t.Fatalf("after a later change and an absurd one the chat is at %d", kept(person))
	}
	// The group's own change event is the group's word.
	c.handleEvent(&waEvents.GroupInfo{JID: group, Timestamp: time.Unix(3000, 0),
		Ephemeral: &types.GroupEphemeral{IsEphemeral: true, DisappearingTimer: 86400}})
	if kept(group) != 86400 {
		t.Fatalf("the group's change left it at %d", kept(group))
	}
}

// Each change shows as a notice in the chat, as in WhatsApp's apps: not
// unread, named by its writer, once however often it is reported.
func TestTimerChangesLeaveANotice(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	c := &Client{store: st, baseCtx: ctx, subs: make(map[uint64]func(gateway.Event))}
	person := types.NewJID("15550000001", types.DefaultUserServer)
	group := types.NewJID("120363000000000001", types.GroupServer)
	change := func(id string, seconds uint32, setAt int64) {
		c.handleMessage(&waEvents.Message{
			Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: person, Sender: person}, ID: types.MessageID(id), Timestamp: time.Unix(setAt, 0)},
			Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
				Type: waE2E.ProtocolMessage_EPHEMERAL_SETTING.Enum(), EphemeralExpiration: proto.Uint32(seconds),
				EphemeralSettingTimestamp: proto.Int64(setAt),
			}},
		})
	}
	change("on", 86400, 1000)
	change("on", 86400, 1000) // the same message again
	change("stale", 0, 900)
	change("off", 0, 1100)
	page, err := st.ListMessages(ctx, person.String(), 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	var notices []string
	for _, m := range page.Messages {
		notices = append(notices, fmt.Sprintf("%s:%s:%d:%s", m.ID, m.Kind, m.TimerSeconds, m.SenderJID))
	}
	if fmt.Sprint(notices) != "[off:timer:0:15550000001@s.whatsapp.net on:timer:86400:15550000001@s.whatsapp.net]" &&
		fmt.Sprint(notices) != "[on:timer:86400:15550000001@s.whatsapp.net off:timer:0:15550000001@s.whatsapp.net]" {
		t.Fatalf("the chat's notices: %v", notices)
	}
	chat, err := st.GetChat(ctx, person.String())
	if err != nil {
		t.Fatal(err)
	}
	if chat.UnreadCount != 0 || chat.LastMessagePreview != "Disappearing messages were turned off" {
		t.Fatalf("after the notices the chat reads %q with %d unread", chat.LastMessagePreview, chat.UnreadCount)
	}
	by := types.NewJID("15550000003", types.DefaultUserServer)
	c.handleEvent(&waEvents.GroupInfo{JID: group, Sender: &by, Timestamp: time.Unix(3000, 0),
		Ephemeral: &types.GroupEphemeral{IsEphemeral: true, DisappearingTimer: 604800}})
	page, err = st.ListMessages(ctx, group.String(), 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 || page.Messages[0].Kind != "timer" || page.Messages[0].TimerSeconds != 604800 ||
		page.Messages[0].SenderJID != by.String() || page.Messages[0].FromMe {
		t.Fatalf("the group's notice: %+v", page.Messages)
	}
}

// A timer notice is this app's own note. It is never written over a message
// that has its ID (a change message's ID is chosen by whoever sends it), never
// quoted, never the anchor WhatsApp is given for a chat, and never unread.
func TestATimerNoticeNeverStandsForAMessage(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	c := &Client{store: st, baseCtx: ctx, subs: make(map[uint64]func(gateway.Event))}
	person := types.NewJID("15550000001", types.DefaultUserServer)
	for _, m := range []model.Message{
		{ID: "own-1", SenderJID: "15550000099@s.whatsapp.net", FromMe: true, Timestamp: 500_000, Status: "read"},
		{ID: "read-1", SenderJID: person.String(), Timestamp: 1_200_000, Status: "read"},
		{ID: "in-1", SenderJID: person.String(), Timestamp: 1_300_000, Status: "received"},
	} {
		m.ChatJID, m.Kind, m.Body = person.String(), "text", "words"
		if err := st.UpsertMessage(ctx, m, "", false); err != nil {
			t.Fatal(err)
		}
	}
	change := func(id string, seconds uint32, setAt int64) {
		c.handleMessage(&waEvents.Message{
			Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: person, Sender: person}, ID: types.MessageID(id), Timestamp: time.Unix(setAt, 0)},
			Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
				Type: waE2E.ProtocolMessage_EPHEMERAL_SETTING.Enum(), EphemeralExpiration: proto.Uint32(seconds),
				EphemeralSettingTimestamp: proto.Int64(setAt),
			}},
		})
	}
	change("own-1", 86400, 2000)
	change("t2", 0, 2100)
	if kept, err := st.GetMessage(ctx, person.String(), "own-1"); err != nil || kept.Kind != "text" || kept.Body != "words" {
		t.Fatalf("a change with a stored message's ID replaced it: %+v, %v", kept, err)
	}
	if notice, err := st.GetMessage(ctx, person.String(), "t2"); err != nil || notice.Kind != "timer" {
		t.Fatalf("the second change left no notice: %+v, %v", notice, err)
	}
	if quote := c.replyContext(ctx, person.String(), "t2"); quote != nil {
		t.Fatalf("a reply quotes the notice: %v", quote)
	}
	if quote := c.replyContext(ctx, person.String(), "in-1"); quote.GetStanzaID() != "in-1" {
		t.Fatalf("a reply to a message does not quote it: %v", quote)
	}
	if newest, err := st.NewestMessage(ctx, person.String()); err != nil || newest.ID != "in-1" {
		t.Fatalf("the chat's anchor is %q (%v), want the last message", newest.ID, err)
	}
	group := types.NewJID("120363000000000001", types.GroupServer)
	by := types.NewJID("15550000003", types.DefaultUserServer)
	c.handleEvent(&waEvents.GroupInfo{JID: group, Sender: &by, Timestamp: time.Unix(3000, 0),
		Ephemeral: &types.GroupEphemeral{IsEphemeral: true, DisappearingTimer: 604800}})
	if err := st.UpsertMessage(ctx, model.Message{ID: "g1", ChatJID: group.String(), SenderJID: by.String(),
		Timestamp: 4_000_000, Kind: "text", Body: "words", Status: "received"}, "", false); err != nil {
		t.Fatal(err)
	}
	if oldest, err := st.OldestMessage(ctx, group.String()); err != nil || oldest.ID != "g1" {
		t.Fatalf("the group's history anchor is %q (%v), want its first message", oldest.ID, err)
	}
	// One message after the last read one is unread; the notice is not.
	if err := st.RecalculateChatUnread(ctx, person.String()); err != nil {
		t.Fatal(err)
	}
	if chat, err := st.GetChat(ctx, person.String()); err != nil || chat.UnreadCount != 1 {
		t.Fatalf("unread after the notice: %d (%v), want 1", chat.UnreadCount, err)
	}
	// The phone's count of one unread is that message, not the notice.
	if err := st.ApplyHistoryReadState(ctx, person.String(), 1, 3_000_000); err != nil {
		t.Fatal(err)
	}
	if in, err := st.GetMessage(ctx, person.String(), "in-1"); err != nil || in.Status != "received" {
		t.Fatalf("the phone's unread message was marked %q (%v)", in.Status, err)
	}
}
