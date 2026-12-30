package whatsapp

import (
	"context"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow/types"

	"github.com/shukiv/whatsappgo/internal/gateway"
	"github.com/shukiv/whatsappgo/internal/model"
	localstore "github.com/shukiv/whatsappgo/internal/store"
)

// The strings are WhatsApp Web's own, read off its chat list and contact info.
func TestPhoneNumbersAreWrittenAsWhatsAppWritesThem(t *testing.T) {
	for digits, want := range map[string]string{
		"573007654321": "+57 300 7654321",
		"573242966276": "+57 324 2966276",
		"573002000000": "+57 300 2000000",
		// Not a phone number's digits: a LID's are too long, a masked
		// number has characters in it.
		"100000000000099123": "",
		"57310∙∙∙∙302":       "",
		"123":                "",
	} {
		if got := displayPhone(digits); got != want {
			t.Errorf("displayPhone(%q) = %q, want %q", digits, got, want)
		}
	}
}

func TestOnlyPeopleThePhoneHasNotSavedAreTitledByNumber(t *testing.T) {
	const phone = "573007654321"
	pushOnly := types.ContactInfo{Found: true, PushName: "NIGHTOWL"}
	for _, test := range []struct {
		name     string
		title    string
		phone    string
		contacts []types.ContactInfo
		number   string
		push     string
	}{
		{"a push name only", "NIGHTOWL", phone, []types.ContactInfo{pushOnly}, "+57 300 7654321", "NIGHTOWL"},
		{"no name at all", phone, phone, []types.ContactInfo{{}}, "+57 300 7654321", ""},
		// The LID entry has only the push name; the phone entry has the name
		// the phone saved, which wins.
		{"saved under the other address", "NIGHTOWL", phone,
			[]types.ContactInfo{pushOnly, {Found: true, FullName: "Fruver Madaseal"}}, "", ""},
		{"a first name", "NIGHTOWL", phone, []types.ContactInfo{{FirstName: "Ana", PushName: "NIGHTOWL"}}, "", ""},
		{"a business", "Claro Colombia", "573002000000",
			[]types.ContactInfo{{BusinessName: "Claro Colombia", PushName: "Claro"}}, "", ""},
		{"a title from somewhere else", "Fruver", phone, []types.ContactInfo{pushOnly}, "", ""},
		{"no number known", "NIGHTOWL", "", []types.ContactInfo{pushOnly}, "", ""},
	} {
		number, push, ok := unsavedName(test.title, "100000000000099", test.phone, test.contacts)
		if number != test.number || push != test.push || ok != (test.number != "") {
			t.Errorf("%s: got (%q, %q, %v), want (%q, %q)", test.name, number, push, ok, test.number, test.push)
		}
	}
}

// A chat kept under its LID takes the number from the phone-number address
// linked to it, and the client offers the naming to the service.
func TestAChatUnderItsLIDIsTitledByTheLinkedNumber(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	pn := types.NewJID("573007654321", types.DefaultUserServer)
	lid := types.NewJID("100000000000099", types.HiddenUserServer)
	saved := types.NewJID("573001112233", types.DefaultUserServer)
	// Saved by the phone under its number, known here by its LID.
	savedLID := types.NewJID("100000000000098", types.HiddenUserServer)
	savedPN := types.NewJID("573004445566", types.DefaultUserServer)
	if err := st.UpsertMessage(ctx, model.Message{ID: "m1", ChatJID: lid.String(), Timestamp: 1, Kind: "text", Body: "hola", Status: "received"}, "NIGHTOWL", true); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkChatAliases(ctx, lid.String(), pn.String()); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertMessage(ctx, model.Message{ID: "m2", ChatJID: saved.String(), Timestamp: 2, Kind: "text", Body: "hi", Status: "received"}, "Ana", true); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertMessage(ctx, model.Message{ID: "m3", ChatJID: savedLID.String(), Timestamp: 3, Kind: "text", Body: "hey", Status: "received"}, "Bob", true); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkChatAliases(ctx, savedLID.String(), savedPN.String()); err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st, subs: make(map[uint64]func(gateway.Event))}
	c.lookupContact = func(_ context.Context, jid types.JID) types.ContactInfo {
		switch jid {
		case lid:
			return types.ContactInfo{Found: true, PushName: "NIGHTOWL"}
		case saved:
			return types.ContactInfo{Found: true, FullName: "Ana Gómez", PushName: "Ana"}
		case savedLID:
			return types.ContactInfo{Found: true, PushName: "Bob"}
		case savedPN:
			return types.ContactInfo{Found: true, FullName: "Roberto Díaz"}
		}
		return types.ContactInfo{}
	}
	var _ gateway.ChatNamer = c

	chats, err := st.ListChats(ctx, 10, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	c.NameUnsavedChats(ctx, chats)
	byJID := map[string]model.Chat{}
	for _, chat := range chats {
		byJID[chat.JID] = chat
	}
	if got := byJID[lid.String()]; got.UnsavedNumber != "+57 300 7654321" || got.PushName != "NIGHTOWL" || got.Title != "NIGHTOWL" {
		t.Fatalf("the unsaved chat: %+v", got)
	}
	for _, jid := range []types.JID{saved, savedLID} {
		if got := byJID[jid.String()]; got.UnsavedNumber != "" || got.PushName != "" {
			t.Fatalf("a saved contact was titled by number: %+v", got)
		}
	}
	// Contact info writes every direct chat's number as WhatsApp does,
	// whether or not the phone saved the person.
	for _, jid := range []types.JID{lid, saved, savedLID} {
		if got := byJID[jid.String()]; got.DisplayPhone == "" || got.DisplayPhone[0] != '+' || !strings.Contains(got.DisplayPhone, " ") {
			t.Fatalf("%s's number is written %q", jid, got.DisplayPhone)
		}
	}

	// Its number finds it, as on Web, though the chat is kept under its LID.
	found, err := st.SearchChats(ctx, "7654321", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].JID != lid.String() {
		t.Fatalf("searching the number found %+v", found)
	}
}
