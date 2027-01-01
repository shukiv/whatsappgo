package model

import "time"

type ConnectionStatus struct {
	State     string `json:"state"`
	LoggedIn  bool   `json:"logged_in"`
	Connected bool   `json:"connected"`
	UserJID   string `json:"user_jid,omitempty"`
	// UserLID is this account's LID, which picks the colour of its default
	// picture as WhatsApp Web picks it.
	UserLID string `json:"user_lid,omitempty"`
	// UserPhone is this account's number as WhatsApp writes it.
	UserPhone  string `json:"user_phone,omitempty"`
	UserName   string `json:"user_name,omitempty"`
	LastError  string `json:"last_error,omitempty"`
	LastChange int64  `json:"last_change"`
}

// PrivacySettings mirrors the account's WhatsApp privacy choices. The values
// are WhatsApp's own vocabulary ("all", "contacts", "none", ...) rather than a
// local invention, so a setting written here means the same thing on the phone.
type PrivacySettings struct {
	LastSeen     string `json:"last_seen"`
	Online       string `json:"online"`
	ProfilePhoto string `json:"profile_photo"`
	About        string `json:"about"`
	Status       string `json:"status"`
	ReadReceipts string `json:"read_receipts"`
	GroupAdd     string `json:"group_add"`
	CallAdd      string `json:"call_add"`
	Messages     string `json:"messages"`
	Defense      string `json:"defense"`
}

type Chat struct {
	JID                string `json:"jid"`
	Title              string `json:"title"`
	AvatarPath         string `json:"avatar_path,omitempty"`
	LastMessageID      string `json:"last_message_id,omitempty"`
	LastMessageAt      int64  `json:"last_message_at,omitempty"`
	LastMessagePreview string `json:"last_message_preview,omitempty"`
	// The chat list draws the last message the way WhatsApp Web does: a type
	// icon, the sender's receipt state, and a voice note's length. Those need
	// the message's own fields, not just the rendered preview text.
	LastMessageKind       string `json:"last_message_kind,omitempty"`
	LastMessageFromMe     bool   `json:"last_message_from_me"`
	LastMessageStatus     string `json:"last_message_status,omitempty"`
	LastMessageDuration   int    `json:"last_message_duration,omitempty"`
	LastMessageSenderJID  string `json:"last_message_sender_jid,omitempty"`
	LastMessageSenderName string `json:"last_message_sender_name,omitempty"`
	// The lists this chat belongs to, so the sidebar can filter by one
	// without a round trip per chat.
	LabelIDs            []string `json:"label_ids,omitempty"`
	UnreadCount         int      `json:"unread_count"`
	MutedUntil          int64    `json:"muted_until,omitempty"`
	Pinned              bool     `json:"pinned"`
	PinnedAt            int64    `json:"pinned_at,omitempty"`
	Favorite            bool     `json:"favorite"`
	DisappearingSeconds int64    `json:"disappearing_seconds"`
	Archived            bool     `json:"archived"`
	IsGroup             bool     `json:"is_group"`
	// ScheduledCount is how many messages are written and waiting to go in
	// this conversation. A chat holding one belongs in the list even when
	// nothing has been said in it yet, because the reader has work pending
	// there that only this computer knows about.
	ScheduledCount int `json:"scheduled_count,omitempty"`
	// UnsavedNumber and PushName are set only for a direct chat with someone
	// this phone has not saved and who is not a business. WhatsApp titles
	// such a chat by the number, as UnsavedNumber writes it ("+57 300
	// 7654321"), and shows the name they gave themselves as "~PushName".
	// Title keeps the name it had, which callers that match chats by name
	// rely on.
	UnsavedNumber string `json:"unsaved_number,omitempty"`
	PushName      string `json:"push_name,omitempty"`
	// DisplayPhone is a direct chat's number as WhatsApp writes it, saved
	// or not, when it is known ("+57 300 2000000").
	DisplayPhone string `json:"display_phone,omitempty"`
}

// ScheduledMessage is a message written now and meant to go later. It is kept
// on this computer, not on WhatsApp: nothing about it exists for the person it
// is addressed to until it is actually sent, and it can only be sent while
// this app is running. One that comes due with the app closed goes out at the
// next start, late rather than not at all.
type ScheduledMessage struct {
	ID        string `json:"id"`
	ChatJID   string `json:"chat_jid"`
	ChatTitle string `json:"chat_title,omitempty"`
	Text      string `json:"text"`
	// SendAt and the rest are milliseconds since the epoch, as every other
	// time in this program is.
	SendAt    int64  `json:"send_at"`
	CreatedAt int64  `json:"created_at"`
	SentAt    int64  `json:"sent_at,omitempty"`
	MessageID string `json:"message_id,omitempty"`
	// Error is what went wrong the last time sending was tried. A row keeps
	// its place in the queue after a failure, so a network that comes back
	// sends it on the next sweep.
	Error string `json:"error,omitempty"`
}

// Label is one of WhatsApp's chat lists. WhatsApp Web calls them lists in the
// interface and labels on the wire.
type Label struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color int    `json:"color"`
	// ListType is WhatsApp's kind of list (waSyncAction.LabelEditAction_ListType).
	// Built-in lists such as Unread are already the default filters, so only
	// plain, predefined and custom lists are listed as lists of their own.
	ListType int `json:"-"`
	// Inactive lists are switched off on the phone and hidden there too.
	Inactive bool `json:"-"`
}

// MessageRevision is one version a message has had. The first revision a
// message gains is the text it was written with; each later one is what it said
// before the next correction replaced it. A revision survives the message being
// deleted for everyone, which is the only way to see what a deleted message
// said.
type MessageRevision struct {
	MessageID  string `json:"message_id"`
	ChatJID    string `json:"chat_jid"`
	Revision   int    `json:"revision"`
	Body       string `json:"body"`
	Kind       string `json:"kind"`
	RecordedAt int64  `json:"recorded_at"`
	// Reason says what replaced this version: "edited" or "deleted".
	Reason string `json:"reason"`
}

// ParticipantReceipt is how far one group member got with a message this
// account sent: when it reached their phone, when they read it and, for a
// voice note or video, when they played it. Zero means not yet.
type ParticipantReceipt struct {
	JID         string `json:"jid"`
	DeliveredAt int64  `json:"delivered_at"`
	ReadAt      int64  `json:"read_at"`
	PlayedAt    int64  `json:"played_at"`
}

type Message struct {
	ID         string `json:"id"`
	ChatJID    string `json:"chat_jid"`
	SenderJID  string `json:"sender_jid,omitempty"`
	SenderName string `json:"sender_name,omitempty"`
	// In a group, the name this phone saved the sender under, or for someone
	// it has not saved, their number as WhatsApp writes it. SenderName stays
	// the name they gave themselves. See gateway.SenderNamer.
	SenderContact string `json:"sender_contact,omitempty"`
	SenderPhone   string `json:"sender_phone,omitempty"`
	// In a group, the sender's picture when this computer has one.
	SenderAvatarPath string    `json:"sender_avatar_path,omitempty"`
	Timestamp        int64     `json:"timestamp"`
	Kind             string    `json:"kind"`
	Body             string    `json:"body,omitempty"`
	Mentions         []Mention `json:"mentions,omitempty"`
	FromMe           bool      `json:"from_me"`
	Status           string    `json:"status"`
	DeliveredAt      int64     `json:"delivered_at,omitempty"`
	ReadAt           int64     `json:"read_at,omitempty"`
	PlayedAt         int64     `json:"played_at,omitempty"`
	Starred          bool      `json:"starred,omitempty"`
	ChatTitle        string    `json:"chat_title,omitempty"`
	ForwardingScore  int       `json:"forwarding_score,omitempty"`
	ReplyTo          string    `json:"reply_to,omitempty"`
	// The chat the quoted message is in, when it is not this one: a private
	// reply to a group's message, or a reply to a status.
	ReplyChatJID string `json:"reply_chat_jid,omitempty"`
	ReplyPreview string `json:"reply_preview,omitempty"`
	ReplySender  string `json:"reply_sender,omitempty"`
	// Who wrote the quoted message, and in a group, as SenderContact and
	// SenderPhone do for the writer: their saved name, or their number when
	// this phone has not saved them.
	ReplySenderJID     string `json:"reply_sender_jid,omitempty"`
	ReplySenderContact string `json:"reply_sender_contact,omitempty"`
	ReplySenderPhone   string `json:"reply_sender_phone,omitempty"`
	ReplyFromMe        bool   `json:"reply_from_me,omitempty"`
	ReplyViewOnce      bool   `json:"reply_view_once,omitempty"`
	Edited             bool   `json:"edited"`
	Revoked            bool   `json:"revoked"`
	// A "timer" notice: the disappearing-message timer its writer set, in
	// seconds; 0 turned it off.
	TimerSeconds   int64  `json:"timer_seconds,omitempty"`
	MediaMIME      string `json:"media_mime,omitempty"`
	MediaName      string `json:"media_name,omitempty"`
	MediaPath      string `json:"media_path,omitempty"`
	MediaThumbnail string `json:"media_thumbnail,omitempty"`
	MediaSize      int64  `json:"media_size,omitempty"`
	GIFPlayback    bool   `json:"gif_playback,omitempty"`
	// Display-only original retained beside the PNG sticker fallback.
	StickerSource   string     `json:"sticker_source,omitempty"`
	StickerAnimated bool       `json:"sticker_animated,omitempty"`
	Reactions       []Reaction `json:"reactions,omitempty"`

	// Voice notes carry the amplitude bars their sender recorded, plus the
	// length of the recording, so the bubble can draw a real waveform.
	MediaDuration int   `json:"media_duration,omitempty"`
	AudioWaveform []int `json:"audio_waveform,omitempty"`

	// A shared contact and a shared place, as the sender wrote them.
	ContactName  string  `json:"contact_name,omitempty"`
	ContactPhone string  `json:"contact_phone,omitempty"`
	ContactCount int     `json:"contact_count,omitempty"`
	Latitude     float64 `json:"latitude,omitempty"`
	Longitude    float64 `json:"longitude,omitempty"`

	// Link preview, as supplied by the sender inside the message. WhatsApp
	// resolves the page when the message is composed, so no page is fetched
	// here and no request leaks to the sites people link to.
	LinkURL         string `json:"link_url,omitempty"`
	LinkTitle       string `json:"link_title,omitempty"`
	LinkDescription string `json:"link_description,omitempty"`
	LinkThumbnail   string `json:"link_thumbnail,omitempty"`

	// A question with tappable answers, when the message carries one. It is a
	// pointer because the overwhelming majority of messages are not questions
	// and every one of them would otherwise carry an empty object.
	Prompt *MessagePrompt `json:"prompt,omitempty"`
}

// MessagePrompt is a question somebody asked with tappable answers, as it
// arrived. WhatsApp has four shapes for this and they are flattened to one
// here, because the only thing a reader needs to know is what was asked and
// what may be pressed.
type MessagePrompt struct {
	// Footer is the small print under the question.
	Footer string `json:"footer,omitempty"`
	// Label names the button that opens a list of choices rather than showing
	// them. Empty when the choices are buttons shown under the question.
	Label   string          `json:"label,omitempty"`
	Choices []MessageChoice `json:"choices"`
}

// MessageChoice is one answer a question offered.
type MessageChoice struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// LinkPreview is resolved only while composing a message. Thumbnail uses the
// JSON package's base64 encoding so the local RPC can carry it without a
// temporary public file or a second HTTP request from QML.
type LinkPreview struct {
	URL           string `json:"url,omitempty"`
	Title         string `json:"title,omitempty"`
	Description   string `json:"description,omitempty"`
	Thumbnail     []byte `json:"thumbnail,omitempty"`
	ThumbnailMIME string `json:"thumbnail_mime,omitempty"`
}

type Reaction struct {
	ChatJID   string `json:"chat_jid"`
	MessageID string `json:"message_id"`
	SenderJID string `json:"sender_jid"`
	Emoji     string `json:"emoji"`
	Timestamp int64  `json:"timestamp"`
	// Who left it, for the panel that lists them. Filled in when a stored
	// message is read; a reaction arriving as an event carries only the JID,
	// which the window already knows how to name.
	SenderName       string `json:"sender_name,omitempty"`
	SenderAvatarPath string `json:"sender_avatar_path,omitempty"`
}

type MessagePage struct {
	Messages   []Message `json:"messages"`
	HasMore    bool      `json:"has_more"`
	NextBefore int64     `json:"next_before,omitempty"`
	// Id of the oldest message in this page. Paging uses it together with
	// NextBefore so messages sharing a timestamp are not skipped.
	NextBeforeID string `json:"next_before_id,omitempty"`
	// Snapshot for the unread divider, taken before opening the chat sends read
	// receipts. The boundary can belong to an older, not-yet-loaded page.
	UnreadCount   int    `json:"unread_count,omitempty"`
	FirstUnreadID string `json:"first_unread_id,omitempty"`
}

// StatusGroup is one contact's active story. Items are ordered from oldest to
// newest so a viewer can play them in the same order they were posted.
type StatusGroup struct {
	SenderJID  string    `json:"sender_jid"`
	SenderName string    `json:"sender_name"`
	AvatarPath string    `json:"avatar_path,omitempty"`
	LatestAt   int64     `json:"latest_at"`
	Items      []Message `json:"items"`
}

// ChatInfo is the local information WhatsAppGo can show for a conversation.
// Shared content is paged separately so opening the drawer stays inexpensive
// even for chats with years of history.
type ChatInfo struct {
	Chat          Chat      `json:"chat"`
	Phone         string    `json:"phone,omitempty"`
	LastSeen      int64     `json:"last_seen,omitempty"`
	PinnedMessage *Message  `json:"pinned_message,omitempty"`
	PinnedUntil   int64     `json:"pinned_until,omitempty"`
	SharedCount   int       `json:"shared_count"`
	MediaCount    int       `json:"media_count"`
	DocumentCount int       `json:"document_count"`
	LinkCount     int       `json:"link_count"`
	Preview       []Message `json:"preview"`
}

type SharedMessagePage struct {
	Messages []Message `json:"messages"`
	HasMore  bool      `json:"has_more"`
	Offset   int       `json:"offset"`
}

type SearchResult struct {
	Messages []Message `json:"messages"`
}

// Contact is an address-book entry. The sidebar search lists people who have
// no conversation yet, which the chat list alone cannot supply.
type Contact struct {
	JID        string `json:"jid"`
	Name       string `json:"name"`
	Phone      string `json:"phone,omitempty"`
	AvatarPath string `json:"avatar_path,omitempty"`
}

type Channel struct {
	JID             string `json:"jid"`
	Name            string `json:"name"`
	Description     string `json:"description,omitempty"`
	SubscriberCount int    `json:"subscriber_count,omitempty"`
	Verified        bool   `json:"verified"`
	Muted           bool   `json:"muted"`
	// Role is this account's part in the channel: owner, admin, subscriber or
	// guest. Only an owner or an admin can post in it.
	Role string `json:"role,omitempty"`
	// AvatarPath is the channel's picture, kept on disk.
	AvatarPath string `json:"avatar_path,omitempty"`
	// The newest post kept here, when it came, and how many are unread, so
	// the channel's row reads as a chat's does.
	LastMessageAt      int64  `json:"last_message_at,omitempty"`
	LastMessagePreview string `json:"last_message_preview,omitempty"`
	UnreadCount        int    `json:"unread_count,omitempty"`
}

type Community struct {
	JID              string `json:"jid"`
	Name             string `json:"name"`
	Description      string `json:"description,omitempty"`
	ParticipantCount int    `json:"participant_count,omitempty"`
}

type CallLog struct {
	ID             string `json:"id"`
	PeerJID        string `json:"peer_jid"`
	PeerName       string `json:"peer_name,omitempty"`
	PeerAvatarPath string `json:"peer_avatar_path,omitempty"`
	Timestamp      int64  `json:"timestamp"`
	Duration       int64  `json:"duration"`
	Incoming       bool   `json:"incoming"`
	Video          bool   `json:"video"`
	Result         string `json:"result"`
}

func NowMillis() int64 { return time.Now().UnixMilli() }
