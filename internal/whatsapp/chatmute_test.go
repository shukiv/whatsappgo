package whatsapp

import (
	"context"
	"math"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
	waEvents "go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/shukiv/whatsappgo/internal/model"
)

// A chat muted here could not be unmuted: the unmute was sent with an end
// time 100 years ahead, and the server's echo of it was stored as a mute
// until then.
func TestAnUnmuteSendsNoEndTimeAndStaysUnmuted(t *testing.T) {
	c := newConflictClient(t)
	ctx := context.Background()
	jid := types.NewJID("15550001111", types.DefaultUserServer)
	if err := c.store.UpsertChat(ctx, model.Chat{JID: jid.String(), Title: "Test chat"}); err != nil {
		t.Fatal(err)
	}
	var sent []*waSyncAction.MuteAction
	c.sendAppState = func(_ context.Context, patch appstate.PatchInfo) error {
		sent = append(sent, patch.Mutations[0].Value.GetMuteAction())
		return nil
	}
	if err := c.SetChatMuted(ctx, jid.String(), true, 8*time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := c.SetChatMuted(ctx, jid.String(), false, 0); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || !sent[0].GetMuted() || sent[0].MuteEndTimestamp == nil {
		t.Fatalf("the mute was sent as %v", sent)
	}
	if sent[1].GetMuted() || sent[1].MuteEndTimestamp != nil {
		t.Fatalf("the unmute was sent with muted %v and end time %v", sent[1].GetMuted(), sent[1].GetMuteEndTimestamp())
	}
	// The server sends each change back; an old build's unmute came with an
	// end time, and must still unmute.
	c.handleEvent(&waEvents.Mute{JID: jid, Timestamp: time.Now(), Action: &waSyncAction.MuteAction{
		Muted: proto.Bool(false), MuteEndTimestamp: proto.Int64(time.Now().Add(100 * 365 * 24 * time.Hour).UnixMilli()),
	}})
	chat, err := c.store.GetChat(ctx, jid.String())
	if err != nil {
		t.Fatal(err)
	}
	if chat.MutedUntil != 0 {
		t.Fatalf("after an unmute the chat is muted until %d", chat.MutedUntil)
	}
	// WhatsApp's own "Always" is an end time of -1.
	c.handleEvent(&waEvents.Mute{JID: jid, Timestamp: time.Now(), Action: &waSyncAction.MuteAction{
		Muted: proto.Bool(true), MuteEndTimestamp: proto.Int64(-1),
	}})
	if chat, err = c.store.GetChat(ctx, jid.String()); err != nil {
		t.Fatal(err)
	}
	if chat.MutedUntil != math.MaxInt64 {
		t.Fatalf("a mute for always is muted until %d", chat.MutedUntil)
	}
}
