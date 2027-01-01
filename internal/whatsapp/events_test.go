package whatsapp

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"errors"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	waEvents "go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/shukiv/whatsappgo/internal/gateway"
	"github.com/shukiv/whatsappgo/internal/model"
	"github.com/shukiv/whatsappgo/internal/notify"
	localstore "github.com/shukiv/whatsappgo/internal/store"
)

func TestMessageFromEventExtractsReplyAndMedia(t *testing.T) {
	evt := &waEvents.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: types.NewJID("123", types.DefaultUserServer), Sender: types.NewJID("456", types.DefaultUserServer)}, ID: "m1", PushName: "Alice", Timestamp: time.Unix(100, 0)}, Message: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String("look"), Mimetype: proto.String("image/jpeg"), FileLength: proto.Uint64(42), ContextInfo: &waE2E.ContextInfo{StanzaID: proto.String("prior")}}}}
	m := messageFromEvent(evt)
	if m.Kind != "image" || m.Body != "look" || m.ReplyTo != "prior" || m.MediaSize != 42 {
		t.Fatalf("unexpected message: %#v", m)
	}
}

func TestMessageFromEventExtractsReaction(t *testing.T) {
	evt := &waEvents.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: types.NewJID("123", types.DefaultUserServer)}, ID: "reaction", Timestamp: time.Now()}, Message: &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{Key: &waCommon.MessageKey{ID: proto.String("target")}, Text: proto.String("ok")}}}
	m := messageFromEvent(evt)
	if m.Kind != "reaction" || m.ReplyTo != "target" || m.Body != "ok" {
		t.Fatalf("unexpected reaction: %#v", m)
	}
}

func TestSendReactionStoresAndEmitsSuccessfulOwnReaction(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	chat := types.NewJID("123", types.DefaultUserServer)
	if err := st.UpsertMessage(ctx, model.Message{
		ID: "target", ChatJID: chat.String(), SenderJID: chat.String(),
		Timestamp: 1, Kind: "text", Body: "hello", Status: "received",
	}, "Alice", false); err != nil {
		t.Fatal(err)
	}

	c := &Client{
		store: st,
		subs:  make(map[uint64]func(gateway.Event)),
		sendReactionMessage: func(context.Context, types.JID, types.JID, types.MessageID, string) (whatsmeow.SendResponse, error) {
			return whatsmeow.SendResponse{
				Timestamp: time.UnixMilli(2),
				Sender:    types.NewJID("me", types.DefaultUserServer),
			}, nil
		},
	}
	var emitted gateway.Event
	c.Subscribe(func(evt gateway.Event) { emitted = evt })
	if err := c.SendReaction(ctx, chat.String(), "target", chat.String(), "👍"); err != nil {
		t.Fatal(err)
	}

	page, err := st.ListMessages(ctx, chat.String(), 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 || len(page.Messages[0].Reactions) != 1 {
		t.Fatalf("successful own reaction was not attached to the message: %#v", page.Messages)
	}
	got := page.Messages[0].Reactions[0]
	if got.Emoji != "👍" || got.SenderJID != "me@s.whatsapp.net" {
		t.Fatalf("unexpected stored own reaction: %#v", got)
	}
	if emitted.Name != "message.reaction" {
		t.Fatalf("successful own reaction did not emit a refresh event: %#v", emitted)
	}

	// WhatsApp may later echo the reaction back to this linked device. The echo
	// must update the optimistic row, not count the same person's reaction twice.
	c.handleMessage(&waEvents.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{
			Chat: chat, Sender: types.NewJID("me", types.DefaultUserServer), IsFromMe: true,
		}, ID: "reaction-echo", Timestamp: time.UnixMilli(3)},
		Message: &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{
			Key: &waCommon.MessageKey{ID: proto.String("target")}, Text: proto.String("👍"),
		}},
	})
	page, err = st.ListMessages(ctx, chat.String(), 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages[0].Reactions) != 1 {
		t.Fatalf("own reaction echo created a duplicate: %#v", page.Messages[0].Reactions)
	}
}

func TestPresenceEventUsesCanonicalChatAndKeepsUnknownLastSeenEmpty(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.UpsertChat(ctx, model.Chat{JID: "alice@lid", Title: "Alice"}); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkChatAliases(ctx, "alice@lid", "15551234567@s.whatsapp.net"); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st, subs: make(map[uint64]func(gateway.Event))}
	var emitted gateway.Event
	c.Subscribe(func(event gateway.Event) { emitted = event })
	c.handleEvent(&waEvents.Presence{From: types.NewJID("15551234567", types.DefaultUserServer), Unavailable: true})
	data := emitted.Data.(map[string]any)
	if emitted.Name != "contact.presence" || data["jid"] != "alice@lid" || data["last_seen"] != int64(0) {
		t.Fatalf("unexpected presence event: %#v", emitted)
	}
}

func TestPresenceEventPersistsDisclosedLastSeen(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.UpsertChat(ctx, model.Chat{JID: "alice@lid", Title: "Alice"}); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkChatAliases(ctx, "alice@lid", "15551234567@s.whatsapp.net"); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st, subs: make(map[uint64]func(gateway.Event))}
	c.handleEvent(&waEvents.Presence{
		From:        types.NewJID("15551234567", types.DefaultUserServer),
		Unavailable: true,
		LastSeen:    time.UnixMilli(1700000000000),
	})
	info, err := st.ChatInfo(ctx, "alice@lid")
	if err != nil {
		t.Fatal(err)
	}
	if info.LastSeen != 1700000000000 {
		t.Fatalf("last seen = %d, want persisted presence timestamp", info.LastSeen)
	}
}

func TestPinInChatEventUpdatesPinnedMessageProjection(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	chat := types.NewJID("123", types.DefaultUserServer)
	if err := st.UpsertMessage(ctx, model.Message{ID: "target", ChatJID: chat.String(), SenderJID: chat.String(), Timestamp: 1, Kind: "text", Body: "Pinned body", Status: "received"}, "Alice", false); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}
	at := time.Now().Truncate(time.Second)
	c.handleMessage(&waEvents.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: chat}, ID: "pin-action", Timestamp: at},
		Message: &waE2E.Message{
			MessageContextInfo: &waE2E.MessageContextInfo{MessageAddOnDurationInSecs: proto.Uint32(86400)},
			PinInChatMessage:   &waE2E.PinInChatMessage{Key: &waCommon.MessageKey{ID: proto.String("target")}, Type: waE2E.PinInChatMessage_PIN_FOR_ALL.Enum()},
		},
	})
	info, err := st.ChatInfo(ctx, chat.String())
	if err != nil || info.PinnedMessage == nil || info.PinnedMessage.ID != "target" || info.PinnedUntil != at.Add(24*time.Hour).UnixMilli() {
		t.Fatalf("pin event was not projected: info=%#v err=%v", info, err)
	}
	c.handleMessage(&waEvents.Message{
		Info:    types.MessageInfo{MessageSource: types.MessageSource{Chat: chat}, ID: "unpin-action", Timestamp: at.Add(time.Minute)},
		Message: &waE2E.Message{PinInChatMessage: &waE2E.PinInChatMessage{Key: &waCommon.MessageKey{ID: proto.String("target")}, Type: waE2E.PinInChatMessage_UNPIN_FOR_ALL.Enum()}},
	})
	info, err = st.ChatInfo(ctx, chat.String())
	if err != nil || info.PinnedMessage != nil {
		t.Fatalf("unpin event was not projected: info=%#v err=%v", info, err)
	}
}

func TestMessageFromEventDropsTransportOnlyEnvelope(t *testing.T) {
	evt := &waEvents.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: types.NewJID("123", types.DefaultUserServer)}, ID: "transport", Timestamp: time.Now()}, Message: &waE2E.Message{SenderKeyDistributionMessage: &waE2E.SenderKeyDistributionMessage{}}}
	if m := messageFromEvent(evt); m.ID != "" {
		t.Fatalf("transport-only envelope must not become a chat bubble: %#v", m)
	}
}

func TestProtocolMessageWithNothingToShowIsNotStored(t *testing.T) {
	chat := types.NewJID("123", types.DefaultUserServer)
	settings := &waEvents.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: chat}, ID: "ephemeral", Timestamp: time.Now()},
		Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
			Type: waE2E.ProtocolMessage_EPHEMERAL_SETTING.Enum(),
		}},
	}
	if m := messageFromEvent(settings); m.ID != "" || m.Kind != "" {
		t.Fatalf("a protocol message with nothing to read drew an empty bubble: %#v", m)
	}

	revoke := &waEvents.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: chat}, ID: "revoke", Timestamp: time.Now()},
		Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
			Type: waE2E.ProtocolMessage_REVOKE.Enum(),
			Key:  &waCommon.MessageKey{ID: proto.String("target")},
		}},
	}
	m := messageFromEvent(revoke)
	if m.Kind != "system" || !m.Revoked || m.ReplyTo != "target" {
		t.Fatalf("a revocation still has to be recognised: %#v", m)
	}
}

func TestCallLogFromRecordMapsAppStateRecord(t *testing.T) {
	record := &waSyncAction.CallLogRecord{
		CallID:         proto.String("call-1"),
		CallCreatorJID: proto.String("me@s.whatsapp.net"),
		Participants: []*waSyncAction.CallLogRecord_ParticipantInfo{{
			UserJID: proto.String("alice@s.whatsapp.net"),
		}},
		StartTime:  proto.Int64(1_700_000_000),
		Duration:   proto.Int64(42),
		IsIncoming: proto.Bool(false),
		IsVideo:    proto.Bool(true),
		CallResult: waSyncAction.CallLogRecord_CONNECTED.Enum(),
	}

	call, ok := callLogFromRecord(record)
	if !ok {
		t.Fatal("valid app-state call record was rejected")
	}
	if call.ID != "call-1" || call.PeerJID != "alice@s.whatsapp.net" ||
		call.Timestamp != 1_700_000_000_000 || call.Duration != 42 ||
		call.Incoming || !call.Video || call.Result != "connected" {
		t.Fatalf("unexpected call log: %#v", call)
	}
}

func TestPinAppStateEventUpdatesLocalChat(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	jid := types.NewJID("123", types.DefaultUserServer)
	if err := st.UpsertChat(ctx, model.Chat{JID: jid.String(), Title: "Alice"}); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}
	pinnedAt := time.Unix(1_700_000_000, 0)
	c.handleEvent(&waEvents.Pin{JID: jid, Timestamp: pinnedAt, Action: &waSyncAction.PinAction{Pinned: proto.Bool(true)}})
	chat, err := st.GetChat(ctx, jid.String())
	if err != nil {
		t.Fatal(err)
	}
	if !chat.Pinned {
		t.Fatal("pin app-state event did not update the local chat")
	}
	if chat.PinnedAt != pinnedAt.UnixMilli() {
		t.Fatalf("pin timestamp = %d, want %d", chat.PinnedAt, pinnedAt.UnixMilli())
	}
}

func TestMarkChatAsReadAppStateEventUpdatesUnreadCount(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	jid := types.NewJID("123", types.DefaultUserServer)
	if err := st.ApplyChatSnapshot(ctx, model.Chat{JID: jid.String(), Title: "Alice", UnreadCount: 4}); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}
	c.handleEvent(&waEvents.MarkChatAsRead{JID: jid, Timestamp: time.Now(), Action: &waSyncAction.MarkChatAsReadAction{Read: proto.Bool(true)}})
	chat, err := st.GetChat(ctx, jid.String())
	if err != nil {
		t.Fatal(err)
	}
	if chat.UnreadCount != 0 {
		t.Fatalf("mark-as-read event left %d unread messages", chat.UnreadCount)
	}

	c.handleEvent(&waEvents.MarkChatAsRead{JID: jid, Action: &waSyncAction.MarkChatAsReadAction{Read: proto.Bool(false)}})
	chat, err = st.GetChat(ctx, jid.String())
	if err != nil {
		t.Fatal(err)
	}
	if chat.UnreadCount != 1 {
		t.Fatalf("mark-as-unread event set unread count to %d, want 1", chat.UnreadCount)
	}
}

// The phone says how far it read. A message that arrived after that point
// is still unread here, as it is on the phone.
func TestReadOnThePhoneLeavesLaterMessagesUnread(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	jid := types.NewJID("123", types.DefaultUserServer)
	for _, msg := range []model.Message{
		{ID: "first", ChatJID: jid.String(), Timestamp: 10_000, Kind: "text", Body: "one", Status: "received"},
		{ID: "seen", ChatJID: jid.String(), Timestamp: 20_000, Kind: "text", Body: "two", Status: "received"},
		{ID: "later", ChatJID: jid.String(), Timestamp: 30_000, Kind: "text", Body: "three", Status: "received"},
	} {
		if err := st.UpsertMessage(ctx, msg, "Alice", true); err != nil {
			t.Fatal(err)
		}
	}
	c := &Client{store: st}
	c.handleEvent(&waEvents.MarkChatAsRead{JID: jid, Timestamp: time.Unix(40, 0), Action: &waSyncAction.MarkChatAsReadAction{
		Read:         proto.Bool(true),
		MessageRange: &waSyncAction.SyncActionMessageRange{LastMessageTimestamp: proto.Int64(20)},
	}})
	chat, err := st.GetChat(ctx, jid.String())
	if err != nil {
		t.Fatal(err)
	}
	if chat.UnreadCount != 1 {
		t.Fatalf("after the phone read through the second message, %d are unread, want 1", chat.UnreadCount)
	}
}

func TestFullAppStateReplayDoesNotReplaceCurrentUnreadState(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	jid := types.NewJID("123", types.DefaultUserServer)
	for _, msg := range []model.Message{
		{ID: "read", ChatJID: jid.String(), Timestamp: 1_000, Kind: "text", Body: "old", Status: "received"},
		{ID: "unread", ChatJID: jid.String(), Timestamp: 3_000, Kind: "text", Body: "new", Status: "received"},
	} {
		if err := st.UpsertMessage(ctx, msg, "Alice", true); err != nil {
			t.Fatal(err)
		}
	}
	c := &Client{store: st}
	for _, read := range []bool{true, false} {
		c.handleEvent(&waEvents.MarkChatAsRead{
			JID:          jid,
			Timestamp:    time.Unix(10, 0),
			FromFullSync: true,
			Action: &waSyncAction.MarkChatAsReadAction{
				Read:         proto.Bool(read),
				MessageRange: &waSyncAction.SyncActionMessageRange{LastMessageTimestamp: proto.Int64(1)},
			},
		})
	}
	chat, err := st.GetChat(ctx, jid.String())
	if err != nil {
		t.Fatal(err)
	}
	if chat.UnreadCount != 2 {
		t.Fatalf("historical app-state replay changed unread count to %d, want 2", chat.UnreadCount)
	}
}

func TestSelfReadReceiptClearsChatUnreadCount(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	jid := types.NewJID("123", types.DefaultUserServer)
	if err := st.ApplyChatSnapshot(ctx, model.Chat{JID: jid.String(), Title: "Alice", UnreadCount: 3}); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}
	c.handleReceipt(&waEvents.Receipt{
		MessageSource: types.MessageSource{Chat: jid, IsFromMe: true},
		MessageIDs:    []types.MessageID{"message-1"},
		Timestamp:     time.Now(),
		Type:          types.ReceiptTypeReadSelf,
	})
	chat, err := st.GetChat(ctx, jid.String())
	if err != nil {
		t.Fatal(err)
	}
	if chat.UnreadCount != 0 {
		t.Fatalf("self-read receipt left %d unread messages", chat.UnreadCount)
	}
}

func TestAGroupMembersReceiptIsKeptForMessageInfo(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	group := types.NewJID("120363000000000000", types.GroupServer)
	if err := st.UpsertChat(ctx, model.Chat{JID: group.String(), Title: "Family", IsGroup: true}); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}
	receipt := func(sender types.JID, fromMe bool, kind types.ReceiptType) {
		c.handleReceipt(&waEvents.Receipt{
			MessageSource: types.MessageSource{Chat: group, Sender: sender, IsFromMe: fromMe, IsGroup: true},
			MessageIDs:    []types.MessageID{"sent-1"},
			Timestamp:     time.UnixMilli(5000),
			Type:          kind,
		})
	}
	// Alice's phone is a linked device of hers; the member is Alice.
	receipt(types.JID{User: "111", Server: types.DefaultUserServer, Device: 3}, false, types.ReceiptTypeRead)
	// This account's own phone, and receipts that report no progress, are not members.
	receipt(types.NewJID("999", types.DefaultUserServer), true, types.ReceiptTypeDelivered)
	receipt(types.NewJID("222", types.DefaultUserServer), false, types.ReceiptTypeRetry)
	receipt(types.NewJID("333", types.DefaultUserServer), false, types.ReceiptTypeSender)
	// Somebody viewing this account's status is not a group member reading.
	status := types.NewJID("status", types.BroadcastServer)
	if err := st.UpsertChat(ctx, model.Chat{JID: status.String(), Title: "Status"}); err != nil {
		t.Fatal(err)
	}
	c.handleReceipt(&waEvents.Receipt{
		MessageSource: types.MessageSource{Chat: status, Sender: types.NewJID("444", types.DefaultUserServer), IsGroup: true},
		MessageIDs:    []types.MessageID{"sent-1"},
		Timestamp:     time.UnixMilli(5000),
		Type:          types.ReceiptTypeRead,
	})
	if viewed, err := st.MessageReceipts(ctx, status.String(), "sent-1"); err != nil || len(viewed) != 0 {
		t.Fatalf("a status view was kept as a group receipt: %+v, %v", viewed, err)
	}

	got, err := st.MessageReceipts(ctx, group.String(), "sent-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].JID != "111@s.whatsapp.net" || got[0].ReadAt != 5000 || got[0].DeliveredAt != 5000 {
		t.Fatalf("receipts = %+v, want only Alice read at 5000", got)
	}
}

func TestFavoritesAppStateEventUpdatesLocalChats(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	jid := "123@s.whatsapp.net"
	if err := st.UpsertChat(ctx, model.Chat{JID: jid, Title: "Alice"}); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}
	c.handleAppState(&waEvents.AppState{
		Index: []string{appstate.IndexFavorites},
		SyncActionValue: &waSyncAction.SyncActionValue{FavoritesAction: &waSyncAction.FavoritesAction{
			Favorites: []*waSyncAction.FavoritesAction_Favorite{{ID: proto.String(jid)}},
		}},
	})
	chat, err := st.GetChat(ctx, jid)
	if err != nil || !chat.Favorite {
		t.Fatalf("favorites app-state event was not persisted: chat=%#v err=%v", chat, err)
	}
}

func TestMissingAppStateKeyDefersBackfillWithoutUserError(t *testing.T) {
	err := fmt.Errorf("verify snapshot: %w", appstate.ErrKeyNotFound)
	if !shouldDeferAppStateBackfill(err) {
		t.Fatal("missing app-state key should defer backfill until key share arrives")
	}
}

func TestSyncDirectoryContactMergesPhoneAndLIDHistory(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	pn := types.NewJID("573001234567", types.DefaultUserServer)
	lid := types.NewJID("100000000000099", types.HiddenUserServer)
	for _, message := range []model.Message{
		{ID: "old-phone", ChatJID: pn.String(), Timestamp: 1, Kind: "text", Body: "older history", Status: "received"},
		{ID: "new-lid", ChatJID: lid.String(), Timestamp: 2, Kind: "text", Body: "newer history", Status: "received"},
	} {
		if err := st.UpsertMessage(ctx, message, "", false); err != nil {
			t.Fatal(err)
		}
	}

	if err := syncDirectoryContact(ctx, st, pn, lid, "Alice"); err != nil {
		t.Fatal(err)
	}
	page, err := st.ListMessages(ctx, lid.String(), 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 2 || page.Messages[0].ID != "old-phone" || page.Messages[1].ID != "new-lid" {
		t.Fatalf("directory sync did not consolidate history: %#v", page.Messages)
	}
	chats, err := st.ListChats(ctx, 20, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 1 || chats[0].JID != lid.String() || chats[0].Title != "Alice" {
		t.Fatalf("expected one named canonical chat, got %#v", chats)
	}
}

func TestAuthoritativeContactNameDoesNotUsePushName(t *testing.T) {
	if got := authoritativeContactName(types.ContactInfo{PushName: "zone yalo"}); got != "" {
		t.Fatalf("push-only contact name was treated as authoritative: %q", got)
	}
	if got := authoritativeContactName(types.ContactInfo{FullName: "Jamie Doe Lopez", PushName: "zone yalo"}); got != "Jamie Doe Lopez" {
		t.Fatalf("full contact name was not preferred: %q", got)
	}
}

func TestDirectoryPushNameUpgradesPlaceholderButPreservesSavedName(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	placeholder := types.NewJID("179452491378772", types.HiddenUserServer)
	if err := st.UpsertChat(ctx, model.Chat{JID: placeholder.String()}); err != nil {
		t.Fatal(err)
	}
	if err := syncDirectoryContactInfo(ctx, st, placeholder, types.JID{}, types.ContactInfo{PushName: "Bancolombia"}); err != nil {
		t.Fatal(err)
	}
	chat, err := st.GetChat(ctx, placeholder.String())
	if err != nil || chat.Title != "Bancolombia" {
		t.Fatalf("push name did not upgrade placeholder: chat=%#v err=%v", chat, err)
	}

	saved := types.NewJID("1234", types.HiddenUserServer)
	if err := st.UpsertChat(ctx, model.Chat{JID: saved.String(), Title: "Saved name"}); err != nil {
		t.Fatal(err)
	}
	if err := syncDirectoryContactInfo(ctx, st, saved, types.JID{}, types.ContactInfo{PushName: "Weaker name"}); err != nil {
		t.Fatal(err)
	}
	chat, err = st.GetChat(ctx, saved.String())
	if err != nil || chat.Title != "Saved name" {
		t.Fatalf("push name replaced saved contact: chat=%#v err=%v", chat, err)
	}
}

func TestJoinedGroupEventPreservesSynchronisedChatSettings(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	jid := types.NewJID("120363000000000001", types.GroupServer)
	if err := st.ApplyChatSnapshot(ctx, model.Chat{JID: jid.String(), Title: "Team", MutedUntil: 9_999_999_999_999, Pinned: true, IsGroup: true}); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}
	c.handleEvent(&waEvents.JoinedGroup{GroupInfo: types.GroupInfo{JID: jid, GroupName: types.GroupName{Name: "Team"}}})
	chat, err := st.GetChat(ctx, jid.String())
	if err != nil {
		t.Fatal(err)
	}
	if !chat.Pinned || chat.MutedUntil != 9_999_999_999_999 {
		t.Fatalf("group metadata event reset synchronised settings: %#v", chat)
	}
}

func TestOnDemandHistorySyncPreservesConversationSettings(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	const jid = "alice@s.whatsapp.net"
	if err := st.ApplyChatSnapshot(ctx, model.Chat{JID: jid, Title: "Alice", MutedUntil: 9_999_999_999_999, Pinned: true, Archived: true}); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}
	// Paging older history returns conversations without their settings; the
	// absent fields must not be interpreted as "unpinned, unmuted, unarchived".
	c.handleHistorySync(&waEvents.HistorySync{Data: &waHistorySync.HistorySync{
		SyncType:      waHistorySync.HistorySync_ON_DEMAND.Enum(),
		Conversations: []*waHistorySync.Conversation{{ID: proto.String(jid)}},
	}})
	chat, err := st.GetChat(ctx, jid)
	if err != nil {
		t.Fatal(err)
	}
	if !chat.Pinned || !chat.Archived || chat.MutedUntil != 9_999_999_999_999 || chat.Title != "Alice" {
		t.Fatalf("on-demand history page reset conversation settings: %#v", chat)
	}
}

func TestInitialHistorySyncAppliesConversationSettings(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	const jid = "alice@s.whatsapp.net"
	if err := st.UpsertChat(ctx, model.Chat{JID: jid}); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}
	c.handleHistorySync(&waEvents.HistorySync{Data: &waHistorySync.HistorySync{
		SyncType: waHistorySync.HistorySync_INITIAL_BOOTSTRAP.Enum(),
		Conversations: []*waHistorySync.Conversation{{
			ID:          proto.String(jid),
			Name:        proto.String("Alice Example"),
			Pinned:      proto.Uint32(1),
			Archived:    proto.Bool(true),
			MuteEndTime: proto.Uint64(4_102_444_800),
			UnreadCount: proto.Uint32(3),
		}},
	}})
	chat, err := st.GetChat(ctx, jid)
	if err != nil {
		t.Fatal(err)
	}
	if !chat.Pinned || !chat.Archived || chat.MutedUntil != 4_102_444_800_000 || chat.UnreadCount != 3 || chat.Title != "Alice Example" {
		t.Fatalf("initial history sync did not apply conversation settings: %#v", chat)
	}
}

func TestHistorySyncDoesNotReplaceResolvedContactNameWithPushName(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	const jid = "alice@s.whatsapp.net"
	if err := st.UpsertChat(ctx, model.Chat{JID: jid, Title: "Jamie Doe Lopez"}); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}
	c.handleHistorySync(&waEvents.HistorySync{Data: &waHistorySync.HistorySync{
		SyncType: waHistorySync.HistorySync_RECENT.Enum(),
		Conversations: []*waHistorySync.Conversation{{
			ID:   proto.String(jid),
			Name: proto.String("zone yalo"),
		}},
	}})
	chat, err := st.GetChat(ctx, jid)
	if err != nil {
		t.Fatal(err)
	}
	if chat.Title != "Jamie Doe Lopez" {
		t.Fatalf("history push name replaced resolved contact name: %q", chat.Title)
	}
}

func TestNotificationBodyDescribesMessages(t *testing.T) {
	cases := []struct {
		name  string
		msg   model.Message
		group bool
		want  string
	}{
		{"text", model.Message{Kind: "text", Body: "hello"}, false, "hello"},
		{"media without caption", model.Message{Kind: "image"}, false, "Image"},
		{"group prefixes sender", model.Message{Kind: "document", SenderName: "Alice"}, true, "Alice: Document"},
		{"direct chat omits sender", model.Message{Kind: "text", Body: "hi", SenderName: "Alice"}, false, "hi"},
		{"unicode kind", model.Message{Kind: "élan"}, false, "Élan"},
		{"empty", model.Message{}, false, ""},
	}
	for _, tc := range cases {
		if got := notificationBody(tc.msg, tc.group); got != tc.want {
			t.Errorf("%s: notificationBody = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestShouldNotifyMessageExcludesStatusUpdates(t *testing.T) {
	cases := []struct {
		name string
		msg  model.Message
		want bool
	}{
		{"incoming chat message", model.Message{ChatJID: "alice@lid"}, true},
		{"outgoing chat message", model.Message{ChatJID: "alice@lid", FromMe: true}, false},
		{"incoming status update", model.Message{ChatJID: "status@broadcast"}, false},
	}
	for _, tc := range cases {
		if got := shouldNotifyMessage(tc.msg); got != tc.want {
			t.Errorf("%s: shouldNotifyMessage = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestNotificationTitlePrefersResolvedChatName(t *testing.T) {
	cases := []struct {
		name      string
		chat      model.Chat
		pushName  string
		chatJID   string
		wantTitle string
	}{
		{"saved contact beats stale push name", model.Chat{Title: "יאיר"}, "YBG", "972500000000@s.whatsapp.net", "יאיר"},
		{"push name fills an unnamed contact", model.Chat{}, "YBG", "972500000000@s.whatsapp.net", "YBG"},
		{"jid is the final fallback", model.Chat{}, "", "972500000000@s.whatsapp.net", "972500000000"},
	}
	for _, tc := range cases {
		if got := notificationTitle(tc.chat, tc.pushName, tc.chatJID); got != tc.wantTitle {
			t.Errorf("%s: notificationTitle = %q, want %q", tc.name, got, tc.wantTitle)
		}
	}
}

func TestMessageFromEventExtractsLinkPreview(t *testing.T) {
	evt := &waEvents.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: types.NewJID("123", types.DefaultUserServer)}, ID: "link-1", Timestamp: time.Unix(100, 0)},
		Message: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text:        proto.String("look at this https://example.com/watch"),
			MatchedText: proto.String("https://example.com/watch"),
			Title:       proto.String("  Example page  "),
			Description: proto.String("What the page is about."),
		}},
	}
	m := messageFromEvent(evt)
	if m.LinkURL != "https://example.com/watch" || m.LinkTitle != "Example page" || m.LinkDescription != "What the page is about." {
		t.Fatalf("link preview not extracted: %#v", m)
	}
	if m.Body != "look at this https://example.com/watch" {
		t.Fatalf("body was altered: %q", m.Body)
	}
}

func TestMessageFromEventWithoutLinkLeavesPreviewEmpty(t *testing.T) {
	evt := &waEvents.Message{
		Info:    types.MessageInfo{MessageSource: types.MessageSource{Chat: types.NewJID("123", types.DefaultUserServer)}, ID: "plain", Timestamp: time.Unix(100, 0)},
		Message: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("no links here")}},
	}
	if m := messageFromEvent(evt); m.LinkURL != "" || m.LinkTitle != "" {
		t.Fatalf("a message without a link got a preview: %#v", m)
	}
}

func TestCachedLinkPreviewStoresSenderPicture(t *testing.T) {
	c := &Client{mediaDir: t.TempDir()}
	msg := model.Message{ChatJID: "alice@s.whatsapp.net", ID: "link-2", Kind: "text", LinkURL: "https://example.com"}
	raw := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{JPEGThumbnail: jpegBytes(t)}}
	withPreview := c.withCachedLinkPreview(msg, raw)
	if withPreview.LinkThumbnail == "" {
		t.Fatal("link preview picture was not cached")
	}
	// A message with no link must never get a preview picture.
	plain := c.withCachedLinkPreview(model.Message{ChatJID: msg.ChatJID, ID: "plain"}, raw)
	if plain.LinkThumbnail != "" {
		t.Fatalf("preview cached for a message with no link: %q", plain.LinkThumbnail)
	}
}

func TestVCardParsing(t *testing.T) {
	const card = "BEGIN:VCARD\r\nVERSION:3.0\r\nN:Doe;Jamie;;;\r\nFN:Jamie Doe\r\n" +
		"TEL;type=CELL;type=VOICE;waid=573001234567:+57 300 1234567\r\nEND:VCARD"
	if got := phoneFromVCard(card); got != "+57 300 1234567" {
		t.Fatalf("phone = %q", got)
	}
	if got := nameFromVCard(card); got != "Jamie Doe" {
		t.Fatalf("name = %q", got)
	}
	if phoneFromVCard("BEGIN:VCARD\r\nFN:No Number\r\nEND:VCARD") != "" {
		t.Fatal("a card without a number produced one")
	}
	if nameFromVCard("") != "" || phoneFromVCard("") != "" {
		t.Fatal("an empty card produced details")
	}
}

// The card above is the one this program writes. A card written by WhatsApp on
// a phone groups its properties, and a reader that matched the first letters
// of the line skipped those: the number went missing, so the shared contact
// arrived as a name with nothing under it and no button to answer it.
func TestVCardParsingReadsTheFormsPhonesSend(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		card  string
		phone string
		who   string
	}{
		{
			name: "iOS and Android group their properties",
			card: "BEGIN:VCARD\r\nVERSION:3.0\r\nN:;Andres Milio La S;;;\r\nFN:Andres Milio La S\r\n" +
				"item1.TEL;waid=573000000000:+57 300 0000000\r\nitem1.X-ABLabel:Mobile\r\nEND:VCARD",
			phone: "+57 300 0000000",
			who:   "Andres Milio La S",
		},
		{
			name:  "a grouped name is read too",
			card:  "BEGIN:VCARD\r\nitem1.FN:Grouped Name\r\nitem1.TEL:+57 300 0000001\r\nEND:VCARD",
			phone: "+57 300 0000001",
			who:   "Grouped Name",
		},
		{
			name:  "a lowercase property is the same property",
			card:  "BEGIN:VCARD\r\nfn:Lower Case\r\ntel;type=CELL:+57 300 0000002\r\nEND:VCARD",
			phone: "+57 300 0000002",
			who:   "Lower Case",
		},
		{
			name:  "a number given as a URI is still a number",
			card:  "BEGIN:VCARD\r\nFN:Uri Number\r\nTEL;VALUE=uri:tel:+573000000003\r\nEND:VCARD",
			phone: "+573000000003",
			who:   "Uri Number",
		},
		{
			// Folding removes the line break and the single space that marks
			// the continuation, so the two halves join with nothing between.
			name:  "a folded line is one line",
			card:  "BEGIN:VCARD\r\nFN:Folded Name\r\nitem1.TEL;waid=573000000004:+573000\r\n 000004\r\nEND:VCARD",
			phone: "+573000000004",
			who:   "Folded Name",
		},
		{
			name:  "a quoted parameter may hold a colon",
			card:  "BEGIN:VCARD\r\nFN:Quoted Param\r\nTEL;LABEL=\"home:work\":+57 300 0000005\r\nEND:VCARD",
			phone: "+57 300 0000005",
			who:   "Quoted Param",
		},
		{
			name:  "a property that merely starts with the same letters is not it",
			card:  "BEGIN:VCARD\r\nFN:Telex Only\r\nTELEX:12345\r\nEND:VCARD",
			phone: "",
			who:   "Telex Only",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if got := phoneFromVCard(testCase.card); got != testCase.phone {
				t.Fatalf("phone = %q, wanted %q", got, testCase.phone)
			}
			if got := nameFromVCard(testCase.card); got != testCase.who {
				t.Fatalf("name = %q, wanted %q", got, testCase.who)
			}
		})
	}
}

func TestMessageFromEventReadsSharedContact(t *testing.T) {
	evt := &waEvents.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: types.NewJID("1", types.DefaultUserServer)}, ID: "c1", Timestamp: time.Unix(1, 0)},
		Message: &waE2E.Message{ContactMessage: &waE2E.ContactMessage{
			DisplayName: proto.String("Jamie Doe"),
			Vcard:       proto.String("BEGIN:VCARD\r\nFN:Jamie Doe\r\nTEL;waid=573001234567:+57 300 1234567\r\nEND:VCARD"),
		}},
	}
	m := messageFromEvent(evt)
	if m.Kind != "contact" || m.ContactName != "Jamie Doe" || m.ContactPhone != "+57 300 1234567" || m.ContactCount != 1 {
		t.Fatalf("shared contact not read: %#v", m)
	}
}

func TestMessageFromEventReadsSharedPlace(t *testing.T) {
	evt := &waEvents.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: types.NewJID("1", types.DefaultUserServer)}, ID: "l1", Timestamp: time.Unix(1, 0)},
		Message: &waE2E.Message{LocationMessage: &waE2E.LocationMessage{
			DegreesLatitude:  proto.Float64(4.60971),
			DegreesLongitude: proto.Float64(-74.08175),
			Name:             proto.String("Bogotá"),
			Address:          proto.String("Colombia"),
		}},
	}
	m := messageFromEvent(evt)
	if m.Kind != "location" || m.Latitude == 0 || m.Longitude == 0 || m.Body != "Bogotá" {
		t.Fatalf("shared place not read: %#v", m)
	}
}

func TestLocationThumbnailIsCached(t *testing.T) {
	c := &Client{mediaDir: t.TempDir()}
	path := c.cacheThumbnail(model.Message{ChatJID: "c@s.whatsapp.net", ID: "l2"},
		&waE2E.Message{LocationMessage: &waE2E.LocationMessage{JPEGThumbnail: jpegBytes(t)}})
	if path == "" {
		t.Fatal("the map picture of a shared place was not cached")
	}
}

func TestDeliveryFromWebStatus(t *testing.T) {
	cases := map[waWeb.WebMessageInfo_Status]string{
		waWeb.WebMessageInfo_PLAYED:       "played",
		waWeb.WebMessageInfo_READ:         "read",
		waWeb.WebMessageInfo_DELIVERY_ACK: "delivered",
		// Anything the server has merely accepted, or that failed, tells us
		// nothing better than what the message already says.
		waWeb.WebMessageInfo_SERVER_ACK: "",
		waWeb.WebMessageInfo_PENDING:    "",
		waWeb.WebMessageInfo_ERROR:      "",
	}
	for status, want := range cases {
		if got := deliveryFromWebStatus(status); got != want {
			t.Errorf("status %v = %q, want %q", status, got, want)
		}
	}
}

func TestHistorySyncKeepsDeliveryState(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	const chat = "alice@s.whatsapp.net"
	// A message already known to be read must not fall back to "sent" when
	// history redelivers it.
	if err := st.UpsertMessage(ctx, model.Message{ID: "m1", ChatJID: chat, Timestamp: 5, Kind: "text",
		Body: "hi", FromMe: true, Status: "read"}, "Alice", false); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertMessage(ctx, model.Message{ID: "m1", ChatJID: chat, Timestamp: 5, Kind: "text",
		Body: "hi", FromMe: true, Status: "sent"}, "Alice", false); err != nil {
		t.Fatal(err)
	}
	stored, err := st.GetMessage(ctx, chat, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != "read" {
		t.Fatalf("delivery state regressed to %q", stored.Status)
	}
}

func TestConnectSweepRunsOneAtATime(t *testing.T) {
	c := &Client{}
	if !c.beginConnectSweep() {
		t.Fatal("the first sweep was refused")
	}
	// A reconnect while a sweep is running must not start a second one: the
	// two would suppress each other's page requests and then conclude the
	// conversations had no more history.
	if c.beginConnectSweep() {
		t.Fatal("a second sweep started alongside the first")
	}
	c.endConnectSweep()
	if !c.beginConnectSweep() {
		t.Fatal("a sweep could not start after the previous one finished")
	}
	c.endConnectSweep()
}

func TestReceiptsThatReportNoProgressLeaveTheMarkAlone(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	chat := types.NewJID("123", types.DefaultUserServer)
	if err := st.UpsertMessage(ctx, model.Message{ID: "m1", ChatJID: chat.String(), Timestamp: 1,
		Kind: "text", Body: "hi", FromMe: true, Status: "sent"}, "Alice", false); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}

	// A failed send and an inactive device say nothing about delivery.
	for _, receiptType := range []types.ReceiptType{types.ReceiptTypeServerError, types.ReceiptTypeInactive} {
		c.handleReceipt(&waEvents.Receipt{
			MessageSource: types.MessageSource{Chat: chat},
			MessageIDs:    []types.MessageID{"m1"},
			Type:          receiptType,
			Timestamp:     time.Unix(10, 0),
		})
		stored, err := st.GetMessage(ctx, chat.String(), "m1")
		if err != nil {
			t.Fatal(err)
		}
		if stored.Status != "sent" {
			t.Fatalf("%v marked the message %q", receiptType, stored.Status)
		}
	}

	// A real delivery receipt still moves it along.
	c.handleReceipt(&waEvents.Receipt{
		MessageSource: types.MessageSource{Chat: chat},
		MessageIDs:    []types.MessageID{"m1"},
		Type:          types.ReceiptTypeDelivered,
		Timestamp:     time.Unix(20, 0),
	})
	stored, err := st.GetMessage(ctx, chat.String(), "m1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != "delivered" {
		t.Fatalf("a delivery receipt left the message %q", stored.Status)
	}
}

func TestStarAppStateEventUpdatesLocalMessage(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	jid := types.NewJID("123", types.DefaultUserServer)
	if err := st.UpsertMessage(ctx, model.Message{ID: "m1", ChatJID: jid.String(),
		Timestamp: 10, Kind: "text", Body: "keep me"}, "Alice", false); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}
	// Starring on the phone reaches a linked device only as this app-state
	// event, so without it the flag would never arrive here.
	c.handleEvent(&waEvents.Star{ChatJID: jid, MessageID: "m1", IsFromMe: false,
		Timestamp: time.Unix(1_700_000_000, 0),
		Action:    &waSyncAction.StarAction{Starred: proto.Bool(true)}})
	stored, err := st.GetMessage(ctx, jid.String(), "m1")
	if err != nil {
		t.Fatal(err)
	}
	if !stored.Starred {
		t.Fatal("star app-state event did not star the local message")
	}
	c.handleEvent(&waEvents.Star{ChatJID: jid, MessageID: "m1", IsFromMe: false,
		Timestamp: time.Unix(1_700_000_100, 0),
		Action:    &waSyncAction.StarAction{Starred: proto.Bool(false)}})
	if stored, err = st.GetMessage(ctx, jid.String(), "m1"); err != nil {
		t.Fatal(err)
	}
	if stored.Starred {
		t.Fatal("unstarring on another device left the message starred")
	}
}

func TestMessageFromEventReadsForwardingScore(t *testing.T) {
	newEvent := func(context *waE2E.ContextInfo) *waEvents.Message {
		return &waEvents.Message{
			Info: types.MessageInfo{MessageSource: types.MessageSource{
				Chat: types.NewJID("123", types.DefaultUserServer)}, ID: "m1", Timestamp: time.Unix(100, 0)},
			Message: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				Text: proto.String("passed along"), ContextInfo: context}},
		}
	}
	// The first hop of a chain is flagged without a score, and it still has to
	// show the "Forwarded" label.
	first := messageFromEvent(newEvent(&waE2E.ContextInfo{IsForwarded: proto.Bool(true)}))
	if first.ForwardingScore != 1 {
		t.Fatalf("flagged forward scored %d, want 1", first.ForwardingScore)
	}
	long := messageFromEvent(newEvent(&waE2E.ContextInfo{
		IsForwarded: proto.Bool(true), ForwardingScore: proto.Uint32(7)}))
	if long.ForwardingScore != 7 {
		t.Fatalf("forwarding score = %d, want 7", long.ForwardingScore)
	}
	plain := messageFromEvent(newEvent(nil))
	if plain.ForwardingScore != 0 {
		t.Fatalf("an ordinary message scored %d, want 0", plain.ForwardingScore)
	}
}

func TestStarPatchKeyLeavesTheSenderSlotEmptyExceptForGroupMessages(t *testing.T) {
	direct := types.NewJID("123", types.DefaultUserServer)
	group := types.NewJID("456", types.GroupServer)
	participant := types.NewJID("789", types.DefaultUserServer)
	// WhatsApp reads the literal "0" as "this key needs no sender". An empty
	// JID serialises to "" instead, and the server accepts that key silently
	// while the phone never matches it, so the star simply never appears.
	for _, tc := range []struct {
		name      string
		chat      types.JID
		senderJID string
		fromMe    bool
		want      string
	}{
		{"own message in a direct chat", direct, "", true, "0"},
		{"their message in a direct chat", direct, direct.String(), false, "0"},
		{"own message in a group", group, "", true, "0"},
		{"someone else's group message", group, participant.String(), false, participant.String()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sender, err := starSenderJID(tc.chat, tc.senderJID, tc.fromMe)
			if err != nil {
				t.Fatal(err)
			}
			patch := appstate.BuildStar(tc.chat, sender, "m1", tc.fromMe, true)
			if len(patch.Mutations) != 1 {
				t.Fatalf("patch carries %d mutations, want 1", len(patch.Mutations))
			}
			index := patch.Mutations[0].Index
			if len(index) != 5 {
				t.Fatalf("index = %v, want 5 elements", index)
			}
			if index[4] != tc.want {
				t.Fatalf("sender slot = %q, want %q (index %v)", index[4], tc.want, index)
			}
		})
	}
}

func TestReplyCarriesAnExcerptOfTheQuotedMessage(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	chat := types.NewJID("123", types.DefaultUserServer)
	if err := st.UpsertMessage(ctx, model.Message{
		ID: "quoted", ChatJID: chat.String(), SenderJID: chat.String(), SenderName: "Alice",
		Timestamp: 1, Kind: "text", Body: "the original message", Status: "received",
	}, "Alice", false); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st, subs: make(map[uint64]func(gateway.Event))}

	reply := model.Message{ID: "answer", ChatJID: chat.String(), ReplyTo: "quoted"}
	filled := c.withReplyPreview(ctx, reply)
	if filled.ReplyPreview != "the original message" || filled.ReplySender != "Alice" || filled.ReplyFromMe {
		t.Fatalf("a stored quote should describe itself: %#v", filled)
	}

	// Nothing to look up: the reply keeps whatever the message carried, which
	// is the copy WhatsApp attaches to it.
	unknown := model.Message{ID: "answer", ChatJID: chat.String(), ReplyTo: "never-synced",
		ReplyPreview: "from the context", ReplySender: "456"}
	kept := c.withReplyPreview(ctx, unknown)
	if kept.ReplyPreview != "from the context" || kept.ReplySender != "456" {
		t.Fatalf("an unknown quote should keep the attached copy: %#v", kept)
	}
}

func TestMessageFromEventDescribesTheQuotedMessageItCarries(t *testing.T) {
	evt := &waEvents.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{
			Chat:   types.NewJID("123", types.DefaultUserServer),
			Sender: types.NewJID("456", types.DefaultUserServer)},
			ID: "m1", Timestamp: time.Unix(100, 0)},
		Message: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String("answering"),
			ContextInfo: &waE2E.ContextInfo{
				StanzaID:      proto.String("prior"),
				Participant:   proto.String("789@s.whatsapp.net"),
				QuotedMessage: &waE2E.Message{Conversation: proto.String("  what was said before  ")},
			}}},
	}
	m := messageFromEvent(evt)
	if m.ReplyTo != "prior" || m.ReplyPreview != "what was said before" || m.ReplySender != "789" {
		t.Fatalf("unexpected reply context: %#v", m)
	}

	// A quoted picture has no words of its own.
	evt.Message.ExtendedTextMessage.ContextInfo.QuotedMessage = &waE2E.Message{
		ImageMessage: &waE2E.ImageMessage{Mimetype: proto.String("image/jpeg")}}
	if m := messageFromEvent(evt); m.ReplyPreview != "Image" {
		t.Fatalf("a quoted image should say so: %q", m.ReplyPreview)
	}
}

func TestHistorySyncKeepsTheReactionsAMessageAlreadyHad(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	const chat = "972500000000-1600000000@g.us"
	c := &Client{store: st}

	// A reaction is its own message, so one left before this device was linked
	// arrives only here, attached to the message it was left on.
	c.handleHistorySync(&waEvents.HistorySync{Data: &waHistorySync.HistorySync{
		SyncType: waHistorySync.HistorySync_INITIAL_BOOTSTRAP.Enum(),
		Conversations: []*waHistorySync.Conversation{{
			ID: proto.String(chat),
			Messages: []*waHistorySync.HistorySyncMsg{{Message: &waWeb.WebMessageInfo{
				Key: &waCommon.MessageKey{
					ID:          proto.String("MSG1"),
					RemoteJID:   proto.String(chat),
					FromMe:      proto.Bool(false),
					Participant: proto.String("alice@s.whatsapp.net"),
				},
				MessageTimestamp: proto.Uint64(1_700_000_000),
				PushName:         proto.String("Alice"),
				Message:          &waE2E.Message{Conversation: proto.String("good morning")},
				Reactions: []*waWeb.Reaction{
					{
						Key: &waCommon.MessageKey{
							ID:          proto.String("REACT1"),
							RemoteJID:   proto.String(chat),
							Participant: proto.String("bob@s.whatsapp.net"),
						},
						Text:              proto.String("👍"),
						SenderTimestampMS: proto.Int64(1_700_000_005_000),
					},
					{
						Key: &waCommon.MessageKey{
							ID:          proto.String("REACT2"),
							RemoteJID:   proto.String(chat),
							Participant: proto.String("carol@s.whatsapp.net"),
						},
						Text:              proto.String("❤️"),
						SenderTimestampMS: proto.Int64(1_700_000_006_000),
					},
				},
			}}},
		}},
	}})

	page, err := st.ListMessages(ctx, chat, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 {
		t.Fatalf("the history message was not stored: %#v", page.Messages)
	}
	reactions := page.Messages[0].Reactions
	if len(reactions) != 2 {
		t.Fatalf("a message everybody reacted to came back with %d reactions", len(reactions))
	}
	byEmoji := map[string]string{}
	for _, reaction := range reactions {
		byEmoji[reaction.Emoji] = reaction.SenderJID
	}
	if byEmoji["👍"] != "bob@s.whatsapp.net" || byEmoji["❤️"] != "carol@s.whatsapp.net" {
		t.Fatalf("the reactions came back from the wrong people: %#v", reactions)
	}
	if reactions[0].Timestamp == 0 {
		t.Fatalf("a reaction came back without the time it was left: %#v", reactions[0])
	}
}

func TestReactionBackfillRefreshesTheBusiestChatsOnce(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	for i, jid := range []string{"quiet@s.whatsapp.net", "busy@s.whatsapp.net", "busiest@s.whatsapp.net"} {
		if err := st.UpsertChat(ctx, model.Chat{JID: jid, LastMessageAt: int64(i+1) * 1000}); err != nil {
			t.Fatal(err)
		}
		if err := st.UpsertMessage(ctx, model.Message{ID: "m" + jid, ChatJID: jid, SenderJID: jid,
			Kind: "text", Body: "hello", Timestamp: int64(i+1) * 1000}, "", false); err != nil {
			t.Fatal(err)
		}
	}
	c := &Client{store: st}
	var refreshed []string
	refresh := func(_ context.Context, chatJID string, _ int) error {
		refreshed = append(refreshed, chatJID)
		return nil
	}

	// Reactions left before this version were dropped, and nothing arriving
	// later mentions them, so the recent page is asked for again.
	c.backfillReactionsWith(ctx, refresh, 2, 0)
	if len(refreshed) != 2 {
		t.Fatalf("asked for %d pages instead of the two busiest chats: %v", len(refreshed), refreshed)
	}
	if refreshed[0] != "busiest@s.whatsapp.net" || refreshed[1] != "busy@s.whatsapp.net" {
		t.Fatalf("the wrong conversations were refreshed: %v", refreshed)
	}

	// Reconnecting is routine. Asking WhatsApp for the same pages on every
	// connection would be a repeated request for history nobody is waiting for.
	refreshed = nil
	c.backfillReactionsWith(ctx, refresh, 2, 0)
	if len(refreshed) != 0 {
		t.Fatalf("the backfill ran a second time: %v", refreshed)
	}
}

func TestReactionBackfillDoesNotRunBesideItself(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	const jid = "busy@s.whatsapp.net"
	if err := st.UpsertChat(ctx, model.Chat{JID: jid, LastMessageAt: 1000}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertMessage(ctx, model.Message{ID: "m1", ChatJID: jid, SenderJID: jid,
		Kind: "text", Body: "hello", Timestamp: 1000}, "", false); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}

	// The backfill outlives the connection sweep that started it. A reconnect
	// while it is still running must not ask for the same pages again: the
	// metadata that stops it is only written once it is finished.
	var mu sync.Mutex
	var requests int
	started := make(chan struct{})
	release := make(chan struct{})
	refresh := func(context.Context, string, int) error {
		mu.Lock()
		requests++
		first := requests == 1
		mu.Unlock()
		if first {
			close(started)
			<-release
		}
		return nil
	}
	go c.backfillReactionsWith(ctx, refresh, 5, 0)
	<-started
	c.backfillReactionsWith(ctx, refresh, 5, 0)
	close(release)

	mu.Lock()
	defer mu.Unlock()
	if requests != 1 {
		t.Fatalf("a second backfill asked for %d pages while the first was running", requests)
	}
}

func TestAppStateHashMismatchAsksThePhoneAndStaysQuiet(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	requests := 0
	c := &Client{store: st, subs: make(map[uint64]func(gateway.Event))}
	c.fetchAppState = func(context.Context, appstate.WAPatchName, bool, bool) error {
		return fmt.Errorf("failed to decode app state regular patches: failed to verify patch v156: %w",
			appstate.ErrMismatchingLTHash)
	}
	c.sendPeerMessage = func(_ context.Context, message *waE2E.Message) (whatsmeow.SendResponse, error) {
		requests++
		if message.GetProtocolMessage().GetPeerDataOperationRequestMessage().
			GetSyncdCollectionFatalRecoveryRequest().GetCollectionName() != string(appstate.WAPatchRegular) {
			t.Fatalf("the phone was asked for the wrong collection: %v", message)
		}
		return whatsmeow.SendResponse{}, nil
	}
	var shouted []gateway.Event
	c.Subscribe(func(event gateway.Event) {
		if event.Name == "daemon.error" {
			shouted = append(shouted, event)
		}
	})

	c.backfillCallLogs()
	if requests != 1 {
		t.Fatalf("a collection the server could not sign should be asked of the phone once, got %d", requests)
	}
	if len(shouted) != 0 {
		t.Fatalf("a background sync nobody asked for put an error across the window: %#v", shouted)
	}

	// A phone that has not answered yet must not be asked again on every
	// reconnection, and the collection must not be torn down and half-applied
	// again either: that is how pinned conversations went missing.
	fetches := 0
	previous := c.fetchAppState
	c.fetchAppState = func(ctx context.Context, name appstate.WAPatchName, full, only bool) error {
		fetches++
		return previous(ctx, name, full, only)
	}
	c.backfillCallLogs()
	if requests != 1 {
		t.Fatalf("the phone was asked again within the day: %d requests", requests)
	}
	if fetches != 0 {
		t.Fatalf("the collection was fetched again while the phone had not answered: %d", fetches)
	}

	value, _, err := st.Metadata(context.Background(), appStateRecoveryMetadataKey(appstate.WAPatchRegular))
	if err != nil || value == "" {
		t.Fatalf("the request was not remembered: %q err=%v", value, err)
	}
}

func TestAppStateFailureThatIsNotAHashMismatchIsStillReported(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	c := &Client{store: st, subs: make(map[uint64]func(gateway.Event))}
	c.fetchAppState = func(context.Context, appstate.WAPatchName, bool, bool) error {
		return errors.New("websocket disconnected")
	}
	c.sendPeerMessage = func(context.Context, *waE2E.Message) (whatsmeow.SendResponse, error) {
		t.Fatal("a plain failure must not ask the phone for a recovery copy")
		return whatsmeow.SendResponse{}, nil
	}
	var shouted []gateway.Event
	c.Subscribe(func(event gateway.Event) {
		if event.Name == "daemon.error" {
			shouted = append(shouted, event)
		}
	})
	c.backfillChatSettings()
	if len(shouted) != 1 {
		t.Fatalf("a failure that is not a hash mismatch was swallowed: %#v", shouted)
	}
}

func TestHashMismatchIsRecognisedThroughWrapping(t *testing.T) {
	wrapped := fmt.Errorf("failed to decode app state %s patches: %w",
		appstate.WAPatchRegular, fmt.Errorf("failed to verify patch v156: %w", appstate.ErrMismatchingLTHash))
	if !isAppStateHashMismatch(wrapped) {
		t.Fatal("the mismatch the server reports has to be recognised through whatsmeow's wrapping")
	}
	if isAppStateHashMismatch(appstate.ErrKeyNotFound) {
		t.Fatal("a missing key is not a hash mismatch")
	}
}

// An edit arrives wrapped in editedMessage. The library unwraps that much and
// leaves a protocol envelope carrying the key of the message being corrected
// and the text replacing it. Reading only the key leaves an envelope that
// matches no message kind, so the correction used to be discarded and the
// reader went on seeing what was written first.
func TestEditCarriesItsNewTextOntoTheOriginalMessage(t *testing.T) {
	chat := types.NewJID("123", types.DefaultUserServer)
	edit := &waEvents.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: chat},
			ID:            "edit-stanza",
			Timestamp:     time.Now(),
		},
		IsEdit: true,
		Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
			Type: waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
			Key:  &waCommon.MessageKey{ID: proto.String("original")},
			EditedMessage: &waE2E.Message{
				Conversation: proto.String("the corrected text"),
			},
		}},
	}
	m := messageFromEvent(edit)
	if m.ID != "original" {
		t.Fatalf("the edit did not land on the message it corrects: %q", m.ID)
	}
	if m.Body != "the corrected text" {
		t.Fatalf("the edit did not carry its new text: %#v", m)
	}
	if m.Kind != "text" {
		t.Fatalf("the edit was not recognised as a message: %#v", m)
	}
	if !m.Edited {
		t.Fatal("the message is not marked as edited")
	}
}

// The same correction sent as formatted text, which is how a message carrying
// a mention or a link is edited.
func TestEditCarriesExtendedText(t *testing.T) {
	chat := types.NewJID("123", types.DefaultUserServer)
	edit := &waEvents.Message{
		Info:   types.MessageInfo{MessageSource: types.MessageSource{Chat: chat}, ID: "edit-stanza", Timestamp: time.Now()},
		IsEdit: true,
		Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
			Type: waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
			Key:  &waCommon.MessageKey{ID: proto.String("original")},
			EditedMessage: &waE2E.Message{
				ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("corrected, with a link")},
			},
		}},
	}
	m := messageFromEvent(edit)
	if m.ID != "original" || m.Body != "corrected, with a link" || m.Kind != "text" || !m.Edited {
		t.Fatalf("a formatted edit was not applied to the original message: %#v", m)
	}
}

func TestInitialHistorySyncDropsBadgesThePhoneHasCleared(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	const jid = "alice@s.whatsapp.net"
	// What a conversation looks like after the app has been away: one message
	// this device saw read, then everything that arrived while it was gone,
	// which history delivers as merely received however long ago the phone
	// read it.
	for _, msg := range []model.Message{
		{ID: "read-before-the-gap", ChatJID: jid, Timestamp: 100, Kind: "text", Body: "one", Status: "read"},
		{ID: "while-away-1", ChatJID: jid, Timestamp: 200, Kind: "text", Body: "two", Status: "received"},
		{ID: "while-away-2", ChatJID: jid, Timestamp: 300, Kind: "text", Body: "three", Status: "received"},
		{ID: "while-away-3", ChatJID: jid, Timestamp: 400, Kind: "text", Body: "four", Status: "received"},
	} {
		if err := st.UpsertMessage(ctx, msg, "Alice", false); err != nil {
			t.Fatal(err)
		}
	}
	c := &Client{store: st}
	c.handleHistorySync(&waEvents.HistorySync{Data: &waHistorySync.HistorySync{
		SyncType: waHistorySync.HistorySync_INITIAL_BOOTSTRAP.Enum(),
		Conversations: []*waHistorySync.Conversation{{
			ID:               proto.String(jid),
			LastMsgTimestamp: proto.Uint64(1),
			UnreadCount:      proto.Uint32(1),
		}},
	}})
	chat, err := st.GetChat(ctx, jid)
	if err != nil {
		t.Fatal(err)
	}
	if chat.UnreadCount != 1 {
		t.Fatalf("chat shows %d unread messages, want the 1 the phone counts", chat.UnreadCount)
	}
}

func TestOnDemandHistoryPageDoesNotClearUnreadMessages(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	const jid = "alice@s.whatsapp.net"
	for _, msg := range []model.Message{
		{ID: "one", ChatJID: jid, Timestamp: 100, Kind: "text", Body: "one", Status: "received"},
		{ID: "two", ChatJID: jid, Timestamp: 200, Kind: "text", Body: "two", Status: "received"},
	} {
		if err := st.UpsertMessage(ctx, msg, "Alice", false); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.ApplyChatSnapshot(ctx, model.Chat{JID: jid, LastMessageAt: 200, UnreadCount: 2}); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}
	c.handleHistorySync(&waEvents.HistorySync{Data: &waHistorySync.HistorySync{
		SyncType: waHistorySync.HistorySync_ON_DEMAND.Enum(),
		Conversations: []*waHistorySync.Conversation{{
			ID:               proto.String(jid),
			LastMsgTimestamp: proto.Uint64(1),
		}},
	}})
	chat, err := st.GetChat(ctx, jid)
	if err != nil {
		t.Fatal(err)
	}
	if chat.UnreadCount != 2 {
		t.Fatalf("an on-demand page changed the unread count to %d, want 2", chat.UnreadCount)
	}
}

func TestAMessageUnderTheOtherAddressJoinsTheSameConversation(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	phone := types.NewJID("972502215544", types.DefaultUserServer)
	hidden := types.NewJID("123456789012345", types.HiddenUserServer)
	// The conversation as this device already knows it: addressed by phone
	// number, with history in it.
	if err := st.UpsertMessage(ctx, model.Message{ID: "earlier", ChatJID: phone.String(), Timestamp: 100, Kind: "text", Body: "before", Status: "received"}, "Max Komp", false); err != nil {
		t.Fatal(err)
	}
	// A new message alerts the reader, and that path wants a context and a
	// notification server of its own; neither is what this test is about.
	c := &Client{store: st, baseCtx: ctx, notifier: &refusingNotifier{}, subs: map[uint64]func(gateway.Event){}}
	// The same person writes again, this time addressed by LID, which is how a
	// freshly linked device is addressed before it has fetched the contact.
	c.handleMessage(&waEvents.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{
			Chat: hidden, Sender: hidden, SenderAlt: phone, AddressingMode: types.AddressingModeLID,
		}, ID: "later", PushName: "Max Komp", Timestamp: time.UnixMilli(200)},
		Message: &waE2E.Message{Conversation: proto.String("after")},
	})
	chats, err := st.ListChats(ctx, 20, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 1 {
		t.Fatalf("one person opened %d conversations: %#v", len(chats), chats)
	}
	page, err := st.ListMessages(ctx, hidden.String(), 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 2 {
		t.Fatalf("conversation holds %d messages, want both: %#v", len(page.Messages), page.Messages)
	}
	if st.CanonicalChatJID(ctx, phone.String()) != hidden.String() {
		t.Fatalf("phone address still opens its own conversation: %q", st.CanonicalChatJID(ctx, phone.String()))
	}
}

func TestHistorySyncPutsBothAddressesOfOnePersonInOneConversation(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	phone := types.NewJID("972502215544", types.DefaultUserServer)
	hidden := types.NewJID("123456789012345", types.HiddenUserServer)
	if err := st.UpsertMessage(ctx, model.Message{ID: "earlier", ChatJID: phone.String(), Timestamp: 100, Kind: "text", Body: "before", Status: "received"}, "Max Komp", false); err != nil {
		t.Fatal(err)
	}
	// History names a conversation by one address only, so the device's own
	// mapping is the only thing that can pair it with the other.
	c := &Client{store: st, lookupIdentity: func(_ context.Context, jid types.JID) types.JID {
		if jid.Server == types.HiddenUserServer {
			return phone
		}
		return hidden
	}}
	c.handleHistorySync(&waEvents.HistorySync{Data: &waHistorySync.HistorySync{
		SyncType: waHistorySync.HistorySync_INITIAL_BOOTSTRAP.Enum(),
		Conversations: []*waHistorySync.Conversation{{
			ID:               proto.String(hidden.String()),
			Name:             proto.String("Max Komp"),
			LastMsgTimestamp: proto.Uint64(1),
		}},
	}})
	chats, err := st.ListChats(ctx, 20, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 1 {
		t.Fatalf("one person opened %d conversations: %#v", len(chats), chats)
	}
	if st.CanonicalChatJID(ctx, phone.String()) != hidden.String() {
		t.Fatalf("phone address still opens its own conversation: %q", st.CanonicalChatJID(ctx, phone.String()))
	}
}

// A history conversation carries its other address, and that is enough to pair
// the two even before the device's own mapping has it.
func TestHistorySyncPairsTheAddressesAConversationCarries(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	phone := types.NewJID("972502215544", types.DefaultUserServer)
	hidden := types.NewJID("123456789012345", types.HiddenUserServer)
	if err := st.UpsertMessage(ctx, model.Message{ID: "earlier", ChatJID: phone.String(), Timestamp: 100, Kind: "text", Body: "before", Status: "received"}, "Max Komp", false); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st, lookupIdentity: func(context.Context, types.JID) types.JID { return types.JID{} }}
	c.handleHistorySync(&waEvents.HistorySync{Data: &waHistorySync.HistorySync{
		SyncType: waHistorySync.HistorySync_INITIAL_BOOTSTRAP.Enum(),
		Conversations: []*waHistorySync.Conversation{{
			ID:               proto.String(hidden.String()),
			PnJID:            proto.String(phone.String()),
			Name:             proto.String("Max Komp"),
			LastMsgTimestamp: proto.Uint64(1),
		}},
	}})
	if got := st.CanonicalChatJID(ctx, phone.String()); got != hidden.String() {
		t.Fatalf("the phone address still opens its own conversation: %q", got)
	}
}

func TestAMessageUnderTheOtherAddressArrivesUnderTheStoredConversation(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	// An avatar on file keeps the notification from fetching one.
	if err := st.UpsertChat(ctx, model.Chat{JID: "alice@lid", Title: "Alice", AvatarPath: "/nonexistent/alice.jpg"}); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkChatAliases(ctx, "alice@lid", "15551234567@s.whatsapp.net"); err != nil {
		t.Fatal(err)
	}
	notifier := &recordingNotifier{got: make(chan notify.Message, 1)}
	c := &Client{store: st, baseCtx: ctx, notifier: notifier, subs: make(map[uint64]func(gateway.Event))}
	var upserted []model.Message
	var notified []string
	c.Subscribe(func(event gateway.Event) {
		switch event.Name {
		case "message.upsert":
			upserted = append(upserted, event.Data.(model.Message))
		case "notification.received":
			notified = append(notified, event.Data.(map[string]string)["chat_jid"])
		}
	})
	phone := types.NewJID("15551234567", types.DefaultUserServer)
	c.handleMessage(&waEvents.Message{
		Info:    types.MessageInfo{MessageSource: types.MessageSource{Chat: phone, Sender: phone}, ID: "hello-1", Timestamp: time.UnixMilli(5)},
		Message: &waE2E.Message{Conversation: proto.String("hello")},
	})
	// The window matches answers to the open conversation by this address;
	// the one the message arrived under would have it drop them.
	if len(upserted) != 1 || upserted[0].ChatJID != "alice@lid" {
		t.Fatalf("message.upsert = %#v, want it under alice@lid", upserted)
	}
	stored, err := st.GetMessage(ctx, "alice@lid", "hello-1")
	if err != nil || stored.ChatJID != "alice@lid" {
		t.Fatalf("stored message = %#v, %v", stored, err)
	}
	// A click on the notification opens the conversation at this address.
	if len(notified) != 1 || notified[0] != "alice@lid" {
		t.Fatalf("notification.received chat_jid = %q, want alice@lid", notified)
	}
	select {
	case shown := <-notifier.got:
		if shown.ChatJID != "alice@lid" {
			t.Fatalf("desktop notification opens %q, want alice@lid", shown.ChatJID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no desktop notification was shown")
	}
}

type recordingNotifier struct{ got chan notify.Message }

func (r *recordingNotifier) Notify(_ context.Context, message notify.Message) error {
	r.got <- message
	return nil
}
func (r *recordingNotifier) Presents() bool { return true }
func (r *recordingNotifier) Close() error   { return nil }

// A newly linked device is sent push names in a history sync of their own,
// after the connect-time directory sync has already run.
func TestPushNameHistorySyncNamesPlaceholderChats(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	for _, chat := range []model.Chat{
		{JID: "179452491378772@lid"},
		{JID: "15551234567@s.whatsapp.net", Title: "15551234567"},
		{JID: "1234@lid", Title: "Saved name"},
	} {
		if err := st.UpsertChat(ctx, chat); err != nil {
			t.Fatal(err)
		}
	}
	c := &Client{store: st, subs: make(map[uint64]func(gateway.Event))}
	var emitted []string
	c.Subscribe(func(event gateway.Event) { emitted = append(emitted, event.Name) })
	c.handleHistorySync(&waEvents.HistorySync{Data: &waHistorySync.HistorySync{
		SyncType: waHistorySync.HistorySync_PUSH_NAME.Enum(),
		Pushnames: []*waHistorySync.Pushname{
			{ID: proto.String("179452491378772@lid"), Pushname: proto.String("Bancolombia")},
			{ID: proto.String("15551234567@s.whatsapp.net"), Pushname: proto.String(" Alice ")},
			{ID: proto.String("1234@lid"), Pushname: proto.String("Weaker name")},
			{ID: proto.String("120363000000000001@g.us"), Pushname: proto.String("Not a person")},
			{ID: proto.String("not a jid"), Pushname: proto.String("Nobody")},
		},
	}})
	for jid, want := range map[string]string{
		"179452491378772@lid":        "Bancolombia",
		"15551234567@s.whatsapp.net": "Alice",
		"1234@lid":                   "Saved name",
	} {
		chat, err := st.GetChat(ctx, jid)
		if err != nil || chat.Title != want {
			t.Fatalf("%s: want title %q, got chat=%#v err=%v", jid, want, chat, err)
		}
	}
	if _, err := st.GetChat(ctx, "120363000000000001@g.us"); err == nil {
		t.Fatal("a push name created a group chat")
	}
	updated := false
	for _, name := range emitted {
		updated = updated || name == "chat.updated"
	}
	if !updated {
		t.Fatalf("no chat.updated event, so the list would not refresh: %v", emitted)
	}
}

// whatsmeow reports a chat put in or taken out of a list as its own event.
func TestAChatPutInAListOnThePhoneIsInItHere(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	c := &Client{store: st, subs: make(map[uint64]func(gateway.Event))}
	jid := types.NewJID("123", types.DefaultUserServer)
	c.handleEvent(&waEvents.LabelEdit{LabelID: "5", Action: &waSyncAction.LabelEditAction{Name: proto.String("Work")}})
	c.handleEvent(&waEvents.LabelAssociationChat{JID: jid, LabelID: "5", Action: &waSyncAction.LabelAssociationAction{Labeled: proto.Bool(true)}})
	if ids, err := st.ChatLabelIDs(ctx, jid.String()); err != nil || len(ids) != 1 || ids[0] != "5" {
		t.Fatalf("after labelling, the chat is in %v (%v), want [5]", ids, err)
	}
	c.handleEvent(&waEvents.LabelAssociationChat{JID: jid, LabelID: "5", Action: &waSyncAction.LabelAssociationAction{Labeled: proto.Bool(false)}})
	if ids, err := st.ChatLabelIDs(ctx, jid.String()); err != nil || len(ids) != 0 {
		t.Fatalf("after unlabelling, the chat is in %v (%v), want none", ids, err)
	}
}

func TestBuiltInListsAreNotListedNextToTheDefaultFilters(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	c := &Client{store: st, subs: make(map[uint64]func(gateway.Event))}
	edit := func(id, name string, kind waSyncAction.LabelEditAction_ListType, active *bool) {
		c.handleEvent(&waEvents.LabelEdit{LabelID: id, Action: &waSyncAction.LabelEditAction{
			Name: proto.String(name), Type: kind.Enum(), IsActive: active,
		}})
	}
	// A phone set to Spanish sends its built-in lists under Spanish names.
	edit("1", "No leídos", waSyncAction.LabelEditAction_UNREAD, nil)
	edit("2", "Favoritos", waSyncAction.LabelEditAction_FAVORITES, nil)
	edit("3", "Grupos", waSyncAction.LabelEditAction_GROUPS, nil)
	edit("4", "Comunidades", waSyncAction.LabelEditAction_COMMUNITY, nil)
	edit("5", "Work", waSyncAction.LabelEditAction_CUSTOM, nil)
	edit("6", "Old list", waSyncAction.LabelEditAction_NONE, nil)
	edit("7", "Switched off", waSyncAction.LabelEditAction_CUSTOM, proto.Bool(false))
	labels, err := st.ListLabels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, label := range labels {
		names = append(names, label.Name)
	}
	if fmt.Sprint(names) != "[Work Old list]" {
		t.Fatalf("lists = %v, want only the account's own lists", names)
	}
	if untyped, err := st.HasUntypedLabels(context.Background()); err != nil || untyped {
		t.Fatalf("lists that arrived with a kind count as untyped: %v %v", untyped, err)
	}
}

func TestListsStoredBeforeTheirKindAreFetchedAgainOnce(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	fetches := 0
	c := &Client{store: st, subs: make(map[uint64]func(gateway.Event))}
	c.fetchAppState = func(_ context.Context, name appstate.WAPatchName, full, _ bool) error {
		fetches++
		if name != appstate.WAPatchRegular || !full {
			t.Fatalf("fetched %s (full %v), want a full copy of the regular collection", name, full)
		}
		// The fresh copy says what the stored list really is.
		c.handleEvent(&waEvents.LabelEdit{LabelID: "1", Action: &waSyncAction.LabelEditAction{
			Name: proto.String("No leídos"), Type: waSyncAction.LabelEditAction_UNREAD.Enum(),
		}})
		return nil
	}
	c.backfillLabelTypes()
	if fetches != 0 {
		t.Fatalf("a profile without stored lists fetched %d times", fetches)
	}
	// List 9 is not in the fresh copy, so it stays untyped; that must not
	// make every connection fetch the collection again.
	for _, id := range []string{"1", "9"} {
		if err := st.UpsertLabel(ctx, model.Label{ID: id, Name: "List " + id, ListType: -1}, false); err != nil {
			t.Fatal(err)
		}
	}
	c.backfillLabelTypes()
	c.backfillLabelTypes()
	if fetches != 1 {
		t.Fatalf("fetches = %d, want exactly one", fetches)
	}
	labels, err := st.ListLabels(ctx)
	if err != nil || len(labels) != 1 || labels[0].ID != "9" {
		t.Fatalf("after the fresh copy lists = %v (%v), want the built-in one hidden and list 9 kept", labels, err)
	}
}

func businessEvent(msg *waE2E.Message) *waEvents.Message {
	return &waEvents.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{
		Chat: types.NewJID("573000000000", types.DefaultUserServer), Sender: types.NewJID("573000000000", types.DefaultUserServer),
	}, ID: "biz", Timestamp: time.Unix(100, 0)}, Message: msg}
}

// A business announcement is a template with no buttons. It was dropped
// before the store, so a message the phone and WhatsApp Web showed was missing.
func TestABusinessTemplateWithoutButtonsIsKept(t *testing.T) {
	m := messageFromEvent(businessEvent(&waE2E.Message{TemplateMessage: &waE2E.TemplateMessage{
		Format: &waE2E.TemplateMessage_HydratedFourRowTemplate_{
			HydratedFourRowTemplate: &waE2E.TemplateMessage_HydratedFourRowTemplate{
				HydratedContentText: proto.String("¡Hola Buenas tardes! 👋\nQueremos compartirte una información importante."),
				HydratedFooterText:  proto.String("Cordialmente, BeFast."),
			},
		},
	}}))
	if m.Kind != "text" || m.Prompt != nil {
		t.Fatalf("kind %q prompt %+v, want plain text", m.Kind, m.Prompt)
	}
	if m.Body != "¡Hola Buenas tardes! 👋\nQueremos compartirte una información importante.\nCordialmente, BeFast." {
		t.Fatalf("body %q", m.Body)
	}
	interactive := messageFromEvent(businessEvent(&waE2E.Message{TemplateMessage: &waE2E.TemplateMessage{
		Format: &waE2E.TemplateMessage_InteractiveMessageTemplate{
			InteractiveMessageTemplate: &waE2E.InteractiveMessage{Body: &waE2E.InteractiveMessage_Body{Text: proto.String("Horario")}},
		},
	}}))
	if interactive.Kind != "text" || interactive.Body != "Horario" {
		t.Fatalf("interactive template = %q %q", interactive.Kind, interactive.Body)
	}
}

// The picture above a template's text was never read, so it never showed.
func TestABusinessTemplatePictureIsAnAttachment(t *testing.T) {
	evt := businessEvent(&waE2E.Message{TemplateMessage: &waE2E.TemplateMessage{
		HydratedTemplate: &waE2E.TemplateMessage_HydratedFourRowTemplate{
			Title: &waE2E.TemplateMessage_HydratedFourRowTemplate_ImageMessage{ImageMessage: &waE2E.ImageMessage{
				Mimetype: proto.String("image/jpeg"), FileLength: proto.Uint64(42), DirectPath: proto.String("/v/x"),
			}},
			HydratedContentText: proto.String("Horario navideño"),
			HydratedButtons: []*waE2E.HydratedTemplateButton{{HydratedButton: &waE2E.HydratedTemplateButton_QuickReplyButton{
				QuickReplyButton: &waE2E.HydratedTemplateButton_HydratedQuickReplyButton{ID: proto.String("q"), DisplayText: proto.String("Ok")},
			}}},
		},
	}})
	m := messageFromEvent(evt)
	if m.Kind != "image" || m.Body != "Horario navideño" || m.MediaSize != 42 {
		t.Fatalf("message = kind %q body %q size %d, want the picture with its text", m.Kind, m.Body, m.MediaSize)
	}
	if m.Prompt == nil || len(m.Prompt.Choices) != 1 {
		t.Fatalf("the quick reply under the picture was lost: %+v", m.Prompt)
	}
	// The stored payload is what later downloads read the attachment from.
	if downloadableFromMessage(evt.Message) == nil {
		t.Fatal("the payload kept for downloads has no attachment in it")
	}
}

// The phone read the chat, and its receipt named a message this device never
// stored. The chat must still be read here, but a message that arrived after
// the reading must stay unread.
func TestReadingOnThePhoneClearsUnreadWhenTheNewestMessageIsMissing(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	jid := types.NewJID("573000000000", types.DefaultUserServer)
	for _, m := range []model.Message{
		{ID: "older", ChatJID: jid.String(), SenderJID: jid.String(), Timestamp: 1000, Kind: "text", Body: "No encuentro un servicio", Status: "received"},
		{ID: "later", ChatJID: jid.String(), SenderJID: jid.String(), Timestamp: 9000, Kind: "text", Body: "after", Status: "received"},
	} {
		if err := st.UpsertMessage(ctx, m, "Be Fast", true); err != nil {
			t.Fatal(err)
		}
	}
	c := &Client{store: st}
	c.handleReceipt(&waEvents.Receipt{
		MessageSource: types.MessageSource{Chat: jid, Sender: types.NewJID("999", types.DefaultUserServer), IsFromMe: true},
		MessageIDs:    []types.MessageID{"template-never-stored"},
		Timestamp:     time.UnixMilli(5000),
		Type:          types.ReceiptTypeRead,
	})
	chat, err := st.GetChat(ctx, jid.String())
	if err != nil {
		t.Fatal(err)
	}
	if chat.UnreadCount != 1 {
		t.Fatalf("unread = %d, want only the message that came after the reading", chat.UnreadCount)
	}
	// Somebody else reading this account's message says nothing about this
	// account's own unread messages.
	c.handleReceipt(&waEvents.Receipt{
		MessageSource: types.MessageSource{Chat: jid, Sender: jid},
		MessageIDs:    []types.MessageID{"mine"},
		Timestamp:     time.UnixMilli(10000),
		Type:          types.ReceiptTypeRead,
	})
	if chat, err = st.GetChat(ctx, jid.String()); err != nil || chat.UnreadCount != 1 {
		t.Fatalf("their read receipt changed this account's unread count: %d (%v)", chat.UnreadCount, err)
	}
}

func TestStatusUpdatesFromBeforeLinkingAreKept(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	c := &Client{store: st}
	posted := time.Now().Add(-2 * time.Hour)
	c.handleHistorySync(&waEvents.HistorySync{Data: &waHistorySync.HistorySync{
		SyncType: waHistorySync.HistorySync_INITIAL_STATUS_V3.Enum(),
		StatusV3Messages: []*waWeb.WebMessageInfo{{
			Key: &waCommon.MessageKey{
				ID:          proto.String("STATUS1"),
				RemoteJID:   proto.String("status@broadcast"),
				FromMe:      proto.Bool(false),
				Participant: proto.String("573000000001@s.whatsapp.net"),
			},
			MessageTimestamp: proto.Uint64(uint64(posted.Unix())),
			PushName:         proto.String("George"),
			Message:          &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("Feliz Navidad")}},
		}},
	}})
	groups, err := st.ListStatusGroups(ctx, time.Now().Add(-24*time.Hour).UnixMilli(), 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || len(groups[0].Items) != 1 || groups[0].Items[0].Body != "Feliz Navidad" ||
		groups[0].SenderJID != "573000000001@s.whatsapp.net" {
		t.Fatalf("status groups = %+v, want George's one update", groups)
	}
}

// Android's conversation notification names each message's writer beside
// it, so the notifier gets the writer and the message apart, not only the
// "Writer: message" line the desktop shows.
func TestAGroupNotificationCarriesItsWriterApart(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	group := types.NewJID("120363000000000001", types.GroupServer)
	writer := types.NewJID("573001234567", types.DefaultUserServer)
	// Pictures on file keep the notifications from fetching them.
	for _, chat := range []model.Chat{
		{JID: group.String(), Title: "Book club", AvatarPath: "/nonexistent/group.jpg"},
		{JID: writer.String(), Title: "Carl", AvatarPath: "/nonexistent/carl.jpg"},
	} {
		if err := st.UpsertChat(ctx, chat); err != nil {
			t.Fatal(err)
		}
	}
	notifier := &recordingNotifier{got: make(chan notify.Message, 2)}
	c := &Client{store: st, baseCtx: ctx, notifier: notifier, subs: make(map[uint64]func(gateway.Event))}
	receive := func(chat types.JID, isGroup bool, id string) notify.Message {
		c.handleMessage(&waEvents.Message{
			Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: chat, Sender: writer, IsGroup: isGroup},
				ID: id, PushName: "Carl", Timestamp: time.UnixMilli(5)},
			Message: &waE2E.Message{Conversation: proto.String("see you at eight")},
		})
		select {
		case shown := <-notifier.got:
			return shown
		case <-time.After(2 * time.Second):
			t.Fatalf("no notification for %s", id)
			return notify.Message{}
		}
	}
	inGroup := receive(group, true, "group-1")
	if inGroup.Body != "Carl: see you at eight" || inGroup.Sender != "Carl" || inGroup.SenderJID == "" || inGroup.Text != "see you at eight" || !inGroup.Group {
		t.Fatalf("a group's notification: %#v", inGroup)
	}
	direct := receive(writer, false, "direct-1")
	if direct.Body != "see you at eight" || direct.Sender != "" || direct.SenderJID != "" || direct.Text != "see you at eight" || direct.Group {
		t.Fatalf("a one-to-one notification: %#v", direct)
	}
}

// WhatsApp shows an edited message at the time it was sent, with "Edited"
// beside it. Taking the edit's own time moved the message and showed when it
// was corrected instead.
func TestAnEditKeepsTheTimeTheMessageWasSent(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	chat := types.NewJID("573001234567", types.DefaultUserServer)
	sent := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := st.UpsertMessage(ctx, model.Message{ID: "original", ChatJID: chat.String(), SenderJID: chat.String(), Timestamp: sent.UnixMilli(), Kind: "text", Body: "first words", Status: "received"}, "Karen", false); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}
	c.handleMessage(&waEvents.Message{
		Info:   types.MessageInfo{MessageSource: types.MessageSource{Chat: chat, Sender: chat}, ID: "edit-stanza", Timestamp: sent.Add(2 * time.Minute)},
		IsEdit: true,
		Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
			Type:          waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
			Key:           &waCommon.MessageKey{ID: proto.String("original")},
			EditedMessage: &waE2E.Message{Conversation: proto.String("better words")},
		}},
	})
	got, err := st.GetMessage(ctx, chat.String(), "original")
	if err != nil {
		t.Fatal(err)
	}
	if got.Body != "better words" || !got.Edited || got.Timestamp != sent.UnixMilli() {
		t.Fatalf("the edited message: body %q edited %v at %v, sent at %v", got.Body, got.Edited, time.UnixMilli(got.Timestamp), sent)
	}
}

// Only the writer may edit a message, as in WhatsApp's apps. Anyone in a group
// could otherwise send an edit keyed to another member's message and put their
// own words into it.
func TestOnlyTheWriterCanEditTheirMessageInAGroup(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	group := types.NewJID("120363000000000001", types.GroupServer)
	writer := types.NewJID("573001110001", types.DefaultUserServer)
	other := types.NewJID("573001110002", types.DefaultUserServer)
	sent := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := st.UpsertMessage(ctx, model.Message{ID: "original", ChatJID: group.String(), SenderJID: writer.String(), Timestamp: sent.UnixMilli(), Kind: "text", Body: "what I wrote", Status: "received"}, "", false); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st}
	edit := func(id string, from types.JID, text string) {
		c.handleMessage(&waEvents.Message{
			Info:   types.MessageInfo{MessageSource: types.MessageSource{Chat: group, Sender: from, IsGroup: true}, ID: types.MessageID("edit-" + text), PushName: "Ana", Timestamp: sent.Add(time.Minute)},
			IsEdit: true,
			Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
				Type:          waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
				Key:           &waCommon.MessageKey{ID: proto.String(id)},
				EditedMessage: &waE2E.Message{Conversation: proto.String(text)},
			}},
		})
	}
	edit("original", other, "words put in my mouth")
	if got, _ := st.GetMessage(ctx, group.String(), "original"); got.Body != "what I wrote" || got.Edited {
		t.Fatalf("another member's edit was taken: %q edited %v", got.Body, got.Edited)
	}
	onAnotherDevice := writer
	onAnotherDevice.Device = 5
	edit("original", onAnotherDevice, "what I meant")
	if got, _ := st.GetMessage(ctx, group.String(), "original"); got.Body != "what I meant" || !got.Edited {
		t.Fatalf("the writer's own edit was refused: %q edited %v", got.Body, got.Edited)
	}
	edit("never-seen", other, "a message nobody wrote")
	if got, err := st.GetMessage(ctx, group.String(), "never-seen"); err == nil {
		t.Fatalf("an edit for a message not stored here became one: %#v", got)
	}
}

// A deletion for everyone counts only from the message's writer or a group
// admin: another member's one must not blank it, nor the replies' copies of
// a message not stored here.
func TestOnlyTheWriterOrAnAdminCanDeleteForEveryone(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	group := types.NewJID("120363000000000001", types.GroupServer)
	writer := types.NewJID("573001110001", types.DefaultUserServer)
	other := types.NewJID("573001110002", types.DefaultUserServer)
	admin := types.NewJID("15550000003", types.DefaultUserServer)
	sent := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, m := range []model.Message{
		{ID: "m1", SenderJID: writer.String(), Body: "first"},
		{ID: "m2", SenderJID: writer.String(), Body: "second"},
		// Replies quoting messages not stored here: each keeps a copy.
		{ID: "r1", SenderJID: other.String(), Body: "re", ReplyTo: "gone1", ReplyPreview: "Words gone1", ReplySenderJID: writer.String()},
		{ID: "r2", SenderJID: other.String(), Body: "re", ReplyTo: "gone2", ReplyPreview: "Words gone2", ReplySenderJID: writer.String()},
		{ID: "r3", SenderJID: other.String(), Body: "re", ReplyTo: "gone2", ReplyPreview: "Words forged", ReplySenderJID: other.String()},
		{ID: "r4", SenderJID: other.String(), Body: "re", ReplyTo: "gone3", ReplyPreview: "Words gone3", ReplySenderJID: writer.String()},
		// Another member's own message under the ID the writer's had.
		{ID: "gone3", SenderJID: other.String(), Body: "mine now"},
		// The writer's message, and a reply claiming the other member wrote it.
		{ID: "m3", SenderJID: writer.String(), Body: "third"},
		{ID: "r5", SenderJID: other.String(), Body: "re", ReplyTo: "m3", ReplyPreview: "Words forged m3", ReplySenderJID: other.String()},
	} {
		m.ChatJID, m.Timestamp, m.Kind, m.Status = group.String(), sent.UnixMilli(), "text", "received"
		if err := st.UpsertMessage(ctx, m, "", false); err != nil {
			t.Fatal(err)
		}
	}
	c := &Client{store: st}
	c.groupInfo = func(context.Context, types.JID) (*types.GroupInfo, error) {
		return &types.GroupInfo{JID: group, Participants: []types.GroupParticipant{
			{JID: writer}, {JID: other}, {JID: admin, IsAdmin: true},
		}}, nil
	}
	revoke := func(id string, from types.JID) {
		c.handleMessage(&waEvents.Message{
			Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: group, Sender: from, IsGroup: true},
				ID: types.MessageID("revoke-" + id + "-" + from.User), Timestamp: sent.Add(time.Minute)},
			Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
				Type: waE2E.ProtocolMessage_REVOKE.Enum(),
				Key:  &waCommon.MessageKey{ID: proto.String(id)},
			}},
		})
	}
	revoked := func(id string) bool {
		got, err := st.GetMessage(ctx, group.String(), id)
		return err == nil && got.Revoked
	}
	quote := func(id string) string {
		got, _ := st.GetMessage(ctx, group.String(), id)
		return got.ReplyPreview
	}
	revoke("m1", other)
	if revoked("m1") {
		t.Fatal("another member's deletion was taken")
	}
	revoke("m1", admin)
	if !revoked("m1") {
		t.Fatal("an admin's deletion was refused")
	}
	onAnotherDevice := writer
	onAnotherDevice.Device = 5
	revoke("m2", onAnotherDevice)
	if !revoked("m2") {
		t.Fatal("the writer's own deletion was refused")
	}
	revoke("gone1", other)
	if quote("r1") != "Words gone1" {
		t.Fatalf("another member's deletion blanked a copy: %q", quote("r1"))
	}
	revoke("gone1", writer)
	if quote("r1") == "Words gone1" {
		t.Fatal("the writer's deletion left a copy's words")
	}
	// A reply can claim anyone wrote what it quotes: each copy is judged by
	// the writer it names, so a forged one neither lets the deleter blank
	// the others nor keeps the writer from blanking theirs.
	revoke("gone2", other)
	if quote("r2") != "Words gone2" || quote("r3") == "Words forged" {
		t.Fatalf("another member's deletion reached %q and %q", quote("r2"), quote("r3"))
	}
	revoke("gone2", writer)
	if quote("r2") == "Words gone2" {
		t.Fatal("a forged copy kept the writer's deletion from a copy")
	}
	// A copy naming the deleter does not let them take the message itself.
	revoke("m3", other)
	if revoked("m3") || quote("r5") == "Words forged m3" {
		t.Fatalf("a member's deletion of another's message: deleted %v, their copy reads %q", revoked("m3"), quote("r5"))
	}
	// Deleting one's own message does not reach copies of another's.
	revoke("gone3", other)
	if !revoked("gone3") || quote("r4") != "Words gone3" {
		t.Fatalf("own message deleted %v, another's copy reads %q", revoked("gone3"), quote("r4"))
	}
}

// A message is kept by its chat and ID, so one sent again under another
// writer's ID must not replace theirs: not as a plain message in a group, and
// not as an edit of somebody else's status.
func TestAnotherWriterCannotReuseAMessageID(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	group := types.NewJID("120363000000000001", types.GroupServer)
	writer := types.NewJID("573001110001", types.DefaultUserServer)
	other := types.NewJID("573001110002", types.DefaultUserServer)
	sent := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, chat := range []types.JID{group, types.StatusBroadcastJID} {
		if err := st.UpsertMessage(ctx, model.Message{ID: "original", ChatJID: chat.String(), SenderJID: writer.String(), Timestamp: sent.UnixMilli(), Kind: "text", Body: "what I wrote", Status: "received"}, "", false); err != nil {
			t.Fatal(err)
		}
	}
	c := &Client{store: st}
	c.handleMessage(&waEvents.Message{
		Info:    types.MessageInfo{MessageSource: types.MessageSource{Chat: group, Sender: other, IsGroup: true}, ID: "original", PushName: "Ana", Timestamp: sent.Add(time.Minute)},
		Message: &waE2E.Message{Conversation: proto.String("a message under your ID")},
	})
	c.handleMessage(&waEvents.Message{
		Info:   types.MessageInfo{MessageSource: types.MessageSource{Chat: types.StatusBroadcastJID, Sender: other}, ID: "status-edit", PushName: "Ana", Timestamp: sent.Add(time.Minute)},
		IsEdit: true,
		Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
			Type:          waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
			Key:           &waCommon.MessageKey{ID: proto.String("original")},
			EditedMessage: &waE2E.Message{Conversation: proto.String("words in your status")},
		}},
	})
	for _, chat := range []types.JID{group, types.StatusBroadcastJID} {
		if got, _ := st.GetMessage(ctx, chat.String(), "original"); got.Body != "what I wrote" || got.SenderJID != writer.String() {
			t.Fatalf("in %s another writer replaced the message: %q from %s", chat, got.Body, got.SenderJID)
		}
	}
}

// A private reply to a group's message shows the copy its context carries,
// the writer named without their device.
func TestWithQuotedCopyReadsTheQuoteItCarries(t *testing.T) {
	var m model.Message
	withQuotedCopy(&m, &waE2E.ContextInfo{
		StanzaID:      proto.String("3EB0AAAA"),
		Participant:   proto.String("15550000001:3@s.whatsapp.net"),
		QuotedMessage: &waE2E.Message{Conversation: proto.String("Group plan")},
	})
	if m.ReplyPreview != "Group plan" || m.ReplySenderJID != "15550000001@s.whatsapp.net" || m.ReplySender == "" {
		t.Fatalf("preview %q, sender %q (%q)", m.ReplyPreview, m.ReplySender, m.ReplySenderJID)
	}
}

// A chat opened at a person's LID, as Reply privately does from a group,
// finds the chat kept under their phone number, and the window is told the
// list changed. Opening it again changes nothing and says nothing.
func TestOpeningAChatAtTheOtherAddressFindsTheKeptOne(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	const phone, lid = "15550000001@s.whatsapp.net", "100000000000099@lid"
	if err := st.UpsertMessage(ctx, model.Message{ID: "p1", ChatJID: phone, SenderJID: phone, Timestamp: 1, Kind: "text", Body: "earlier", Status: "received"}, "Dana Test", true); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st, subs: make(map[uint64]func(gateway.Event)), lookupIdentity: func(_ context.Context, jid types.JID) types.JID {
		if jid.String() == lid {
			return types.NewJID("15550000001", types.DefaultUserServer)
		}
		return types.JID{}
	}}
	var updates []string
	c.Subscribe(func(event gateway.Event) {
		if event.Name == "chat.updated" {
			updates = append(updates, event.Data.(map[string]string)["jid"])
		}
	})
	c.LinkChatIdentity(ctx, lid)
	page, err := st.ListMessages(ctx, lid, 0, 10)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].ID != "p1" {
		t.Fatalf("the chat at the LID shows %#v (%v)", page.Messages, err)
	}
	c.LinkChatIdentity(ctx, lid)
	c.LinkChatIdentity(ctx, "120363000000000001@g.us")
	if len(updates) != 1 || updates[0] != lid {
		t.Fatalf("chat.updated for %v", updates)
	}
}

// A group message names its writer, not the device they wrote on: one
// person on two devices is one writer, and Reply privately opens their chat
// at this address. A send to a device's address goes to the person.
func TestAWriterIsNamedWithoutTheirDevice(t *testing.T) {
	group := types.NewJID("120363000000000001", types.GroupServer)
	onComputer := types.JID{User: "100000000000099", Device: 3, Server: types.HiddenUserServer}
	m := messageFromEvent(&waEvents.Message{
		Info:    types.MessageInfo{MessageSource: types.MessageSource{Chat: group, Sender: onComputer, IsGroup: true}, ID: "g1", Timestamp: time.Now()},
		Message: &waE2E.Message{Conversation: proto.String("hi")},
	})
	if m.SenderJID != "100000000000099@lid" {
		t.Fatalf("writer stored as %q", m.SenderJID)
	}
	if got := chatAddress(onComputer).String(); got != "100000000000099@lid" {
		t.Fatalf("a device's address sends to %q", got)
	}
	if got := chatAddress(group).String(); got != group.String() {
		t.Fatalf("a group's address became %q", got)
	}
}
