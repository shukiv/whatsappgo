package whatsapp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/shukiv/whatsappgo/internal/gateway"
	"github.com/shukiv/whatsappgo/internal/model"
)

// contextInfoName is the full name of WhatsApp's per-message context, the
// part of a message that carries its disappearing timer.
var contextInfoName = (&waE2E.ContextInfo{}).ProtoReflect().Descriptor().FullName()

// messageContextInfo finds the context of whatever a message holds (text,
// picture, poll, card...), looking through wrappers such as view-once. With
// create it adds one where the content has none. A message whose content
// cannot carry a context gives nil.
func messageContextInfo(message *waE2E.Message, create bool) *waE2E.ContextInfo {
	if message == nil {
		return nil
	}
	var found *waE2E.ContextInfo
	message.ProtoReflect().Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		if field.Kind() != protoreflect.MessageKind || field.IsList() || field.IsMap() {
			return true
		}
		content := value.Message()
		if inner, ok := content.Interface().(*waE2E.FutureProofMessage); ok {
			found = messageContextInfo(inner.GetMessage(), create)
			return found == nil
		}
		contextField := content.Descriptor().Fields().ByName("contextInfo")
		if contextField == nil || contextField.Message() == nil || contextField.Message().FullName() != contextInfoName {
			return true
		}
		if !create && !content.Has(contextField) {
			return false
		}
		found, _ = content.Mutable(contextField).Message().Interface().(*waE2E.ContextInfo)
		return false
	})
	return found
}

// withExpiration marks an outgoing message with the chat's disappearing
// timer, as WhatsApp's apps mark every message in a timed chat: the other
// side's app removes it after that long. Plain text has no context, so it
// is sent as the extended text that has one.
func withExpiration(message *waE2E.Message, seconds, setAt int64) {
	if message == nil || seconds <= 0 {
		return
	}
	if message.Conversation != nil {
		message.ExtendedTextMessage = &waE2E.ExtendedTextMessage{Text: message.Conversation}
		message.Conversation = nil
	}
	info := messageContextInfo(message, true)
	if info == nil {
		return
	}
	expiration := uint32(seconds)
	info.Expiration = &expiration
	if setAt > 0 {
		info.EphemeralSettingTimestamp = &setAt
	}
}

// stampExpiration gives an outgoing message the timer kept for its chat.
func (c *Client) stampExpiration(ctx context.Context, chat types.JID, message *waE2E.Message) {
	seconds, setAt, err := c.store.ChatDisappearing(ctx, c.store.CanonicalChatJID(ctx, chat.String()))
	if err == nil {
		withExpiration(message, seconds, setAt)
	}
}

// maxTimer is the longest timer taken from a report: WhatsApp's longest is
// 90 days, and a year leaves room for one it adds.
const maxTimer = 366 * 24 * 60 * 60

// adoptTimer keeps a chat's timer as a message or a change reports it, when
// the report is newer than what is kept, and tells the windows. A setting
// cannot be later than the message that carries it (sentAt, the server's
// time; zero for the phone's own history) or than now: a time ahead would
// stop every later change from being taken.
func (c *Client) adoptTimer(ctx context.Context, chat types.JID, seconds, setAt int64, sentAt time.Time) bool {
	if seconds < 0 || seconds > maxTimer || setAt < 0 {
		return false
	}
	if !sentAt.IsZero() && setAt > sentAt.Unix() {
		setAt = sentAt.Unix()
	}
	if now := time.Now().Unix(); setAt > now {
		setAt = now
	}
	chatJID := c.store.CanonicalChatJID(ctx, chat.String())
	changed, err := c.store.SetChatDisappearingAt(ctx, chatJID, seconds, setAt)
	if err != nil || !changed {
		return false
	}
	c.emit(gateway.Event{Name: "chat.updated", Data: map[string]any{"jid": chatJID, "disappearing_seconds": seconds}})
	return true
}

// oneToOne is a chat with one other person, where either of the two may set
// the timer with a message. In a group only the group's settings do.
func oneToOne(chat types.JID) bool {
	return chat.Server == types.DefaultUserServer || chat.Server == types.HiddenUserServer
}

// recordTimerNotice keeps the notice a chat shows when its timer changes, as
// WhatsApp's apps show one for every change, whoever made it. It is not
// unread and notifies nobody.
func (c *Client) recordTimerNotice(ctx context.Context, msg model.Message, seconds int64) {
	if msg.ID == "" || msg.ChatJID == "" {
		return
	}
	msg.Kind = "timer"
	msg.Body = ""
	msg.Mentions = nil
	msg.TimerSeconds = seconds
	msg.ChatJID = c.store.CanonicalChatJID(ctx, msg.ChatJID)
	// Written once and never over another message: a change message's ID is
	// chosen by whoever sent it, and could be one already stored here.
	if _, err := c.store.GetMessage(ctx, msg.ChatJID, msg.ID); !errors.Is(err, sql.ErrNoRows) {
		return
	}
	if msg.Status == "" {
		msg.Status = "received"
	}
	if err := c.store.UpsertMessage(ctx, msg, "", false); err != nil {
		c.emit(gateway.Event{Name: "daemon.error", Data: map[string]string{"message": "save timer notice: " + err.Error()}})
		return
	}
	c.emit(gateway.Event{Name: "message.upsert", Data: msg})
}

// timerNoticeID names a notice that has no message of its own (the owner's
// change made here, a group's change) by its moment and timer, so the same
// change reported twice is one notice.
func timerNoticeID(at time.Time, seconds int64) string {
	return fmt.Sprintf("timer-%d-%d", at.UnixMilli(), seconds)
}
