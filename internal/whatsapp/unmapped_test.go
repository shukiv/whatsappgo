package whatsapp

import (
	"context"
	"testing"
	"time"

	"github.com/shukiv/whatsappgo/internal/gateway"
	"github.com/shukiv/whatsappgo/internal/model"
	"github.com/shukiv/whatsappgo/internal/notify"
	"github.com/shukiv/whatsappgo/internal/store"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	waEvents "go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func receivingClient(t *testing.T) (*Client, *store.Store, *[]gateway.Event) {
	t.Helper()
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	// baseCtx and a notifier are what the receiving path needs to run at all:
	// without them an incoming message panics in the notification goroutine.
	c := &Client{store: st, subs: make(map[uint64]func(gateway.Event)),
		baseCtx: context.Background(), notifier: notify.Noop{}}
	var seen []gateway.Event
	c.Subscribe(func(evt gateway.Event) { seen = append(seen, evt) })
	return c, st, &seen
}

func incoming(id string, msg *waE2E.Message) *waEvents.Message {
	return &waEvents.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{
			Chat:   types.NewJID("123", types.DefaultUserServer),
			Sender: types.NewJID("123", types.DefaultUserServer),
		}, ID: id, PushName: "Alice", Timestamp: time.UnixMilli(1000)},
		Message: msg,
	}
}

func named(events []gateway.Event, name string) *gateway.Event {
	for i := range events {
		if events[i].Name == name {
			return &events[i]
		}
	}
	return nil
}

// The guard that catches a release where reading a new message shape breaks
// reading the ordinary ones.
func TestAPlainMessageStillArrives(t *testing.T) {
	c, st, seen := receivingClient(t)
	c.handleMessage(incoming("plain1", &waE2E.Message{Conversation: proto.String("hello")}))
	upsert := named(*seen, "message.upsert")
	if upsert == nil {
		t.Fatalf("a plain text message produced no upsert: %#v", *seen)
	}
	if named(*seen, "message.unmapped") != nil {
		t.Fatalf("a plain text message was reported as unreadable: %#v", *seen)
	}
	stored, err := st.GetMessage(context.Background(), types.NewJID("123", types.DefaultUserServer).String(), "plain1")
	if err != nil {
		t.Fatalf("a plain text message was not stored: %v", err)
	}
	if stored.Body != "hello" || stored.Kind != "text" {
		t.Fatalf("stored = %#v", stored)
	}
}

// A tap must reach a caller as both the message the reader sees and the event
// that names the choice. This is what failed on a live phone: the tap was
// delivered and acknowledged, and then nothing came out of the daemon at all.
func TestATapReachesTheSocket(t *testing.T) {
	c, st, seen := receivingClient(t)
	// The question this answers has to be one this account asked, or the answer
	// arrives marked unverified rather than acted upon.
	if err := st.UpsertMessage(context.Background(), model.Message{
		ID: "prompt1", ChatJID: types.NewJID("123", types.DefaultUserServer).String(),
		SenderJID: "me@s.whatsapp.net", Timestamp: 1, Kind: "text", Body: "Do you see them?",
		FromMe: true, Status: "sent",
	}, "", false); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordPromptChoices(context.Background(),
		types.NewJID("123", types.DefaultUserServer).String(), "prompt1", []string{"yes", "no"}); err != nil {
		t.Fatal(err)
	}
	c.handleMessage(incoming("tap1", &waE2E.Message{TemplateButtonReplyMessage: &waE2E.TemplateButtonReplyMessage{
		SelectedID:          proto.String("yes"),
		SelectedDisplayText: proto.String("Yes, I see them"),
		ContextInfo:         replyTo("prompt1"),
	}}))
	if named(*seen, "message.upsert") == nil {
		t.Fatalf("the tap never arrived as a message: %#v", *seen)
	}
	tapped := named(*seen, "message.tapped")
	if tapped == nil {
		t.Fatalf("the tap was not reported: %#v", *seen)
	}
	data, ok := tapped.Data.(map[string]string)
	if !ok {
		t.Fatalf("tap data = %#v", tapped.Data)
	}
	for key, want := range map[string]string{
		"selected_id": "yes", "selected_title": "Yes, I see them",
		"message_id": "prompt1", "tap_id": "tap1", "verified": "1",
	} {
		if data[key] != want {
			t.Fatalf("%s = %q, want %q", key, data[key], want)
		}
	}
}

// Everything in an answer is written by whoever sent it, including which
// question it claims to answer. A caller may be waiting on one of these to
// approve something, so an answer that cannot be tied to a question this
// account asked in this conversation must not arrive looking like one that can.
func TestATapIsOnlyVerifiedAgainstAQuestionThisAccountAsked(t *testing.T) {
	chat := types.NewJID("123", types.DefaultUserServer).String()
	for _, tc := range []struct {
		name    string
		prompt  *model.Message
		offered []string
		replyTo string
		want    string
	}{
		{"answers a question this account asked", &model.Message{
			ID: "prompt1", ChatJID: chat, SenderJID: chat, Timestamp: 1, Kind: "text",
			Body: "Approve?", FromMe: true, Status: "sent",
		}, []string{"yes", "no"}, "prompt1", "1"},
		// A question this account asked is not a licence to answer it with
		// anything: the choice has to be one the question put on the screen.
		{"answers with a choice the question never offered", &model.Message{
			ID: "prompt1", ChatJID: chat, SenderJID: chat, Timestamp: 1, Kind: "text",
			Body: "Approve?", FromMe: true, Status: "sent",
		}, []string{"no", "later"}, "prompt1", "0"},
		// An ordinary message of ours is not a question. Without this, anything
		// this account ever sent could be quoted and answered.
		{"answers an ordinary message of ours", &model.Message{
			ID: "chat1", ChatJID: chat, SenderJID: chat, Timestamp: 1, Kind: "text",
			Body: "see you then", FromMe: true, Status: "sent",
		}, nil, "chat1", "0"},
		// Someone writing into the conversation can name a message this account
		// never sent, or one it only received.
		{"answers a message this account received", &model.Message{
			ID: "theirs1", ChatJID: chat, SenderJID: chat, Timestamp: 1, Kind: "text",
			Body: "Approve?", Status: "received",
		}, []string{"yes"}, "theirs1", "0"},
		{"answers a message nobody here has", nil, nil, "unknown1", "0"},
		{"answers nothing at all", nil, nil, "", "0"},
	} {
		// Each case needs its own store: these share one in-memory database by
		// name, so without a subtest the choices recorded by one case would
		// still be there for the next and a tap would verify against them.
		t.Run(tc.name, func(t *testing.T) {
			runTapVerification(t, tc.prompt, tc.offered, tc.replyTo, tc.want)
		})
	}
}

func runTapVerification(t *testing.T, prompt *model.Message, offered []string, quoted, want string) {
	t.Helper()
	{
		tc := struct {
			name    string
			prompt  *model.Message
			offered []string
			replyTo string
			want    string
		}{t.Name(), prompt, offered, quoted, want}
		c, st, seen := receivingClient(t)
		if tc.prompt != nil {
			if err := st.UpsertMessage(context.Background(), *tc.prompt, "Alice", false); err != nil {
				t.Fatal(err)
			}
			if err := st.RecordPromptChoices(context.Background(), tc.prompt.ChatJID, tc.prompt.ID, tc.offered); err != nil {
				t.Fatal(err)
			}
		}
		var context_ *waE2E.ContextInfo
		if tc.replyTo != "" {
			context_ = replyTo(tc.replyTo)
		}
		c.handleMessage(incoming("tap-"+tc.name, &waE2E.Message{
			TemplateButtonReplyMessage: &waE2E.TemplateButtonReplyMessage{
				SelectedID: proto.String("yes"), SelectedDisplayText: proto.String("Approve"),
				ContextInfo: context_,
			}}))
		tapped := named(*seen, "message.tapped")
		if tapped == nil {
			t.Fatalf("%s: the tap was not reported at all", tc.name)
		}
		data, _ := tapped.Data.(map[string]string)
		if data["verified"] != tc.want {
			t.Fatalf("%s: verified = %q, want %q", tc.name, data["verified"], tc.want)
		}
	}
}

// A question asked in another conversation is not an invitation to answer here.
func TestATapCannotBorrowAQuestionFromAnotherChat(t *testing.T) {
	c, st, seen := receivingClient(t)
	elsewhere := types.NewJID("999", types.DefaultUserServer).String()
	if err := st.UpsertMessage(context.Background(), model.Message{
		ID: "prompt1", ChatJID: elsewhere, SenderJID: elsewhere, Timestamp: 1, Kind: "text",
		Body: "Approve?", FromMe: true, Status: "sent",
	}, "Someone", false); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordPromptChoices(context.Background(), elsewhere, "prompt1", []string{"yes"}); err != nil {
		t.Fatal(err)
	}
	c.handleMessage(incoming("tap1", &waE2E.Message{
		TemplateButtonReplyMessage: &waE2E.TemplateButtonReplyMessage{
			SelectedID: proto.String("yes"), ContextInfo: replyTo("prompt1"),
		}}))
	tapped := named(*seen, "message.tapped")
	if tapped == nil {
		t.Fatal("the tap was not reported at all")
	}
	data, _ := tapped.Data.(map[string]string)
	if data["verified"] != "0" {
		t.Fatalf("a question from another conversation was accepted: %#v", data)
	}
}

// A message this client cannot read must say so. Dropping it in silence is how
// a tapped button vanished with nothing in the log to show it had arrived.
func TestAMessageThisClientCannotReadIsReported(t *testing.T) {
	c, _, seen := receivingClient(t)
	c.handleMessage(incoming("odd1", &waE2E.Message{EncEventResponseMessage: &waE2E.EncEventResponseMessage{}}))
	unmapped := named(*seen, "message.unmapped")
	if unmapped == nil {
		t.Fatalf("an unreadable message was dropped in silence: %#v", *seen)
	}
	data, ok := unmapped.Data.(map[string]string)
	if !ok {
		t.Fatalf("report data = %#v", unmapped.Data)
	}
	if data["fields"] != "encEventResponseMessage" {
		t.Fatalf("the report does not name what arrived: %q", data["fields"])
	}
	if data["message_id"] != "odd1" {
		t.Fatalf("message_id = %q", data["message_id"])
	}
}

// Key exchange is machinery, not a message that failed to be read. Reporting
// it would fill the log on every conversation and bury the real ones.
func TestTransportEnvelopesAreNotReported(t *testing.T) {
	c, _, seen := receivingClient(t)
	c.handleMessage(incoming("key1", &waE2E.Message{
		SenderKeyDistributionMessage: &waE2E.SenderKeyDistributionMessage{},
	}))
	if named(*seen, "message.unmapped") != nil {
		t.Fatalf("key distribution was reported as an unreadable message: %#v", *seen)
	}
}

func scheduledEnvelope() *waE2E.Message {
	return &waE2E.Message{
		ConditionalRevealMessage: &waE2E.ConditionalRevealMessage{
			EncPayload:                   []byte{1, 2, 3},
			EncIV:                        []byte{4, 5, 6},
			ConditionalRevealMessageType: waE2E.ConditionalRevealMessage_SCHEDULED_MESSAGE.Enum(),
			RevealKeyID:                  proto.String("key1"),
		},
		MessageContextInfo: &waE2E.MessageContextInfo{},
	}
}

// A scheduled message arrives locked, and the key that opens it is dropped by
// this whatsmeow. It used to vanish with a log line, so a contact's message
// went unanswered for hours with nothing in the chat to show it was there.
func TestAScheduledMessageLeavesAMarker(t *testing.T) {
	c, st, seen := receivingClient(t)
	chat := types.NewJID("123", types.DefaultUserServer).String()
	c.handleMessage(incoming("sched1", scheduledEnvelope()))
	upsert := named(*seen, "message.upsert")
	if upsert == nil {
		t.Fatalf("a scheduled message produced no upsert: %#v", *seen)
	}
	if named(*seen, "message.unmapped") != nil {
		t.Fatalf("a scheduled message was still reported as unreadable: %#v", *seen)
	}
	stored, err := st.GetMessage(context.Background(), chat, "sched1")
	if err != nil {
		t.Fatalf("the scheduled message was not stored: %v", err)
	}
	if stored.Kind != "scheduled" || stored.Body != "" || stored.FromMe {
		t.Fatalf("stored = %#v", stored)
	}
	row, err := st.GetChat(context.Background(), chat)
	if err != nil {
		t.Fatal(err)
	}
	if row.UnreadCount != 1 || row.LastMessagePreview != "Scheduled message" {
		t.Fatalf("chat = unread %d, preview %q", row.UnreadCount, row.LastMessagePreview)
	}

	// Once the words can be read they arrive under the same id, and must
	// replace the marker rather than count as a second unread message.
	c.handleMessage(incoming("sched1", &waE2E.Message{Conversation: proto.String("hello")}))
	stored, err = st.GetMessage(context.Background(), chat, "sched1")
	if err != nil || stored.Kind != "text" || stored.Body != "hello" {
		t.Fatalf("the revealed message did not replace the marker: %#v %v", stored, err)
	}
	if row, _ = st.GetChat(context.Background(), chat); row.UnreadCount != 1 {
		t.Fatalf("the revealed message counted twice: unread %d", row.UnreadCount)
	}
}

func unschedule(id, target string) *waEvents.Message {
	return incoming(id, &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Type: waE2E.ProtocolMessage_MESSAGE_UNSCHEDULE.Enum(),
		Key:  &waCommon.MessageKey{ID: proto.String(target)},
	}})
}

// A cancelled scheduled message takes its marker down, and nothing else: in a
// group anyone can send a cancellation naming any message.
func TestCancellingAScheduledMessageTakesOnlyTheMarkerDown(t *testing.T) {
	c, st, seen := receivingClient(t)
	chat := types.NewJID("123", types.DefaultUserServer).String()
	c.handleMessage(incoming("sched1", scheduledEnvelope()))
	c.handleMessage(incoming("plain1", &waE2E.Message{Conversation: proto.String("hello")}))
	*seen = nil

	c.handleMessage(unschedule("cancel1", "plain1"))
	if plain, err := st.GetMessage(context.Background(), chat, "plain1"); err != nil || plain.Revoked || plain.Body != "hello" {
		t.Fatalf("a cancellation reached a written message: %#v %v", plain, err)
	}
	if named(*seen, "message.revoked") != nil {
		t.Fatalf("a cancellation of a written message was announced: %#v", *seen)
	}

	c.handleMessage(unschedule("cancel2", "sched1"))
	if marker, err := st.GetMessage(context.Background(), chat, "sched1"); err != nil || !marker.Revoked {
		t.Fatalf("the cancelled marker stayed: %#v %v", marker, err)
	}
	if named(*seen, "message.revoked") == nil {
		t.Fatalf("the cancelled marker was not announced: %#v", *seen)
	}
	if _, err := st.GetMessage(context.Background(), chat, "cancel2"); err == nil {
		t.Fatal("the cancellation itself was stored as a message")
	}
}

func TestAScheduledMessageNotificationSaysWhereToReadIt(t *testing.T) {
	got := notificationBody(model.Message{Kind: "scheduled", SenderName: "Alice"}, true)
	if got != "Alice: Scheduled message — your phone shows it at its time" {
		t.Fatalf("notificationBody = %q", got)
	}
}
