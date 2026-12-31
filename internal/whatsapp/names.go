package whatsapp

import (
	"context"
	"errors"
	"sort"
	"strings"

	"go.mau.fi/whatsmeow/types"

	"github.com/shukiv/whatsappgo/internal/model"
)

// NameUnsavedChats marks the direct chats with someone this phone has not
// saved. WhatsApp titles those by the number and keeps the name the person
// gave themselves as "~name"; a saved contact keeps its saved name, and a
// business its business name. The stored title is not changed: it is what
// search, notifications and the command line match chats by.
func (c *Client) NameUnsavedChats(ctx context.Context, chats []model.Chat) {
	for i := range chats {
		chat := &chats[i]
		if chat.IsGroup {
			continue
		}
		jid, err := types.ParseJID(chat.JID)
		if err != nil || (jid.Server != types.DefaultUserServer && jid.Server != types.HiddenUserServer) || c.isOwnIdentity(jid) {
			continue
		}
		phone := c.store.ChatPhone(ctx, chat.JID)
		if phone == "" && jid.Server == types.HiddenUserServer {
			phone = c.mappedIdentity(ctx, jid).User
		}
		// The address book may hold the person under either address: the
		// LID entry often has only a push name while the phone entry has the
		// saved name, so both are asked.
		contacts := []types.ContactInfo{c.contactInfo(ctx, jid)}
		if phone != "" && jid.Server == types.HiddenUserServer {
			contacts = append(contacts, c.contactInfo(ctx, types.NewJID(phone, types.DefaultUserServer)))
		}
		chat.UnsavedNumber, chat.PushName, _ = unsavedName(chat.Title, jid.User, phone, contacts)
		chat.DisplayPhone = displayPhone(phone)
	}
}

// NameGroupSenders fills in SenderContact, or SenderPhone for someone this
// phone has not saved, and SenderAvatarPath when their picture is here, on
// group messages from other people. The writer of a quoted message is named
// the same way.
func (c *Client) NameGroupSenders(ctx context.Context, messages []model.Message) {
	if c.store == nil {
		return
	}
	known := make(map[string]senderLabel)
	for i := range messages {
		m := &messages[i]
		if !strings.HasSuffix(m.ChatJID, "@"+types.GroupServer) {
			continue
		}
		label := func(sender string) senderLabel {
			found, ok := known[sender]
			if !ok {
				found = c.groupSenderLabel(ctx, sender)
				known[sender] = found
			}
			return found
		}
		if !m.FromMe && m.SenderJID != "" {
			found := label(m.SenderJID)
			m.SenderContact, m.SenderPhone, m.SenderAvatarPath = found.contact, found.phone, found.avatar
		}
		if m.ReplyTo != "" && !m.ReplyFromMe && m.ReplySenderJID != "" {
			found := label(m.ReplySenderJID)
			m.ReplySenderContact, m.ReplySenderPhone = found.contact, found.phone
		}
	}
}

type senderLabel struct{ contact, phone, avatar string }

func (c *Client) groupSenderLabel(ctx context.Context, sender string) (result senderLabel) {
	jid, err := types.ParseJID(sender)
	if err != nil || (jid.Server != types.DefaultUserServer && jid.Server != types.HiddenUserServer) {
		return result
	}
	jid = jid.ToNonAD()
	phone := c.store.ChatPhone(ctx, jid.String())
	if phone == "" && jid.Server == types.HiddenUserServer {
		phone = c.mappedIdentity(ctx, jid).User
	}
	// Their picture is their own chat's, filed under either address.
	addresses := []string{jid.String()}
	if phone != "" && jid.Server == types.HiddenUserServer {
		addresses = append(addresses, types.NewJID(phone, types.DefaultUserServer).String())
	}
	for _, address := range addresses {
		if chat, err := c.store.GetChat(ctx, address); err == nil && chat.AvatarPath != "" {
			result.avatar = chat.AvatarPath
			break
		}
	}
	// As for a direct chat, the saved name may sit on either address.
	contacts := []types.ContactInfo{c.contactInfo(ctx, jid)}
	if phone != "" && jid.Server == types.HiddenUserServer {
		contacts = append(contacts, c.contactInfo(ctx, types.NewJID(phone, types.DefaultUserServer)))
	}
	// A business names itself, so its name does not count as saved: it still
	// reads as someone the phone does not know, with its number.
	for _, info := range contacts {
		if name := strings.TrimSpace(firstNonEmpty(info.FullName, info.FirstName)); name != "" {
			result.contact = name
			return result
		}
	}
	result.phone = displayPhone(phone)
	return result
}

// memberNames is how WhatsApp names someone in a group's list: the name
// this phone saved them under, with its first name, else the name they gave
// themselves. Either may sit on any of their addresses. A business's own
// name is not a saved one.
func (c *Client) memberNames(ctx context.Context, addresses []types.JID) (contact, first, push string) {
	for _, jid := range addresses {
		info := c.contactInfo(ctx, jid)
		if contact == "" {
			if name := strings.TrimSpace(firstNonEmpty(info.FullName, info.FirstName)); name != "" {
				contact = name
				if first = strings.TrimSpace(info.FirstName); first == "" {
					first = strings.Fields(name)[0]
				}
			}
		}
		if push == "" {
			push = strings.TrimSpace(info.PushName)
		}
	}
	return contact, first, push
}

// contactInfo is the address book's entry for jid, or nothing.
func (c *Client) contactInfo(ctx context.Context, jid types.JID) types.ContactInfo {
	if c.lookupContact != nil {
		return c.lookupContact(ctx, jid)
	}
	if c.wa == nil || c.wa.Store == nil || c.wa.Store.Contacts == nil {
		return types.ContactInfo{}
	}
	info, err := c.wa.Store.Contacts.GetContact(ctx, jid)
	if err != nil {
		return types.ContactInfo{}
	}
	return info
}

// unsavedName decides whether a direct chat is titled by number, and with
// which number and push name. It is not when any of the person's entries has
// a saved or business name, when no phone number is known (a LID with no
// number linked to it stays as it is), or when the chat's title came from
// anywhere but the person themselves - a name given in this app, or one the
// phone sent with the chat's history.
func unsavedName(title, user, phone string, contacts []types.ContactInfo) (number, push string, ok bool) {
	for _, info := range contacts {
		if strings.TrimSpace(info.FullName) != "" || strings.TrimSpace(info.FirstName) != "" ||
			strings.TrimSpace(info.BusinessName) != "" {
			return "", "", false
		}
		if push == "" {
			push = strings.TrimSpace(info.PushName)
		}
	}
	number = displayPhone(phone)
	if number == "" {
		return "", "", false
	}
	switch strings.TrimSpace(title) {
	case "", user, phone, "+" + phone, push:
		return number, push, true
	}
	return "", "", false
}

// AddressBook lists the people saved in this phone's address book, A to Z, as
// WhatsApp Web's New chat does. An entry is saved when the phone gave it a
// name; one that only carries the name a person chose for themselves is not.
// A person appears once, under the address their chat is filed under: the
// LID when it is known, as WhatsApp Web files it, which also picks the colour
// of their default picture.
func (c *Client) AddressBook(ctx context.Context) ([]model.Contact, error) {
	all := c.allContacts
	if all == nil {
		if c.wa == nil || c.wa.Store == nil || c.wa.Store.Contacts == nil {
			return nil, errors.New("not linked")
		}
		all = c.wa.Store.Contacts.GetAllContacts
	}
	entries, err := all(ctx)
	if err != nil {
		return nil, err
	}
	savedName := func(info types.ContactInfo) string {
		if name := strings.TrimSpace(info.FullName); name != "" {
			return name
		}
		return strings.TrimSpace(info.FirstName)
	}
	result := make([]model.Contact, 0, len(entries))
	listed := make(map[string]bool)
	add := func(jid types.JID, name, phone string) {
		contact := model.Contact{JID: jid.String(), Name: name, Phone: phone}
		if jid.Server == types.DefaultUserServer {
			if lid := c.mappedIdentity(ctx, jid); lid.Server == types.HiddenUserServer {
				contact.JID = lid.ToNonAD().String()
			}
		}
		// A chat may still be filed under the phone number.
		for _, address := range []string{contact.JID, jid.String()} {
			if chat, err := c.store.GetChat(ctx, address); err == nil {
				contact.JID, contact.AvatarPath = chat.JID, chat.AvatarPath
				break
			}
		}
		result = append(result, contact)
	}
	// Phone-number entries first, so a person saved under both addresses is
	// listed by the number.
	for jid, info := range entries {
		name := savedName(info)
		if name == "" || jid.Server != types.DefaultUserServer || c.isOwnIdentity(jid) || listed[jid.User] {
			continue
		}
		listed[jid.User] = true
		add(jid.ToNonAD(), name, jid.User)
	}
	for jid, info := range entries {
		name := savedName(info)
		if name == "" || jid.Server != types.HiddenUserServer || c.isOwnIdentity(jid) {
			continue
		}
		phone := c.mappedIdentity(ctx, jid).User
		if phone != "" && listed[phone] {
			continue
		}
		if phone != "" {
			listed[phone] = true
		}
		add(jid.ToNonAD(), name, phone)
	}
	sort.SliceStable(result, func(i, j int) bool {
		a, b := strings.ToLower(result[i].Name), strings.ToLower(result[j].Name)
		if a != b {
			return a < b
		}
		return result[i].JID < result[j].JID
	})
	return result, nil
}
