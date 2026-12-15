package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/shukiv/whatsappgo/internal/events"
	"github.com/shukiv/whatsappgo/internal/gateway"
	"github.com/shukiv/whatsappgo/internal/model"
	"github.com/shukiv/whatsappgo/internal/store"
)

type postingGateway struct {
	gateway.Unavailable
	postedTo, posted string
}

func (g *postingGateway) PostToChannel(_ context.Context, jid, text string) (model.Message, error) {
	g.postedTo, g.posted = jid, text
	return model.Message{ID: "POSTED1", ChatJID: jid, SenderJID: jid, Kind: "text", Body: text, Timestamp: 1790000000000}, nil
}

func postingService(t *testing.T) (*Service, *postingGateway) {
	t.Helper()
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	gw := &postingGateway{}
	svc := New(st, gw, events.New())
	t.Cleanup(svc.Close)
	return svc, gw
}

// A post is kept and shown like any message, so the channel shows it at once
// rather than when it is next fetched.
func TestAChannelPostIsKeptWhereTheChannelIsRead(t *testing.T) {
	svc, gw := postingService(t)
	ctx := context.Background()
	const channel = "120363421242390117@newsletter"
	if _, err := svc.Handle(ctx, "channel.post", json.RawMessage(`{"jid":"`+channel+`","text":"Opening hours change on Monday"}`)); err != nil {
		t.Fatal(err)
	}
	if gw.postedTo != channel || gw.posted != "Opening hours change on Monday" {
		t.Fatalf("posted %q to %q", gw.posted, gw.postedTo)
	}
	page, err := svc.Handle(ctx, "messages.list", json.RawMessage(`{"chat_jid":"`+channel+`","limit":10}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(page)
	if !strings.Contains(string(raw), "Opening hours change on Monday") {
		t.Fatalf("the post is not in the channel: %s", raw)
	}
}

// channel.post is for channels alone, and message.send still refuses them:
// neither method can be used to reach the other's addresses.
func TestChannelPostTakesOnlyAChannelAndSomeText(t *testing.T) {
	svc, gw := postingService(t)
	ctx := context.Background()
	for _, params := range []string{
		`{"jid":"15551234567@s.whatsapp.net","text":"hello"}`,
		`{"jid":"120363000000000000@g.us","text":"hello"}`,
		`{"jid":"120363421242390117@newsletter","text":"   "}`,
		`{"jid":"","text":"hello"}`,
	} {
		if _, err := svc.Handle(ctx, "channel.post", json.RawMessage(params)); err == nil {
			t.Fatalf("channel.post accepted %s", params)
		}
	}
	if gw.postedTo != "" {
		t.Fatalf("a refused post reached the gateway: %q", gw.postedTo)
	}
}
