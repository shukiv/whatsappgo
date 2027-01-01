package whatsapp

import (
	"context"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow"
	waStore "go.mau.fi/whatsmeow/store"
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

// In a group, someone this phone saved is named by the saved name, even when
// the phone saved their number and the group knows them by LID; anyone else
// by their own name and their number. Own messages and direct chats are left
// as they are.
func TestGroupSendersAreNamedAsWhatsAppDoes(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	savedLID := types.NewJID("100000000000098", types.HiddenUserServer)
	savedPN := types.NewJID("573004445566", types.DefaultUserServer)
	strangerLID := types.NewJID("100000000000099", types.HiddenUserServer)
	strangerPN := types.NewJID("573001234567", types.DefaultUserServer)
	c := &Client{store: st, subs: make(map[uint64]func(gateway.Event))}
	c.lookupIdentity = func(_ context.Context, jid types.JID) types.JID {
		switch jid {
		case savedLID:
			return savedPN
		case strangerLID:
			return strangerPN
		}
		return types.JID{}
	}
	c.lookupContact = func(_ context.Context, jid types.JID) types.ContactInfo {
		switch jid {
		case savedLID:
			return types.ContactInfo{Found: true, PushName: "Bob"}
		case savedPN:
			return types.ContactInfo{Found: true, FullName: "Roberto Díaz"}
		case strangerLID:
			// A business name is the sender's own, not one this phone saved.
			return types.ContactInfo{Found: true, PushName: "NIGHTOWL", BusinessName: "Night Owl Ltd"}
		}
		return types.ContactInfo{}
	}
	var _ gateway.SenderNamer = c
	// The saved member's picture is the one of their own chat, which is
	// filed under the number.
	if err := st.UpdateChatAvatar(ctx, savedPN.String(), "/avatars/roberto.jpg"); err != nil {
		t.Fatal(err)
	}
	const group = "120363000000000001@g.us"
	messages := []model.Message{
		{ID: "1", ChatJID: group, SenderJID: savedLID.String(), SenderName: "Bob", ReplyTo: "0", ReplySenderJID: strangerLID.String()},
		{ID: "2", ChatJID: group, SenderJID: strangerLID.String(), SenderName: "NIGHTOWL", ReplyTo: "1", ReplySenderJID: savedLID.String()},
		{ID: "3", ChatJID: group, SenderJID: savedLID.String(), FromMe: true, ReplyTo: "1", ReplyFromMe: true, ReplySenderJID: savedLID.String()},
		{ID: "4", ChatJID: savedPN.String(), SenderJID: savedPN.String(), SenderName: "Bob"},
	}
	c.NameGroupSenders(ctx, messages)
	if got := messages[0]; got.SenderContact != "Roberto Díaz" || got.SenderPhone != "" || got.SenderName != "Bob" ||
		got.SenderAvatarPath != "/avatars/roberto.jpg" {
		t.Fatalf("the saved member: %+v", got)
	}
	if got := messages[1]; got.SenderContact != "" || got.SenderPhone != "+57 300 1234567" || got.SenderName != "NIGHTOWL" ||
		got.SenderAvatarPath != "" {
		t.Fatalf("the unsaved member: %+v", got)
	}
	for _, got := range messages[2:] {
		if got.SenderContact != "" || got.SenderPhone != "" {
			t.Fatalf("named outside a group or for oneself: %+v", got)
		}
	}
	// A quote names its writer as WhatsApp's app does: the saved name, or the
	// number of someone not saved; one's own quoted message is "You" alone.
	if messages[0].ReplySenderPhone != "+57 300 1234567" || messages[0].ReplySenderContact != "" ||
		messages[1].ReplySenderContact != "Roberto Díaz" || messages[1].ReplySenderPhone != "" ||
		messages[2].ReplySenderContact != "" || messages[2].ReplySenderPhone != "" {
		t.Fatalf("quoted writers: %+v / %+v / %+v", messages[0], messages[1], messages[2])
	}
	// A message that arrives while the chat is open is named the same way.
	var live model.Message
	c.subs[1] = func(evt gateway.Event) {
		if m, ok := evt.Data.(model.Message); ok {
			live = m
		}
	}
	c.emit(gateway.Event{Name: "message.upsert", Data: model.Message{ID: "5", ChatJID: group, SenderJID: savedLID.String()}})
	if live.SenderContact != "Roberto Díaz" || live.SenderAvatarPath != "/avatars/roberto.jpg" {
		t.Fatalf("a live group message: %+v", live)
	}
}

func TestGroupMembersAreNamedAsWhatsAppListsThem(t *testing.T) {
	savedLID := types.NewJID("100000000000098", types.HiddenUserServer)
	savedPN := types.NewJID("573004445566", types.DefaultUserServer)
	fullOnly := types.NewJID("573007778899", types.DefaultUserServer)
	stranger := types.NewJID("100000000000099", types.HiddenUserServer)
	c := &Client{}
	c.lookupContact = func(_ context.Context, jid types.JID) types.ContactInfo {
		switch jid {
		case savedLID:
			return types.ContactInfo{Found: true, PushName: "Bob"}
		case savedPN:
			return types.ContactInfo{Found: true, FirstName: "Roberto", FullName: "Roberto Díaz"}
		case fullOnly:
			return types.ContactInfo{Found: true, FullName: "  Ana María López "}
		case stranger:
			return types.ContactInfo{Found: true, PushName: "NIGHTOWL", BusinessName: "Night Owl Ltd"}
		}
		return types.ContactInfo{}
	}
	ctx := context.Background()
	for _, tc := range []struct {
		addresses            []types.JID
		contact, first, push string
	}{
		// The saved name may sit on the number while the push name is on the LID.
		{[]types.JID{savedLID, savedPN}, "Roberto Díaz", "Roberto", "Bob"},
		{[]types.JID{fullOnly}, "Ana María López", "Ana", ""},
		// A business's own name is not one this phone saved.
		{[]types.JID{stranger}, "", "", "NIGHTOWL"},
		{nil, "", "", ""},
	} {
		contact, first, push := c.memberNames(ctx, tc.addresses)
		if contact != tc.contact || first != tc.first || push != tc.push {
			t.Fatalf("%v: got %q %q %q, want %q %q %q", tc.addresses, contact, first, push, tc.contact, tc.first, tc.push)
		}
	}
}

// noContacts is an address book with nobody in it.
type noContacts struct{ waStore.ContactStore }

func (noContacts) GetContact(context.Context, types.JID) (types.ContactInfo, error) {
	return types.ContactInfo{}, nil
}

func TestAMemberWithNoNameIsListedByTheirNumber(t *testing.T) {
	st, err := localstore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c := &Client{store: st, wa: &whatsmeow.Client{Store: &waStore.Device{Contacts: noContacts{}}}}
	c.lookupContact = func(context.Context, types.JID) types.ContactInfo { return types.ContactInfo{} }
	ctx := context.Background()
	// Written as the rest of the app writes a number, not as bare digits.
	if m := c.describeGroupMember(ctx, types.GroupParticipant{JID: types.NewJID("573001234567", types.DefaultUserServer)}); m.Name != "+57 300 1234567" {
		t.Fatalf("a member with no name is listed as %q", m.Name)
	}
	// An LID is not a number and is never written as one.
	if m := c.describeGroupMember(ctx, types.GroupParticipant{JID: types.NewJID("100000000000099", types.HiddenUserServer)}); m.Name != "WhatsApp member" {
		t.Fatalf("a member known only by an LID is listed as %q", m.Name)
	}
}
