package whatsapp

import (
	"context"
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
	}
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
