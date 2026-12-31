package whatsapp

import (
	"context"
	"testing"

	"go.mau.fi/whatsmeow"
	waStore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"

	"github.com/shukiv/whatsappgo/internal/model"
	localstore "github.com/shukiv/whatsappgo/internal/store"
)

// A reply names the quoted message's writer as WhatsApp's apps do: without
// the device the message was written on, and for one's own message in the
// address the chat uses. A device's address in a chat kept by LID was not
// recognised by the phone, which named the receiver instead (G72).
func TestAReplyNamesTheQuotedWriterAsWhatsAppDoes(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	own := types.NewADJID("573001234567", 0, 12)
	c := &Client{store: st, wa: &whatsmeow.Client{Store: &waStore.Device{
		ID: &own, LID: types.NewJID("100000000000001", types.HiddenUserServer),
	}}}
	lidChat, pnChat, group := "100000000000077@lid", "573007654321@s.whatsapp.net", "120363000000000001@g.us"
	for _, m := range []model.Message{
		{ID: "own-lid", ChatJID: lidChat, SenderJID: own.String(), FromMe: true},
		{ID: "theirs-lid", ChatJID: lidChat, SenderJID: lidChat},
		{ID: "own-pn", ChatJID: pnChat, SenderJID: own.String(), FromMe: true},
		{ID: "theirs-group", ChatJID: group, SenderJID: "100000000000088:3@lid"},
		{ID: "own-group", ChatJID: group, SenderJID: own.String(), FromMe: true},
		{ID: "theirs-unknown", ChatJID: pnChat},
	} {
		m.Timestamp, m.Kind, m.Body, m.Status = 1000, "text", "quoted", "received"
		if err := st.UpsertMessage(ctx, m, "", false); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ chat, id, want string }{
		{lidChat, "own-lid", "100000000000001@lid"},
		{lidChat, "theirs-lid", "100000000000077@lid"},
		{pnChat, "own-pn", "573001234567@s.whatsapp.net"},
		{group, "theirs-group", "100000000000088@lid"},
		// A group whose way of naming members is not known keeps one's
		// number out of it.
		{group, "own-group", "100000000000001@lid"},
		// No writer on file in a one-to-one chat: the other person.
		{pnChat, "theirs-unknown", "573007654321@s.whatsapp.net"},
	} {
		info := c.replyContext(ctx, tc.chat, tc.id)
		if info.GetParticipant() != tc.want || info.GetStanzaID() != tc.id {
			t.Errorf("%s: participant %q, want %q", tc.id, info.GetParticipant(), tc.want)
		}
		// A quote from this same chat names no chat of its own; only a reply
		// to another chat's message does (SendText sets it then).
		if info.RemoteJID != nil {
			t.Errorf("%s: a same-chat quote names the chat %q", tc.id, info.GetRemoteJID())
		}
	}
	// Quoting one's own message from a chat that shows numbers into one that
	// hides them: the reply goes where they are hidden.
	if got := c.replyContextIn(ctx, group, pnChat, "own-pn").GetParticipant(); got != "100000000000001@lid" {
		t.Errorf("one's own message quoted into a group that hides numbers is named %q", got)
	}
}
