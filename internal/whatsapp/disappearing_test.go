package whatsapp

import (
	"context"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	waEvents "go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/shukiv/whatsappgo/internal/gateway"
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
	change := func(chat types.JID, id string, seconds uint32, setAt int64) {
		c.handleMessage(&waEvents.Message{
			Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: chat, Sender: person}, ID: types.MessageID(id), Timestamp: time.Unix(setAt, 0)},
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
	// The group's own change event is the group's word.
	c.handleEvent(&waEvents.GroupInfo{JID: group, Timestamp: time.Unix(3000, 0),
		Ephemeral: &types.GroupEphemeral{IsEphemeral: true, DisappearingTimer: 86400}})
	if kept(group) != 86400 {
		t.Fatalf("the group's change left it at %d", kept(group))
	}
}
