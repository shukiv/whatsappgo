package whatsapp

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/shukiv/whatsappgo/internal/model"
	"go.mau.fi/whatsmeow"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	waStore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func channelJID(t *testing.T) types.JID {
	t.Helper()
	jid, err := types.ParseJID("120363421242390117@newsletter")
	if err != nil {
		t.Fatal(err)
	}
	return jid
}

func post(id, text string, at time.Time) *types.NewsletterMessage {
	return &types.NewsletterMessage{
		MessageID: types.MessageID(id),
		Type:      "text",
		Timestamp: at,
		Message:   &waE2E.Message{Conversation: proto.String(text)},
	}
}

// A followed channel used to open onto nothing: only posts made after linking
// arrive unasked, so the earlier ones have to be asked for.
func TestAFollowedChannelOpensOntoItsPosts(t *testing.T) {
	c := newConflictClient(t)
	jid := channelJID(t)
	when := time.Unix(1790000000, 0)
	c.fetchNewsletterMessages = func(_ context.Context, asked types.JID, params *whatsmeow.GetNewsletterMessagesParams) ([]*types.NewsletterMessage, error) {
		if asked != jid {
			t.Fatalf("asked the wrong channel: %s", asked)
		}
		if params == nil || params.Count <= 0 {
			t.Fatal("asked for no posts at all")
		}
		return []*types.NewsletterMessage{
			post("POST1", "first", when),
			post("POST2", "second", when.Add(time.Minute)),
		}, nil
	}
	c.newsletterInfo = func(context.Context, types.JID) (*types.NewsletterMetadata, error) {
		meta := &types.NewsletterMetadata{}
		meta.ThreadMeta.Name.Text = "Labtop"
		return meta, nil
	}

	got, err := c.ChannelMessages(context.Background(), jid.String(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("read %d posts, want 2", len(got))
	}
	page, err := c.store.ListMessagesBefore(context.Background(), jid.String(), 0, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 2 {
		t.Fatalf("kept %d posts, want 2", len(page.Messages))
	}
	if page.Messages[0].Body != "first" || page.Messages[1].Body != "second" {
		t.Fatalf("the posts are not the ones that were read: %+v", page.Messages)
	}
	chat, err := c.store.GetChat(context.Background(), jid.String())
	if err != nil {
		t.Fatal(err)
	}
	// Without the channel's own name the conversation is headed by its
	// numeric address, which names nothing to a reader.
	if chat.Title != "Labtop" {
		t.Fatalf("the conversation is called %q, want the channel's name", chat.Title)
	}
}

// Reading the same channel twice is what happens every time it is opened. It
// must leave one copy of each post rather than a second conversation's worth.
func TestReadingAChannelTwiceKeepsOneCopyOfEachPost(t *testing.T) {
	c := newConflictClient(t)
	jid := channelJID(t)
	when := time.Unix(1790000000, 0)
	c.fetchNewsletterMessages = func(context.Context, types.JID, *whatsmeow.GetNewsletterMessagesParams) ([]*types.NewsletterMessage, error) {
		return []*types.NewsletterMessage{post("POST1", "first", when)}, nil
	}
	for i := 0; i < 2; i++ {
		if _, err := c.ChannelMessages(context.Background(), jid.String(), 10); err != nil {
			t.Fatal(err)
		}
	}
	page, err := c.store.ListMessagesBefore(context.Background(), jid.String(), 0, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 {
		t.Fatalf("kept %d copies of one post, want 1", len(page.Messages))
	}
}

// Only a channel is read this way. A conversation address sent here would ask
// WhatsApp for a channel that does not exist.
func TestOnlyAChannelAddressIsReadAsAChannel(t *testing.T) {
	c := newConflictClient(t)
	c.fetchNewsletterMessages = func(context.Context, types.JID, *whatsmeow.GetNewsletterMessagesParams) ([]*types.NewsletterMessage, error) {
		t.Fatal("a conversation was asked for as if it were a channel")
		return nil, nil
	}
	for _, target := range []string{"972500000000@s.whatsapp.net", "120363199566278436@g.us", "status@broadcast", "", "not-an-address"} {
		if _, err := c.ChannelMessages(context.Background(), target, 10); err == nil {
			t.Fatalf("%q was accepted as a channel", target)
		}
	}
}

// A channel that cannot be reached leaves nothing behind. An empty page is
// better than a conversation of half-read posts.
func TestAChannelThatCannotBeReachedStoresNothing(t *testing.T) {
	c := newConflictClient(t)
	jid := channelJID(t)
	c.fetchNewsletterMessages = func(context.Context, types.JID, *whatsmeow.GetNewsletterMessagesParams) ([]*types.NewsletterMessage, error) {
		return nil, errors.New("disconnected")
	}
	if _, err := c.ChannelMessages(context.Background(), jid.String(), 10); err == nil {
		t.Fatal("a failure to read the channel was reported as success")
	}
	page, err := c.store.ListMessagesBefore(context.Background(), jid.String(), 0, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 0 {
		t.Fatalf("kept %d posts after a failed read", len(page.Messages))
	}
}

func group(jid, name string) *types.GroupInfo {
	parsed, _ := types.ParseJID(jid)
	info := &types.GroupInfo{JID: parsed}
	info.Name = name
	return info
}

func linkedTo(child *types.GroupInfo, parent string) *types.GroupInfo {
	parsed, _ := types.ParseJID(parent)
	child.LinkedParentJID = parsed
	return child
}

// Being in a community's group is how nearly everybody is in a community at
// all. Listing only the communities joined in their own right left this page
// empty for them.
func TestACommunityYouAreInThroughOneOfItsGroupsIsListed(t *testing.T) {
	c := newConflictClient(t)
	c.joinedGroups = func(context.Context) ([]*types.GroupInfo, error) {
		return []*types.GroupInfo{
			group("120363199566278436@g.us", "Servers"),
			linkedTo(group("120363405945307927@g.us", "Announcements"), "120363111111111111@g.us"),
		}, nil
	}
	c.groupInfo = func(_ context.Context, jid types.JID) (*types.GroupInfo, error) {
		if jid.String() != "120363111111111111@g.us" {
			t.Fatalf("looked up %s rather than the community", jid)
		}
		info := group(jid.String(), "Neighbourhood")
		info.Topic = "Everything local"
		info.ParticipantCount = 42
		return info, nil
	}
	got, err := c.ListCommunities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("listed %d communities, want 1: %+v", len(got), got)
	}
	if got[0].JID != "120363111111111111@g.us" || got[0].Name != "Neighbourhood" ||
		got[0].Description != "Everything local" || got[0].ParticipantCount != 42 {
		t.Fatalf("the community is listed without its details: %+v", got[0])
	}
}

// A community and several of its groups all name the same community. It
// belongs on the page once.
func TestACommunityIsListedOnceHoweverManyOfItsGroupsYouAreIn(t *testing.T) {
	c := newConflictClient(t)
	parent := group("120363111111111111@g.us", "Neighbourhood")
	parent.IsParent = true
	c.joinedGroups = func(context.Context) ([]*types.GroupInfo, error) {
		return []*types.GroupInfo{
			parent,
			linkedTo(group("120363405945307927@g.us", "Announcements"), "120363111111111111@g.us"),
			linkedTo(group("120363421808468557@g.us", "Chatter"), "120363111111111111@g.us"),
		}, nil
	}
	c.groupInfo = func(_ context.Context, jid types.JID) (*types.GroupInfo, error) {
		t.Fatalf("looked up %s, which was already listed", jid)
		return nil, nil
	}
	got, err := c.ListCommunities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("listed %d communities, want 1: %+v", len(got), got)
	}
	if got[0].Name != "Neighbourhood" {
		t.Fatalf("the community lost its name: %+v", got[0])
	}
}

// A community whose details cannot be read is still one this account is in.
// Dropping it is the empty page this change exists to fix.
func TestACommunityWhoseDetailsCannotBeReadIsStillListed(t *testing.T) {
	c := newConflictClient(t)
	c.joinedGroups = func(context.Context) ([]*types.GroupInfo, error) {
		return []*types.GroupInfo{
			linkedTo(group("120363405945307927@g.us", "Announcements"), "120363111111111111@g.us"),
		}, nil
	}
	c.groupInfo = func(context.Context, types.JID) (*types.GroupInfo, error) {
		return nil, errors.New("not available")
	}
	got, err := c.ListCommunities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("listed %d communities, want 1", len(got))
	}
	if got[0].JID != "120363111111111111@g.us" || got[0].Name == "" {
		t.Fatalf("the community is listed with nothing to identify it: %+v", got[0])
	}
}

// Only a channel's owner or an admin may post in it. Anybody else is told so
// before anything is sent, and the post never leaves this computer.
func TestPostingInAChannelNeedsToRunIt(t *testing.T) {
	jid := channelJID(t)
	for role, allowed := range map[types.NewsletterRole]bool{
		types.NewsletterRoleOwner:      true,
		types.NewsletterRoleAdmin:      true,
		types.NewsletterRoleSubscriber: false,
		types.NewsletterRoleGuest:      false,
		"":                             false,
	} {
		c := newConflictClient(t)
		c.newsletterInfo = func(context.Context, types.JID) (*types.NewsletterMetadata, error) {
			return &types.NewsletterMetadata{ID: jid, ViewerMeta: &types.NewsletterViewerMetadata{Role: role}}, nil
		}
		var sentTo types.JID
		var sent *waE2E.Message
		c.sendChannelPost = func(_ context.Context, to types.JID, message *waE2E.Message) (whatsmeow.SendResponse, error) {
			sentTo, sent = to, message
			return whatsmeow.SendResponse{ID: "POSTED1", Timestamp: time.Unix(1790000000, 0)}, nil
		}
		got, err := c.PostToChannel(context.Background(), jid.String(), "Opening hours change on Monday")
		if !allowed {
			if !errors.Is(err, errNotRunningChannel) || sent != nil {
				t.Fatalf("role %q: posted (%v) or gave the wrong reason: %v", role, sent != nil, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("role %q: %v", role, err)
		}
		if sentTo != jid || sent.GetConversation() != "Opening hours change on Monday" {
			t.Fatalf("role %q: sent %q to %s", role, sent.GetConversation(), sentTo)
		}
		// Described as the channel's own, the way a fetched post is, so that
		// fetching it again replaces it.
		if got.ID != "POSTED1" || got.ChatJID != jid.String() || got.SenderJID != jid.String() || got.FromMe || got.Body != "Opening hours change on Monday" {
			t.Fatalf("role %q: the post was described as %#v", role, got)
		}
	}
}

// A post goes to a channel and nowhere else, and an empty one is not sent.
func TestPostingRefusesAnythingButAChannel(t *testing.T) {
	c := newConflictClient(t)
	c.newsletterInfo = func(context.Context, types.JID) (*types.NewsletterMetadata, error) {
		t.Fatal("asked WhatsApp about something that is not a channel")
		return nil, nil
	}
	c.sendChannelPost = func(context.Context, types.JID, *waE2E.Message) (whatsmeow.SendResponse, error) {
		t.Fatal("sent something that should have been refused")
		return whatsmeow.SendResponse{}, nil
	}
	for _, target := range []string{"15551234567@s.whatsapp.net", "120363000000000000@g.us", "status@broadcast"} {
		if _, err := c.PostToChannel(context.Background(), target, "hello"); err == nil {
			t.Fatalf("posted to %s", target)
		}
	}
	if _, err := c.PostToChannel(context.Background(), channelJID(t).String(), "  "); err == nil {
		t.Fatal("posted an empty update")
	}
}

// A channel's picture is fetched by the path its listing names, kept, and
// fetched again only when WhatsApp names a different picture.
func TestAChannelsPictureIsKeptUntilItChanges(t *testing.T) {
	c := newConflictClient(t)
	c.mediaDir = t.TempDir()
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 96, 96))); err != nil {
		t.Fatal(err)
	}
	var asked []string
	c.downloadPath = func(_ context.Context, path string) ([]byte, error) {
		asked = append(asked, path)
		return picture.Bytes(), nil
	}
	jid := channelJID(t)
	first := c.channelPicture(context.Background(), jid, types.ProfilePictureInfo{ID: "1", DirectPath: "/v/one"})
	if first == "" {
		t.Fatal("no picture was kept")
	}
	if info, err := os.Stat(first); err != nil || info.Size() == 0 {
		t.Fatalf("the kept picture %q cannot be read: %v", first, err)
	}
	if again := c.channelPicture(context.Background(), jid, types.ProfilePictureInfo{ID: "1", DirectPath: "/v/one"}); again != first {
		t.Fatalf("the same picture came back as %q, not %q", again, first)
	}
	if len(asked) != 1 {
		t.Fatalf("an unchanged picture was fetched %d times", len(asked))
	}
	if changed := c.channelPicture(context.Background(), jid, types.ProfilePictureInfo{ID: "2", DirectPath: "/v/two"}); changed == "" || len(asked) != 2 || asked[1] != "/v/two" {
		t.Fatalf("a new picture was not fetched: %q after %v", changed, asked)
	}
	// No path, or one that is not WhatsApp's, is not asked for.
	for _, path := range []string{"", "https://example.invalid/p.jpg"} {
		if got := c.channelPicture(context.Background(), jid, types.ProfilePictureInfo{ID: "3", DirectPath: path}); got != "" {
			t.Fatalf("path %q gave %q", path, got)
		}
	}
	if len(asked) != 2 {
		t.Fatalf("a bad path was fetched: %v", asked)
	}
	// What is not a picture, or is too big to open, is not kept.
	var huge bytes.Buffer
	if err := png.Encode(&huge, image.NewGray(image.Rect(0, 0, 2100, 2100))); err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{[]byte("not a picture"), huge.Bytes()} {
		c.downloadPath = func(context.Context, string) ([]byte, error) { return data, nil }
		if got := c.channelPicture(context.Background(), jid, types.ProfilePictureInfo{ID: "4", DirectPath: "/v/four"}); got != "" {
			t.Fatalf("a picture of %d bytes that cannot be shown was kept as %q", len(data), got)
		}
	}
}

// A person's About comes from their profile, under whichever of their
// addresses WhatsApp files the answer. Only a person is asked about.
func TestAPersonsAboutIsRead(t *testing.T) {
	c := newConflictClient(t)
	var asked []types.JID
	c.userInfo = func(_ context.Context, jids []types.JID) (map[types.JID]types.UserInfo, error) {
		asked = append(asked, jids...)
		filed := jids[0]
		if filed.Server == types.HiddenUserServer {
			filed = types.NewJID("573007654321", types.DefaultUserServer)
		}
		return map[types.JID]types.UserInfo{filed: {Status: "Out walking the dog"}}, nil
	}
	for _, address := range []string{"573007654321@s.whatsapp.net", "100000000000077:17@lid"} {
		about, err := c.ContactAbout(context.Background(), address)
		if err != nil || about != "Out walking the dog" {
			t.Fatalf("%s: About %q, %v", address, about, err)
		}
	}
	if asked[1].Device != 0 {
		t.Fatalf("a device was asked about: %v", asked[1])
	}
	for _, address := range []string{"120363000000000000@g.us", "120363421242390117@newsletter", "status@broadcast", "nonsense"} {
		if _, err := c.ContactAbout(context.Background(), address); err == nil {
			t.Fatalf("%s was asked about", address)
		}
	}
	if len(asked) != 2 {
		t.Fatalf("asked about %v", asked)
	}
}

// New chat lists the address book A to Z: saved names only, each person
// once and under their number when it is known, never this account itself.
func TestTheAddressBookListsSavedPeopleOnce(t *testing.T) {
	c := newConflictClient(t)
	ana := types.NewJID("573001111111", types.DefaultUserServer)
	anaLID := types.NewJID("100000000000001", types.HiddenUserServer)
	bruno := types.NewJID("200000000000002", types.HiddenUserServer)
	stranger := types.NewJID("573002222222", types.DefaultUserServer)
	group := types.NewJID("120363000000000000", types.GroupServer)
	c.allContacts = func(context.Context) (map[types.JID]types.ContactInfo, error) {
		return map[types.JID]types.ContactInfo{
			ana:      {Found: true, FullName: "ana Ruiz"},
			anaLID:   {Found: true, FullName: "Ana Ruiz"},
			bruno:    {Found: true, FirstName: "Bruno"},
			stranger: {Found: true, PushName: "Someone I never saved"},
			group:    {Found: true, FullName: "Not a person"},
		}, nil
	}
	c.lookupIdentity = func(_ context.Context, jid types.JID) types.JID {
		switch jid {
		case anaLID:
			return ana
		case ana:
			return anaLID
		}
		return types.EmptyJID
	}
	// Ana's chat is filed under her LID and has her picture; Bruno has none.
	ctx := context.Background()
	if err := c.store.UpdateChatAvatar(ctx, anaLID.String(), "/avatars/ana.jpg"); err != nil {
		t.Fatal(err)
	}
	book, err := c.AddressBook(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(book) != 2 || book[0].Name != "ana Ruiz" || book[0].JID != anaLID.String() || book[0].Phone != "573001111111" ||
		book[0].AvatarPath != "/avatars/ana.jpg" ||
		book[1].Name != "Bruno" || book[1].JID != bruno.String() || book[1].Phone != "" || book[1].AvatarPath != "" {
		t.Fatalf("the address book is %+v", book)
	}
}

func TestTheStatusCarriesThisAccountsNumberAsWhatsAppWritesIt(t *testing.T) {
	for jid, want := range map[string]string{
		"573001234567:3@s.whatsapp.net": "+57 300 1234567",
		"573001234567@s.whatsapp.net":   "+57 300 1234567",
		"100000000000001@lid":           "",
		"":                              "",
	} {
		if got := ownPhone(jid); got != want {
			t.Errorf("ownPhone(%q) = %q, want %q", jid, got, want)
		}
	}
	c := newConflictClient(t)
	c.wa = &whatsmeow.Client{Store: &waStore.Device{LID: types.NewJID("100000000000001", types.HiddenUserServer)}}
	c.setStatus(func(s *model.ConnectionStatus) { s.UserJID = "573001234567:3@s.whatsapp.net" })
	if got := c.Status(); got.UserPhone != "+57 300 1234567" || got.UserLID != "100000000000001@lid" {
		t.Fatalf("the status gives the number as %q and the LID as %q", got.UserPhone, got.UserLID)
	}
	// Logged out, neither is kept.
	c.setStatus(func(s *model.ConnectionStatus) { s.UserJID = "" })
	if got := c.Status(); got.UserPhone != "" || got.UserLID != "" {
		t.Fatalf("logged out, the status still gives %q and %q", got.UserPhone, got.UserLID)
	}
}
