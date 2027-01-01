package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"

	"github.com/shukiv/whatsappgo/internal/events"
	"github.com/shukiv/whatsappgo/internal/gateway"
	"github.com/shukiv/whatsappgo/internal/model"
	"github.com/shukiv/whatsappgo/internal/store"
)

func TestMessagesListConvertsWebPStickersForQt(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	data, err := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	if err != nil {
		t.Fatal(err)
	}
	webpPath := filepath.Join(t.TempDir(), "sticker.webp")
	if err := os.WriteFile(webpPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := st.UpsertMessage(ctx, model.Message{ID: "s1", ChatJID: "alice@lid", Timestamp: 1, Kind: "sticker", MediaPath: webpPath}, "Alice", false); err != nil {
		t.Fatal(err)
	}
	svc := New(st, &fakeGateway{}, events.New())
	defer svc.Close()
	result, err := svc.Handle(ctx, "messages.list", json.RawMessage(`{"chat_jid":"alice@lid","limit":10}`))
	if err != nil {
		t.Fatal(err)
	}
	page := result.(model.MessagePage)
	if len(page.Messages) != 1 || filepath.Ext(page.Messages[0].MediaPath) != ".png" {
		t.Fatalf("sticker path was not converted: %#v", page.Messages)
	}
}

// senderNamingGateway names every group sender, to show the list asks it.
type senderNamingGateway struct{ fakeGateway }

func (g *senderNamingGateway) NameGroupSenders(_ context.Context, messages []model.Message) {
	for i := range messages {
		messages[i].SenderContact = "Saved " + messages[i].SenderName
	}
}

func TestMessagesListNamesGroupSendersAsTheAddressBookDoes(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	const group = "120363000000000001@g.us"
	if err := st.UpsertMessage(ctx, model.Message{ID: "g1", ChatJID: group, SenderJID: "100000000000098@lid", SenderName: "Bob",
		Timestamp: 1, Kind: "text", Body: "hola", Status: "received"}, "Group", false); err != nil {
		t.Fatal(err)
	}
	svc := New(st, &senderNamingGateway{}, events.New())
	defer svc.Close()
	result, err := svc.Handle(ctx, "messages.list", json.RawMessage(`{"chat_jid":"`+group+`","limit":10}`))
	if err != nil {
		t.Fatal(err)
	}
	page := result.(model.MessagePage)
	if len(page.Messages) != 1 || page.Messages[0].SenderContact != "Saved Bob" {
		t.Fatalf("the list did not name the sender: %#v", page.Messages)
	}
}

// identityLinkingGateway links a LID to the phone number its chat was kept
// under, as the WhatsApp client does from its own table.
type identityLinkingGateway struct {
	fakeGateway
	store  *store.Store
	linked []string
}

func (g *identityLinkingGateway) LinkChatIdentity(ctx context.Context, chatJID string) {
	g.linked = append(g.linked, chatJID)
	_ = g.store.LinkChatAliases(ctx, chatJID, "15550000001@s.whatsapp.net")
}

// Reply privately opens the writer's chat at the address the group gave
// them; opening it links that address first, so it finds the chat kept under
// their phone number. Paging back through it does not link again.
func TestOpeningAChatLinksThePersonsOtherAddress(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.UpsertMessage(ctx, model.Message{ID: "p1", ChatJID: "15550000001@s.whatsapp.net", SenderJID: "15550000001@s.whatsapp.net",
		Timestamp: 1, Kind: "text", Body: "earlier", Status: "received"}, "Dana Test", true); err != nil {
		t.Fatal(err)
	}
	gw := &identityLinkingGateway{store: st}
	svc := New(st, gw, events.New())
	defer svc.Close()
	result, err := svc.Handle(ctx, "messages.list", json.RawMessage(`{"chat_jid":"100000000000099@lid","limit":10}`))
	if err != nil {
		t.Fatal(err)
	}
	if page := result.(model.MessagePage); len(page.Messages) != 1 || page.Messages[0].ID != "p1" {
		t.Fatalf("the chat opened at the LID shows %#v", page.Messages)
	}
	if _, err := svc.Handle(ctx, "messages.list", json.RawMessage(`{"chat_jid":"100000000000099@lid","before":5,"limit":10}`)); err != nil {
		t.Fatal(err)
	}
	if len(gw.linked) != 1 || gw.linked[0] != "100000000000099@lid" {
		t.Fatalf("linked %v", gw.linked)
	}
}

func TestStarredMessagesNameGroupSendersAsTheAddressBookDoes(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	const group = "120363000000000001@g.us"
	if err := st.UpsertMessage(ctx, model.Message{ID: "g1", ChatJID: group, SenderJID: "100000000000098@lid", SenderName: "Bob",
		Timestamp: 1, Kind: "text", Body: "hola", Status: "received"}, "Group", false); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMessageStarred(ctx, group, "g1", true); err != nil {
		t.Fatal(err)
	}
	svc := New(st, &senderNamingGateway{}, events.New())
	defer svc.Close()
	result, err := svc.Handle(ctx, "messages.starred", json.RawMessage(`{"limit":10}`))
	if err != nil {
		t.Fatal(err)
	}
	items, _ := result.(map[string]any)["items"].([]model.Message)
	if len(items) != 1 || items[0].SenderContact != "Saved Bob" {
		t.Fatalf("Starred did not name the sender: %#v", result)
	}
}

func TestStatusesListGroupsActiveUpdatesBySender(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := New(st, &fakeGateway{}, events.New())
	defer svc.Close()
	ctx := context.Background()
	now := time.Now().UnixMilli()

	if err := st.UpsertChat(ctx, model.Chat{JID: "alice@lid", Title: "Alice Address Book", AvatarPath: "/tmp/alice.jpg"}); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkChatAliases(ctx, "alice@lid", "15551234567@s.whatsapp.net"); err != nil {
		t.Fatal(err)
	}
	updates := []model.Message{
		{ID: "alice-2", ChatJID: "status@broadcast", SenderJID: "alice@lid", SenderName: "A", Timestamp: now - 1_000, Kind: "image", MediaPath: "/tmp/two.jpg", Status: "received"},
		{ID: "bob-1", ChatJID: "status@broadcast", SenderJID: "bob@lid", SenderName: "Bob Push Name", Timestamp: now - 2_000, Kind: "text", Body: "hello", Status: "received"},
		{ID: "alice-1", ChatJID: "status@broadcast", SenderJID: "15551234567@s.whatsapp.net", SenderName: "A", Timestamp: now - 3_000, Kind: "text", Body: "first", Status: "received"},
		{ID: "deleted", ChatJID: "status@broadcast", SenderJID: "bob@lid", SenderName: "Bob Push Name", Timestamp: now - 4_000, Kind: "image", Revoked: true, Status: "received"},
		{ID: "expired", ChatJID: "status@broadcast", SenderJID: "old@lid", SenderName: "Expired", Timestamp: now - int64(25*time.Hour/time.Millisecond), Kind: "text", Body: "old", Status: "received"},
	}
	for _, update := range updates {
		if err := st.UpsertMessage(ctx, update, "Status", false); err != nil {
			t.Fatal(err)
		}
	}

	result, err := svc.Handle(ctx, "statuses.list", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	groups := result.([]model.StatusGroup)
	if len(groups) != 2 {
		t.Fatalf("expected two active senders, got %#v", groups)
	}
	if groups[0].SenderJID != "alice@lid" || groups[0].SenderName != "Alice Address Book" || groups[0].AvatarPath != "/tmp/alice.jpg" {
		t.Fatalf("contact identity was not resolved: %#v", groups[0])
	}
	if len(groups[0].Items) != 2 || groups[0].Items[0].ID != "alice-1" || groups[0].Items[1].ID != "alice-2" {
		t.Fatalf("story playback order is wrong: %#v", groups[0].Items)
	}
	if groups[1].SenderJID != "bob@lid" || groups[1].SenderName != "Bob Push Name" || len(groups[1].Items) != 1 {
		t.Fatalf("push-name fallback or revoked filtering is wrong: %#v", groups[1])
	}
}

type fakeGateway struct {
	gateway.Unavailable
	sentText        string
	sentChat        string
	sentReplyTo     string
	sentReplyChat   string
	sentPreview     model.LinkPreview
	historyChat     string
	refreshedChat   string
	downloadMessage string
	resolvedPhone   string
	pinnedMessage   string
	pinDuration     time.Duration
	unpinnedMessage string
	fetchedAvatar   string
	refreshedAvatar string
	presenceChat    string
	presenceErr     error
	playedChat      string
	playedSender    string
	playedMessage   string
}

func (f *fakeGateway) MarkPlayed(_ context.Context, chatJID, senderJID, messageID string, _ int64) error {
	f.playedChat = chatJID
	f.playedSender = senderJID
	f.playedMessage = messageID
	return nil
}

func TestPlayingMediaSendsPlayedReceiptAndUpdatesLocalMessage(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	msg := model.Message{ID: "voice-1", ChatJID: "alice@lid", SenderJID: "alice@lid", Timestamp: 1000, Kind: "audio", Status: "read"}
	if err := st.UpsertMessage(ctx, msg, "Alice", false); err != nil {
		t.Fatal(err)
	}
	gw := &fakeGateway{}
	svc := New(st, gw, events.New())
	defer svc.Close()
	if _, err := svc.Handle(ctx, "message.played", json.RawMessage(`{"chat_jid":"alice@lid","sender_jid":"alice@lid","message_id":"voice-1","timestamp":4000}`)); err != nil {
		t.Fatal(err)
	}
	if gw.playedChat != "alice@lid" || gw.playedSender != "alice@lid" || gw.playedMessage != "voice-1" {
		t.Fatalf("played receipt was misrouted: %#v", gw)
	}
	got, err := st.GetMessage(ctx, msg.ChatJID, msg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "played" || got.PlayedAt != 4000 {
		t.Fatalf("local played state was not updated: %#v", got)
	}
}

func (f *fakeGateway) SubscribePresence(_ context.Context, jid string) error {
	f.presenceChat = jid
	return f.presenceErr
}

func TestContactPresenceSubscriptionUsesGateway(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	gw := &fakeGateway{}
	svc := New(st, gw, events.New())
	defer svc.Close()

	if _, err := svc.Handle(context.Background(), "contact.presence.subscribe", json.RawMessage(`{"chat_jid":"alice@lid"}`)); err != nil {
		t.Fatal(err)
	}
	if gw.presenceChat != "alice@lid" {
		t.Fatalf("presence subscription did not reach the selected contact: %q", gw.presenceChat)
	}
}

func (f *fakeGateway) FetchAvatar(_ context.Context, jid string) (string, error) {
	f.fetchedAvatar = jid
	return "", nil
}

func (f *fakeGateway) RefreshAvatar(_ context.Context, jid string) (string, error) {
	f.refreshedAvatar = jid
	return "", nil
}

func TestChatAvatarCanBypassTheDiskCache(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	gw := &fakeGateway{}
	svc := New(st, gw, events.New())
	defer svc.Close()

	if _, err := svc.Handle(context.Background(), "chat.avatar", json.RawMessage(`{"chat_jid":"alice@lid","refresh":true}`)); err != nil {
		t.Fatal(err)
	}
	if gw.refreshedAvatar != "alice@lid" || gw.fetchedAvatar != "" {
		t.Fatalf("refresh did not bypass the cached avatar path: %#v", gw)
	}
}

func (f *fakeGateway) PinMessage(_ context.Context, _, messageID, _ string, duration time.Duration) error {
	f.pinnedMessage = messageID
	f.pinDuration = duration
	return nil
}

func (f *fakeGateway) UnpinMessage(_ context.Context, _, messageID, _ string) error {
	f.unpinnedMessage = messageID
	return nil
}

func TestMessagePinValidatesDurationAndUsesGateway(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	gw := &fakeGateway{}
	svc := New(st, gw, events.New())
	defer svc.Close()
	if _, err := svc.Handle(context.Background(), "message.pin", json.RawMessage(`{"chat_jid":"alice@lid","message_id":"m1","duration_seconds":604800}`)); err != nil {
		t.Fatal(err)
	}
	if gw.pinnedMessage != "m1" || gw.pinDuration != 7*24*time.Hour {
		t.Fatalf("unexpected pin request: message=%q duration=%s", gw.pinnedMessage, gw.pinDuration)
	}
	if _, err := svc.Handle(context.Background(), "message.pin", json.RawMessage(`{"chat_jid":"alice@lid","message_id":"m1","duration_seconds":60}`)); err == nil {
		t.Fatal("unsupported pin duration was accepted")
	}
	if _, err := svc.Handle(context.Background(), "message.unpin", json.RawMessage(`{"chat_jid":"alice@lid","message_id":"m1"}`)); err != nil {
		t.Fatal(err)
	}
	if gw.unpinnedMessage != "m1" {
		t.Fatalf("unexpected unpin target %q", gw.unpinnedMessage)
	}
}

func (f *fakeGateway) Subscribe(func(gateway.Event)) func() { return func() {} }
func (f *fakeGateway) SendText(_ context.Context, req gateway.TextRequest) (model.Message, error) {
	f.sentText = req.Text
	f.sentChat = req.ChatJID
	f.sentReplyTo = req.ReplyTo
	f.sentReplyChat = req.ReplyChatJID
	f.sentPreview = req.Preview
	return model.Message{ID: "out-1", ChatJID: req.ChatJID, SenderJID: "me@s.whatsapp.net", Timestamp: 10, Kind: "text", Body: req.Text, FromMe: true, Status: "sent", ReplyTo: req.ReplyTo, LinkURL: req.Preview.URL, LinkTitle: req.Preview.Title, LinkDescription: req.Preview.Description}, nil
}

func TestSendStatusReplySeparatesRecipientFromQuotedStatusChat(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	gw := &fakeGateway{}
	svc := New(st, gw, events.New())
	defer svc.Close()

	_, err = svc.Handle(context.Background(), "message.send", json.RawMessage(`{
		"chat_jid":"alice@lid",
		"text":"Looks great",
		"reply_to":"status-42",
		"reply_chat_jid":"status@broadcast"
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if gw.sentChat != "alice@lid" || gw.sentReplyTo != "status-42" || gw.sentReplyChat != "status@broadcast" {
		t.Fatalf("status reply was misrouted: chat=%q reply=%q quote chat=%q", gw.sentChat, gw.sentReplyTo, gw.sentReplyChat)
	}
}

func (f *fakeGateway) RequestHistory(_ context.Context, chat string, _ int) error {
	f.historyChat = chat
	return nil
}

func (f *fakeGateway) RefreshHistory(_ context.Context, chat string, _ int) error {
	f.refreshedChat = chat
	return nil
}

func (f *fakeGateway) DownloadMedia(_ context.Context, chat, messageID string) (model.Message, error) {
	f.downloadMessage = messageID
	return model.Message{ID: messageID, ChatJID: chat, Kind: "document", MediaPath: "/tmp/report.pdf"}, nil
}

func (f *fakeGateway) RefreshLinkPreview(_ context.Context, chat, messageID string) (model.Message, error) {
	return model.Message{ID: messageID, ChatJID: chat, Kind: "text", LinkURL: "https://example.com"}, nil
}

func (f *fakeGateway) ResolvePhone(_ context.Context, phone string) (model.Chat, error) {
	f.resolvedPhone = phone
	return model.Chat{JID: "123@lid", Title: "123"}, nil
}

func TestSendMessagePersistsOutgoingResult(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	gw := &fakeGateway{}
	svc := New(st, gw, events.New())
	defer svc.Close()
	result, err := svc.Handle(context.Background(), "message.send", json.RawMessage(`{"chat_jid":"alice@s.whatsapp.net","text":"hello https://example.com","reply_to":"","link_preview":{"url":"https://example.com","title":"Example"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if gw.sentText != "hello https://example.com" {
		t.Fatalf("gateway received %q", gw.sentText)
	}
	if gw.sentPreview.URL != "https://example.com" || gw.sentPreview.Title != "Example" {
		t.Fatalf("gateway lost link preview: %#v", gw.sentPreview)
	}
	if result.(model.Message).ID != "out-1" {
		t.Fatalf("unexpected result: %#v", result)
	}
	page, err := st.ListMessages(context.Background(), "alice@s.whatsapp.net", 20, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 || page.Messages[0].Body != "hello https://example.com" || page.Messages[0].LinkTitle != "Example" {
		t.Fatalf("message not persisted: %#v", page)
	}
}

func TestContactInfoMethodsExposeLocalHistory(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	gw := &fakeGateway{}
	svc := New(st, gw, events.New())
	defer svc.Close()
	ctx := context.Background()
	if err := st.UpsertMessage(ctx, model.Message{ID: "p1", ChatJID: "15551234567@s.whatsapp.net", Timestamp: 1, Kind: "image", MediaPath: "/tmp/p.jpg", Status: "received"}, "Alice", false); err != nil {
		t.Fatal(err)
	}
	result, err := svc.Handle(ctx, "chat.info", json.RawMessage(`{"chat_jid":"15551234567@s.whatsapp.net"}`))
	if err != nil {
		t.Fatal(err)
	}
	info := result.(model.ChatInfo)
	if info.Phone != "15551234567" || info.MediaCount != 1 {
		t.Fatalf("unexpected info: %#v", info)
	}
	result, err = svc.Handle(ctx, "chat.shared", json.RawMessage(`{"chat_jid":"15551234567@s.whatsapp.net","category":"media","limit":10}`))
	if err != nil {
		t.Fatal(err)
	}
	page := result.(model.SharedMessagePage)
	if len(page.Messages) != 1 || page.Messages[0].ID != "p1" {
		t.Fatalf("unexpected shared page: %#v", page)
	}
}

func TestRequestRejectsUnknownFields(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := New(st, &fakeGateway{}, events.New())
	defer svc.Close()
	_, err = svc.Handle(context.Background(), "chats.list", json.RawMessage(`{"limit":10,"surprise":true}`))
	if err == nil {
		t.Fatal("expected unknown field error")
	}
}

func TestHistoryAndMediaRequestsReachGateway(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	gw := &fakeGateway{}
	svc := New(st, gw, events.New())
	defer svc.Close()
	if _, err := svc.Handle(context.Background(), "history.request", json.RawMessage(`{"chat_jid":"alice@s.whatsapp.net","limit":50}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Handle(context.Background(), "history.refresh", json.RawMessage(`{"chat_jid":"alice@s.whatsapp.net","limit":50}`)); err != nil {
		t.Fatal(err)
	}
	result, err := svc.Handle(context.Background(), "message.download", json.RawMessage(`{"chat_jid":"alice@s.whatsapp.net","message_id":"doc-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if gw.historyChat != "alice@s.whatsapp.net" || gw.refreshedChat != "alice@s.whatsapp.net" || gw.downloadMessage != "doc-1" {
		t.Fatalf("gateway calls missing: history=%q refresh=%q download=%q", gw.historyChat, gw.refreshedChat, gw.downloadMessage)
	}
	if result.(model.Message).MediaPath != "/tmp/report.pdf" {
		t.Fatalf("unexpected download result: %#v", result)
	}
}

func TestContactSaveResolvesAndStoresLocalLabel(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	gw := &fakeGateway{}
	svc := New(st, gw, events.New())
	defer svc.Close()
	result, err := svc.Handle(context.Background(), "contact.save", json.RawMessage(`{"phone":"15551234567","name":"Alice Bot"}`))
	if err != nil {
		t.Fatal(err)
	}
	chat := result.(model.Chat)
	if gw.resolvedPhone != "15551234567" || chat.JID != "123@lid" || chat.Title != "Alice Bot" {
		t.Fatalf("unexpected saved contact: phone=%q chat=%#v", gw.resolvedPhone, chat)
	}
	stored, err := st.GetChat(context.Background(), "123@lid")
	if err != nil || stored.Title != "Alice Bot" {
		t.Fatalf("local label not stored: chat=%#v err=%v", stored, err)
	}
	if err := st.ApplyChatSnapshot(context.Background(), model.Chat{JID: "123@lid", Title: "Remote Profile Name"}); err != nil {
		t.Fatal(err)
	}
	stored, err = st.GetChat(context.Background(), "123@lid")
	if err != nil || stored.Title != "Alice Bot" {
		t.Fatalf("remote sync replaced local label: chat=%#v err=%v", stored, err)
	}
}

func TestDiscoveryListsCompleteAutomationSurface(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := New(st, &fakeGateway{}, events.New())
	defer svc.Close()
	result, err := svc.Handle(context.Background(), "rpc.discover", nil)
	if err != nil {
		t.Fatal(err)
	}
	discovery := result.(map[string]any)
	methods := discovery["methods"].([]MethodDescription)
	seen := make(map[string]bool, len(methods))
	for _, method := range methods {
		if seen[method.Name] {
			t.Fatalf("duplicate method %q", method.Name)
		}
		seen[method.Name] = true
	}
	for _, required := range []string{"rpc.discover", "message.send", "message.send_media", "messages.list", "contact.save", "chat.set_read"} {
		if !seen[required] {
			t.Fatalf("discovery omitted %q", required)
		}
	}
}

func TestMessageReceiptsListsWhoGotHowFar(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := New(st, &fakeGateway{}, events.New())
	defer svc.Close()
	ctx := context.Background()
	const group = "120363000000000000@g.us"
	if err := st.UpsertMessage(ctx, model.Message{ID: "sent-1", ChatJID: group, Timestamp: 1000, Kind: "text", Body: "hi", FromMe: true, Status: "sent"}, "Family", false); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordParticipantReceipt(ctx, group, []string{"sent-1"}, "111@s.whatsapp.net", "read", 4000); err != nil {
		t.Fatal(err)
	}
	result, err := svc.Handle(ctx, "message.receipts", json.RawMessage(`{"chat_jid":"`+group+`","message_id":"sent-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	got := result.([]model.ParticipantReceipt)
	if len(got) != 1 || got[0].JID != "111@s.whatsapp.net" || got[0].ReadAt != 4000 {
		t.Fatalf("message.receipts = %+v", got)
	}
	if _, err := svc.Handle(ctx, "message.receipts", json.RawMessage(`{"chat_jid":"`+group+`"}`)); err == nil {
		t.Fatal("message.receipts answered without a message id")
	}
}

func TestConnectionErrorsAreRewrittenForTheReader(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// whatsmeow reports its own internal state this way whenever the
	// connection is down, and the desktop shows the message it is given: on
	// the pairing page that put a red "websocket not connected" over the QR
	// code while the client was reconnecting on its own.
	gw := &fakeGateway{presenceErr: fmt.Errorf("subscribe: %w", whatsmeow.ErrNotConnected)}
	svc := New(st, gw, events.New())
	defer svc.Close()

	_, err = svc.Handle(context.Background(), "contact.presence.subscribe", json.RawMessage(`{"chat_jid":"alice@lid"}`))
	if err == nil {
		t.Fatal("a failed request reported success")
	}
	if strings.Contains(err.Error(), "websocket") {
		t.Fatalf("the reader was shown the protocol's own wording: %v", err)
	}
	if !strings.Contains(err.Error(), "not connected to WhatsApp") {
		t.Fatalf("the message does not say what happened: %v", err)
	}

	// Everything else reaches the reader unchanged.
	gw.presenceErr = errors.New("chat_jid is required")
	if _, err := svc.Handle(context.Background(), "contact.presence.subscribe", json.RawMessage(`{"chat_jid":"alice@lid"}`)); err == nil || err.Error() != "chat_jid is required" {
		t.Fatalf("an ordinary error was rewritten: %v", err)
	}
}

// notificationActionGateway records what a notification's actions asked for.
type notificationActionGateway struct {
	fakeGateway
	readChat  string
	read      bool
	muteChat  string
	muted     bool
	muteUntil time.Duration
}

func (g *notificationActionGateway) SetChatRead(_ context.Context, chatJID string, read bool) error {
	g.readChat, g.read = chatJID, read
	return nil
}

func (g *notificationActionGateway) SetChatMuted(_ context.Context, chatJID string, muted bool, duration time.Duration) error {
	g.muteChat, g.muted, g.muteUntil = chatJID, muted, duration
	return nil
}

// The Android app's notification actions send these requests, as
// NotificationActions.java writes them, straight to the daemon.
func TestTheRequestsAnAndroidNotificationSends(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	gw := &notificationActionGateway{}
	svc := New(st, gw, events.New())
	defer svc.Close()
	ctx := context.Background()
	if _, err := svc.Handle(ctx, "message.send", json.RawMessage(`{"chat_jid":"573001234567@s.whatsapp.net","text":"on my way"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Handle(ctx, "chat.set_read", json.RawMessage(`{"chat_jid":"573001234567@s.whatsapp.net","value":true}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Handle(ctx, "chat.mute", json.RawMessage(`{"chat_jid":"120363000000000001@g.us","value":true,"duration_seconds":28800}`)); err != nil {
		t.Fatal(err)
	}
	if gw.sentChat != "573001234567@s.whatsapp.net" || gw.sentText != "on my way" {
		t.Fatalf("Reply sent %q to %q", gw.sentText, gw.sentChat)
	}
	if gw.readChat != "573001234567@s.whatsapp.net" || !gw.read {
		t.Fatalf("Mark as read marked %q read=%v", gw.readChat, gw.read)
	}
	if gw.muteChat != "120363000000000001@g.us" || !gw.muted || gw.muteUntil != 8*time.Hour {
		t.Fatalf("Mute muted %q %v for %v", gw.muteChat, gw.muted, gw.muteUntil)
	}
	// A reply cannot become a status or a channel post.
	for _, target := range []string{"status@broadcast", "120363000000000002@newsletter"} {
		if _, err := svc.Handle(ctx, "message.send", json.RawMessage(`{"chat_jid":"`+target+`","text":"on my way"}`)); err == nil {
			t.Fatalf("a notification's reply was sent to %s", target)
		}
	}
}
