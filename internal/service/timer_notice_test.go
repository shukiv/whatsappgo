package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/shukiv/whatsappgo/internal/events"
	"github.com/shukiv/whatsappgo/internal/model"
	"github.com/shukiv/whatsappgo/internal/store"
)

type receiptGateway struct {
	fakeGateway
	read []string
}

func (g *receiptGateway) MarkRead(_ context.Context, _, _ string, ids []string, _ int64) error {
	g.read = append(g.read, ids...)
	return nil
}

// A timer notice is the daemon's own note, under an ID WhatsApp never issued.
// No method sends that ID to WhatsApp: not a reaction, pin, forward, edit or
// deletion for everyone, and not a read receipt.
func TestNothingSendsATimerNoticeToWhatsApp(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("file:" + t.Name() + "?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	gw := &receiptGateway{}
	svc := New(st, gw, events.New())
	defer svc.Close()
	group := "120363000000000001@g.us"
	for _, m := range []model.Message{
		{ID: "timer-3000000-604800", Kind: "timer", TimerSeconds: 604800, Timestamp: 3_000_000},
		{ID: "m1", Kind: "text", Body: "words", Timestamp: 4_000_000},
	} {
		m.ChatJID, m.SenderJID, m.Status = group, "15550000003@s.whatsapp.net", "received"
		if err := st.UpsertMessage(ctx, m, "", false); err != nil {
			t.Fatal(err)
		}
	}
	notice := fmt.Sprintf(`"chat_jid":%q,"message_id":"timer-3000000-604800","sender_jid":"15550000003@s.whatsapp.net"`, group)
	for method, params := range map[string]string{
		"message.react":   `{` + notice + `,"emoji":"👍"}`,
		"message.pin":     `{` + notice + `,"duration_seconds":86400}`,
		"message.unpin":   `{` + notice + `}`,
		"message.forward": fmt.Sprintf(`{"chat_jid":%q,"message_id":"timer-3000000-604800","to_chat_jid":"15550000001@s.whatsapp.net"}`, group),
		"message.edit":    `{` + notice + `,"text":"changed"}`,
		"message.delete":  `{` + notice + `}`,
	} {
		if _, err := svc.Handle(ctx, method, json.RawMessage(params)); err == nil || !strings.Contains(err.Error(), "timer notice") {
			t.Errorf("%s on a timer notice: %v", method, err)
		}
	}
	read := fmt.Sprintf(`{"chat_jid":%q,"sender_jid":"15550000003@s.whatsapp.net","message_ids":["timer-3000000-604800","m1"]}`, group)
	if _, err := svc.Handle(ctx, "chat.read", json.RawMessage(read)); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(gw.read) != "[m1]" {
		t.Fatalf("the read receipt named %v, want only the message", gw.read)
	}
}
