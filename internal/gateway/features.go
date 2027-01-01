package gateway

import (
	"context"
	"encoding/json"

	"github.com/shukiv/whatsappgo/internal/model"
)

// InteractiveFeatures is an optional extension for the reviewed desktop
// interactions. Implementations must reject unknown methods and validate all
// account, target and permission requirements; the UI is not a trust boundary.
type InteractiveFeatures interface {
	InteractiveFeature(context.Context, string, json.RawMessage) (any, error)
}

// ChatNamer fills in what the chat list needs to name a direct chat the way
// WhatsApp does and the message store cannot know: whether the person is in
// this phone's address book. See model.Chat.UnsavedNumber.
type ChatNamer interface {
	NameUnsavedChats(context.Context, []model.Chat)
}

// MessageForMeDeleter takes one message off this account only, as WhatsApp's
// "Delete for me" does.
type MessageForMeDeleter interface {
	DeleteMessageForMe(ctx context.Context, chatJID, messageID string) error
}

// ChatIdentityLinker links the two addresses of the person a chat is opened
// at, so that one opened at the address a group gave them finds the chat kept
// under their other one.
type ChatIdentityLinker interface {
	LinkChatIdentity(ctx context.Context, chatJID string)
}

// SenderNamer names the people writing in a group the way WhatsApp does:
// by the name this phone saved them under, else by their own name and their
// number. See model.Message.SenderContact.
type SenderNamer interface {
	NameGroupSenders(context.Context, []model.Message)
}
