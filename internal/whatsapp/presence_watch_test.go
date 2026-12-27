package whatsapp

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"go.mau.fi/whatsmeow/types"
)

type recordedPresence struct{ sent []string }

func (r *recordedPresence) SendPresence(_ context.Context, state types.Presence) error {
	r.sent = append(r.sent, "presence "+string(state))
	return nil
}

func (r *recordedPresence) SubscribePresence(_ context.Context, jid types.JID) error {
	r.sent = append(r.sent, "subscribe "+jid.String())
	return nil
}

func TestAskingForALastSeenSaysThisDeviceIsOnlineFirst(t *testing.T) {
	wire := &recordedPresence{}
	c := &Client{presenceOverride: wire}
	if err := c.SubscribePresence(context.Background(), "15551234567@s.whatsapp.net"); err != nil {
		t.Fatal(err)
	}
	want := []string{"presence available", "subscribe 15551234567@s.whatsapp.net"}
	if !reflect.DeepEqual(wire.sent, want) {
		t.Fatalf("sent %q, want %q", wire.sent, want)
	}
}

func TestAReconnectAsksAgainForTheLastSeenOfOpenedConversations(t *testing.T) {
	wire := &recordedPresence{}
	c := &Client{presenceOverride: wire}
	ctx := context.Background()
	for _, jid := range []string{"15551234567@s.whatsapp.net", "123456789@lid", "120363000000000000@g.us"} {
		if err := c.SubscribePresence(ctx, jid); err != nil {
			t.Fatal(err)
		}
	}
	wire.sent = nil
	c.renewPresence(ctx)
	// A group has no last seen, so it is never asked for.
	want := []string{"presence available", "subscribe 123456789@lid", "subscribe 15551234567@s.whatsapp.net"}
	if !reflect.DeepEqual(wire.sent, want) {
		t.Fatalf("sent %q, want %q", wire.sent, want)
	}
}

func TestOnlyTheConversationsOpenedLastAreAskedForAgain(t *testing.T) {
	wire := &recordedPresence{}
	c := &Client{presenceOverride: wire}
	ctx := context.Background()
	for i := 0; i < watchedPresenceLimit+2; i++ {
		if err := c.SubscribePresence(ctx, fmt.Sprintf("1555000%04d@s.whatsapp.net", i)); err != nil {
			t.Fatal(err)
		}
	}
	// Opening an older one again moves it to the front instead of adding it twice.
	if err := c.SubscribePresence(ctx, "15550000005@s.whatsapp.net"); err != nil {
		t.Fatal(err)
	}
	wire.sent = nil
	c.renewPresence(ctx)
	want := []string{"presence available", "subscribe 15550000005@s.whatsapp.net"}
	for i := watchedPresenceLimit + 1; len(want) < watchedPresenceLimit+1; i-- {
		if i != 5 {
			want = append(want, fmt.Sprintf("subscribe 1555000%04d@s.whatsapp.net", i))
		}
	}
	if !reflect.DeepEqual(wire.sent, want) {
		t.Fatalf("sent %q, want %q", wire.sent, want)
	}
}
