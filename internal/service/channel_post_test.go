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

func (g *postingGateway) ListChannels(context.Context) ([]model.Channel, error) {
	return []model.Channel{
		{JID: "120363421242390117@newsletter", Name: "Opening hours"},
		{JID: "120363000000000001@newsletter", Name: "Quiet"},
	}, nil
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

// A channel's row reads as a chat's: its newest post, when it came, and how
// many are unread, from the posts kept here. A channel with none kept shows
// none.
func TestAChannelRowCarriesItsNewestPost(t *testing.T) {
	svc, _ := postingService(t)
	ctx := context.Background()
	const channel = "120363421242390117@newsletter"
	for i, body := range []string{"Closed on Sunday", "Open again on Monday"} {
		post := model.Message{ID: "POST" + string(rune('A'+i)), ChatJID: channel, SenderJID: channel,
			Kind: "text", Body: body, Timestamp: 1790000000000 + int64(i)*1000}
		if err := svc.store.UpsertMessage(ctx, post, "Opening hours", true); err != nil {
			t.Fatal(err)
		}
	}
	result, err := svc.Handle(ctx, "channels.list", nil)
	if err != nil {
		t.Fatal(err)
	}
	channels, ok := result.([]model.Channel)
	if !ok || len(channels) != 2 {
		t.Fatalf("channels.list answered %#v", result)
	}
	got := channels[0]
	if got.LastMessagePreview != "Open again on Monday" || got.LastMessageAt != 1790000001000 || got.UnreadCount != 2 {
		t.Fatalf("the channel's row is %+v", got)
	}
	if quiet := channels[1]; quiet.LastMessagePreview != "" || quiet.LastMessageAt != 0 || quiet.UnreadCount != 0 {
		t.Fatalf("a channel with no posts kept shows %+v", quiet)
	}
}

type aboutGateway struct {
	postingGateway
	asked string
}

func (g *aboutGateway) ContactAbout(_ context.Context, jid string) (string, error) {
	g.asked = jid
	return "Available", nil
}

// contact.about answers for a person and refuses any other address before it
// reaches WhatsApp.
func TestContactAboutIsForAPerson(t *testing.T) {
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	gw := &aboutGateway{}
	svc := New(st, gw, events.New())
	t.Cleanup(svc.Close)
	ctx := context.Background()
	result, err := svc.Handle(ctx, "contact.about", json.RawMessage(`{"jid":" 123@lid "}`))
	if err != nil {
		t.Fatal(err)
	}
	if answer, _ := result.(map[string]string); answer["about"] != "Available" || gw.asked != "123@lid" {
		t.Fatalf("contact.about answered %#v after asking about %q", result, gw.asked)
	}
	gw.asked = ""
	for _, params := range []string{`{"jid":"123@g.us"}`, `{"jid":"123@newsletter"}`, `{"jid":""}`, `{}`} {
		if _, err := svc.Handle(ctx, "contact.about", json.RawMessage(params)); err == nil {
			t.Fatalf("contact.about accepted %s", params)
		}
	}
	if gw.asked != "" {
		t.Fatalf("a refused address reached WhatsApp: %q", gw.asked)
	}
}
