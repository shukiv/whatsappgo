package main

import (
	"encoding/json"
	"testing"

	"github.com/shukiv/whatsappgo/internal/notify"
)

// The Android app reads the notification by these names; renaming one here
// would leave its notifications blank there without an error.
func TestTheAndroidAppIsHandedEveryPartOfANotification(t *testing.T) {
	payload, err := androidPayload(notify.Message{
		ChatJID: "120363000000000001@g.us", Title: "Book club", Body: "Carl: hi", IconPath: "/files/group.jpg",
		Silent: true, Sender: "Carl", SenderJID: "573001234567@s.whatsapp.net", Text: "hi", Group: true,
	}, "/files/run/whatsappd.sock")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"chat": "120363000000000001@g.us", "title": "Book club", "body": "Carl: hi", "icon": "/files/group.jpg",
		"silent": true, "sender": "Carl", "sender_jid": "573001234567@s.whatsapp.net", "text": "hi", "group": true,
		"socket": "/files/run/whatsappd.sock",
	}
	if len(got) != len(want) {
		t.Fatalf("handed %v, want %v", got, want)
	}
	for name, value := range want {
		if got[name] != value {
			t.Fatalf("%s is %v, want %v (all: %v)", name, got[name], value, got)
		}
	}
}
