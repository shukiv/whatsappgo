package whatsapp

import (
	"context"
	"slices"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
	waEvents "go.mau.fi/whatsmeow/types/events"

	"github.com/shukiv/whatsappgo/internal/gateway"
	"github.com/shukiv/whatsappgo/internal/model"
)

// "Delete for me" goes out as WhatsApp's own app-state change: version 3,
// the message's key with the sender only for someone else's message in a
// group, and the time in seconds. The message then leaves this account.
func TestDeleteForMeSendsWhatsAppsPatchAndRemovesTheMessage(t *testing.T) {
	c := newConflictClient(t)
	ctx := context.Background()
	const group = "120363000000000001@g.us"
	direct := types.NewJID("15550001111", types.DefaultUserServer).String()
	sender := "100000000000098@lid"
	at := time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC).UnixMilli()
	for _, m := range []model.Message{
		{ID: "theirs", ChatJID: group, SenderJID: sender, Timestamp: at, Kind: "text", Body: "a", Status: "received"},
		{ID: "mine", ChatJID: group, SenderJID: "15550009999@s.whatsapp.net", FromMe: true, Timestamp: at, Kind: "text", Body: "b", Status: "sent"},
		{ID: "direct", ChatJID: direct, SenderJID: direct, Timestamp: at, Kind: "text", Body: "c", Status: "received"},
	} {
		if err := c.store.UpsertMessage(ctx, m, "", false); err != nil {
			t.Fatal(err)
		}
	}
	var sent []appstate.MutationInfo
	c.sendAppState = func(_ context.Context, patch appstate.PatchInfo) error {
		if patch.Type != appstate.WAPatchRegularHigh {
			t.Errorf("patch type %v", patch.Type)
		}
		sent = append(sent, patch.Mutations...)
		return nil
	}
	var deleted []string
	c.subs[1] = func(evt gateway.Event) {
		if evt.Name == "message.deleted" {
			deleted = append(deleted, evt.Data.(map[string]any)["message_id"].(string))
		}
	}
	for _, m := range [][2]string{{group, "theirs"}, {group, "mine"}, {direct, "direct"}} {
		if err := c.DeleteMessageForMe(ctx, m[0], m[1]); err != nil {
			t.Fatal(err)
		}
		if _, err := c.store.GetMessage(ctx, m[0], m[1]); err == nil {
			t.Fatalf("%s is still stored", m[1])
		}
	}
	want := [][]string{
		{appstate.IndexDeleteMessageForMe, group, "theirs", "0", sender},
		{appstate.IndexDeleteMessageForMe, group, "mine", "1", "0"},
		{appstate.IndexDeleteMessageForMe, direct, "direct", "0", "0"},
	}
	if len(sent) != 3 {
		t.Fatalf("sent %d mutations", len(sent))
	}
	for i, mutation := range sent {
		action := mutation.Value.GetDeleteMessageForMeAction()
		if !slices.Equal(mutation.Index, want[i]) || mutation.Version != 3 || action == nil ||
			action.GetMessageTimestamp() != at/1000 || action.GetDeleteMedia() {
			t.Fatalf("mutation %d: index %v version %d action %v", i, mutation.Index, mutation.Version, action)
		}
	}
	if !slices.Equal(deleted, []string{"theirs", "mine", "direct"}) {
		t.Fatalf("the window was told %v", deleted)
	}
	// Nothing is sent for a message this account does not have.
	if err := c.DeleteMessageForMe(ctx, group, "unknown"); err == nil || len(sent) != 3 {
		t.Fatalf("an unknown message: %v, %d sent", err, len(sent))
	}
}

// A "Delete for me" made on the phone takes the message off here as well.
func TestDeleteForMeFromThePhoneRemovesTheMessageHere(t *testing.T) {
	c := newConflictClient(t)
	ctx := context.Background()
	chat := types.NewJID("15550001111", types.DefaultUserServer)
	if err := c.store.UpsertMessage(ctx, model.Message{ID: "m1", ChatJID: chat.String(), SenderJID: chat.String(),
		Timestamp: 1000, Kind: "text", Body: "x", Status: "received"}, "", false); err != nil {
		t.Fatal(err)
	}
	var told bool
	c.subs[1] = func(evt gateway.Event) { told = told || evt.Name == "message.deleted" }
	c.handleEvent(&waEvents.DeleteForMe{ChatJID: chat, MessageID: "m1", Action: &waSyncAction.DeleteMessageForMeAction{}})
	if _, err := c.store.GetMessage(ctx, chat.String(), "m1"); err == nil || !told {
		t.Fatalf("the phone's delete was not applied here (stored err %v, told %v)", err, told)
	}
}
