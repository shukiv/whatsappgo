package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"encoding/hex"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/shukiv/whatsappgo/internal/bugreport"
	"github.com/shukiv/whatsappgo/internal/config"
	"github.com/shukiv/whatsappgo/internal/events"
	"github.com/shukiv/whatsappgo/internal/gateway"
	"github.com/shukiv/whatsappgo/internal/linkpreview"
	"github.com/shukiv/whatsappgo/internal/mediaformat"
	"github.com/shukiv/whatsappgo/internal/model"
	"github.com/shukiv/whatsappgo/internal/notify"
	"github.com/shukiv/whatsappgo/internal/profile"
	"github.com/shukiv/whatsappgo/internal/store"
)

type Service struct {
	store       *store.Store
	gateway     gateway.Gateway
	events      *events.Broker
	unsubscribe func()

	version  string
	accounts int
	started  time.Time
	reporter bugreport.Submitter
	updates  updateState
	// paths is where this profile's databases live. Only the daemon knows it,
	// and only profile.export needs it.
	paths config.Paths
	// shutdown ends the daemon. An export that hands the account to another
	// machine has to stop serving it here, or the retirement it just wrote
	// would not take effect until the next start.
	shutdown func()
	// clock is the time scheduled messages are measured against. Only a test
	// sets it; everything else reads the wall clock.
	clock func() time.Time
	// notifier is the one the daemon posts notifications with, so that a
	// desktop client can hold it. Nil until the daemon sets it.
	notifier notify.Notifier
}

// UseNotifier tells the service which notifier the daemon posts with, so
// notifications.present can answer for it and hold one that presents on
// demand. See notify.OnDemand.
func (s *Service) UseNotifier(n notify.Notifier) { s.notifier = n }

// presentNotifications keeps this daemon presenting notifications for as long
// as the connection that asked stays open: ctx is that connection's, and the
// RPC server cancels it when the client goes away. A daemon started with
// notifications on presents them anyway, and one with none to post through
// says so. The answer is whether notifications now reach the screen from
// here; when they do not, the client presents what the daemon leaves to it.
func (s *Service) presentNotifications(ctx context.Context) (map[string]bool, error) {
	if s.notifier == nil {
		return map[string]bool{"presenting": false}, nil
	}
	if holder, ok := s.notifier.(interface{ Hold(context.Context) error }); ok {
		if err := holder.Hold(ctx); err != nil {
			return nil, fmt.Errorf("present desktop notifications: %w", err)
		}
	}
	return map[string]bool{"presenting": s.notifier.Presents()}, nil
}

// OnShutdownRequest gives the service a way to end the daemon it belongs to.
func (s *Service) OnShutdownRequest(stop func()) { s.shutdown = stop }

// refuseTimerNotice keeps a timer notice out of anything that names a message
// to WhatsApp: the daemon wrote it itself, and WhatsApp never sent it.
func (s *Service) refuseTimerNotice(ctx context.Context, chatJID, messageID string) error {
	if stored, err := s.store.GetMessage(ctx, chatJID, messageID); err == nil && stored.Kind == "timer" {
		return errors.New("a timer notice is not a message WhatsApp knows")
	}
	return nil
}

// OwnProfile tells the service which profile's files it is serving, so that
// profile can be exported. Without it, profile.export is refused rather than
// guessing at a path.
func (s *Service) OwnProfile(paths config.Paths) { s.paths = paths }

func New(st *store.Store, gw gateway.Gateway, broker *events.Broker) *Service {
	s := &Service{
		store:    st,
		gateway:  gw,
		events:   broker,
		version:  "dev",
		accounts: 1,
		started:  time.Now(),
		reporter: bugreport.NewIntakeSubmitter(),
	}
	s.unsubscribe = gw.Subscribe(func(evt gateway.Event) { broker.Publish(events.Event{Name: evt.Name, Data: evt.Data}) })
	return s
}

// Describe records what a bug report should say about this build. The daemon
// knows its version and how many accounts exist; the service does not discover
// either on its own.
func (s *Service) Describe(version string, accounts int) {
	s.version = version
	s.accounts = accounts
}

// SetBugReporter replaces how reports are filed. Only tests use it.
func (s *Service) SetBugReporter(reporter bugreport.Submitter) { s.reporter = reporter }

func (s *Service) bugReportEnvironment() bugreport.Environment {
	status := s.gateway.Status()
	return bugreport.Describe(s.version, status.Connected, status.LoggedIn, s.accounts, s.started)
}

func (s *Service) Close() {
	if s.unsubscribe != nil {
		s.unsubscribe()
	}
}

// identifyStickers records WhatsApp's own hash of each sticker file, read out
// of the payload already stored for that message. The picker shows a list of
// stickers rather than of messages, and without this the same sticker appears
// once for every time anybody sent it.
//
// Bounded and best-effort: it runs on the way to drawing the picker, and a
// sticker that cannot be identified is simply never merged with another.
func (s *Service) identifyStickers(ctx context.Context) {
	pending, err := s.store.StickersWithoutMediaSha(ctx, 500)
	if err != nil {
		return
	}
	for _, item := range pending {
		var raw waE2E.Message
		if proto.Unmarshal(item.Payload, &raw) != nil {
			continue
		}
		hash := raw.GetStickerMessage().GetFileSHA256()
		if len(hash) == 0 {
			continue
		}
		_ = s.store.SetMediaSha(ctx, item.ChatJID, item.MessageID, hex.EncodeToString(hash))
	}
}

func (s *Service) normalizeStickerMessages(ctx context.Context, messages []model.Message) {
	for index := range messages {
		message := &messages[index]
		if message.Kind != "sticker" {
			continue
		}
		message.StickerSource, message.StickerAnimated = mediaformat.StickerSource(message.MediaPath)
		if converted, err := mediaformat.StickerPNG(message.MediaPath); err == nil && converted != message.MediaPath {
			message.MediaPath = converted
			_ = s.store.UpdateMediaPath(ctx, message.ChatJID, message.ID, converted)
		}
		if converted, err := mediaformat.StickerPNG(message.MediaThumbnail); err == nil && converted != message.MediaThumbnail {
			message.MediaThumbnail = converted
			_ = s.store.UpdateMediaThumbnail(ctx, message.ChatJID, message.ID, converted)
		}
	}
}

type chatListParams struct {
	Limit    int    `json:"limit"`
	Offset   int    `json:"offset"`
	Query    string `json:"query"`
	Archived bool   `json:"archived"`
}
type messageListParams struct {
	ChatJID  string `json:"chat_jid"`
	Before   int64  `json:"before"`
	BeforeID string `json:"before_id"`
	Limit    int    `json:"limit"`
	Refresh  bool   `json:"refresh"`
}
type sharedListParams struct {
	ChatJID  string `json:"chat_jid"`
	Category string `json:"category"`
	Offset   int    `json:"offset"`
	Limit    int    `json:"limit"`
}
type historyRequestParams struct {
	ChatJID string `json:"chat_jid"`
	Limit   int    `json:"limit"`
}
type downloadParams struct {
	ChatJID   string `json:"chat_jid"`
	MessageID string `json:"message_id"`
}
type sendTextParams struct {
	ChatJID      string            `json:"chat_jid"`
	Text         string            `json:"text"`
	ReplyTo      string            `json:"reply_to"`
	ReplyChatJID string            `json:"reply_chat_jid"`
	LinkPreview  model.LinkPreview `json:"link_preview"`
	Mentions     []model.Mention   `json:"mentions"`
}
type linkPreviewParams struct {
	Text string `json:"text"`
}
type sendMediaParams struct {
	ChatJID  string `json:"chat_jid"`
	Path     string `json:"path"`
	Caption  string `json:"caption"`
	ReplyTo  string `json:"reply_to"`
	Voice    bool   `json:"voice"`
	Document bool   `json:"document"`
	GIF      bool   `json:"gif"`
	Sticker  bool   `json:"sticker"`
	// What a phone shows of a video before downloading it; videopreview.go.
	// The thumbnail is base64 in JSON.
	Thumbnail []byte `json:"thumbnail"`
	Seconds   int    `json:"seconds"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}
type reactionParams struct {
	ChatJID   string `json:"chat_jid"`
	MessageID string `json:"message_id"`
	SenderJID string `json:"sender_jid"`
	Emoji     string `json:"emoji"`
}
type messagePinParams struct {
	ChatJID         string `json:"chat_jid"`
	MessageID       string `json:"message_id"`
	SenderJID       string `json:"sender_jid"`
	DurationSeconds int64  `json:"duration_seconds"`
}
type messageStarParams struct {
	ChatJID   string `json:"chat_jid"`
	MessageID string `json:"message_id"`
	SenderJID string `json:"sender_jid"`
	FromMe    bool   `json:"from_me"`
	Starred   bool   `json:"starred"`
}
type messageForwardParams struct {
	ChatJID   string `json:"chat_jid"`
	MessageID string `json:"message_id"`
	ToChatJID string `json:"to_chat_jid"`
}
type starredListParams struct {
	Limit   int    `json:"limit"`
	ChatJID string `json:"chat_jid"`
}
type editParams struct {
	ChatJID   string `json:"chat_jid"`
	MessageID string `json:"message_id"`
	SenderJID string `json:"sender_jid"`
	Text      string `json:"text"`
}
type readParams struct {
	ChatJID    string   `json:"chat_jid"`
	SenderJID  string   `json:"sender_jid"`
	MessageIDs []string `json:"message_ids"`
	Timestamp  int64    `json:"timestamp"`
}
type playedParams struct {
	ChatJID   string `json:"chat_jid"`
	SenderJID string `json:"sender_jid"`
	MessageID string `json:"message_id"`
	Timestamp int64  `json:"timestamp"`
}
type chatFlagParams struct {
	ChatJID string `json:"chat_jid"`
	Value   bool   `json:"value"`
	// DurationSeconds only applies to chat.mute. Zero means "until undone",
	// which is what the menu's third mute choice asks for.
	DurationSeconds int64 `json:"duration_seconds"`
}
type typingParams struct {
	ChatJID string `json:"chat_jid"`
	Typing  bool   `json:"typing"`
}
type presenceParams struct {
	ChatJID string `json:"chat_jid"`
}
type searchParams struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
	// Set when the search is scoped to one conversation, as the panel that
	// searches inside an open chat does.
	ChatJID string `json:"chat_jid"`
}
type phoneParams struct {
	Phone string `json:"phone"`
}
type saveContactParams struct {
	Phone string `json:"phone"`
	Name  string `json:"name"`
}

// Handle answers one request.
//
// Errors reach the reader as a message in the interface, so a protocol
// library's wording for its own internal state does not belong there:
// whatsmeow returns "websocket not connected" whenever the connection is down,
// which on the pairing page put a red "websocket not connected" over the QR
// code while the client was reconnecting on its own.
func (s *Service) Handle(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	result, err := s.handle(ctx, method, raw)
	return result, readable(err)
}

// readable rewrites the errors that say something about the connection rather
// than about the request.
func readable(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, whatsmeow.ErrNotConnected):
		return errors.New("not connected to WhatsApp yet - this will work once the connection is back")
	case errors.Is(err, whatsmeow.ErrIQTimedOut):
		return errors.New("WhatsApp did not answer in time - try again in a moment")
	}
	return err
}

func (s *Service) handle(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	switch method {
	case "messages.on_date":
		return s.messageOnDate(ctx, raw)
	case "rpc.discover":
		return discoveryResult(), nil
	case "status.get":
		return s.gateway.Status(), nil
	case "notifications.get":
		return s.store.NotificationSettings(ctx)
	case "notifications.present":
		return s.presentNotifications(ctx)
	case "notifications.test_sound":
		var p struct {
			Kind string `json:"kind"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		return okResult(), notify.PlaySound(ctx, p.Kind)
	case "preferences.get":
		return s.store.LocalSettings(ctx)
	case "preferences.set":
		var p struct {
			Name  string `json:"name"`
			Value *bool  `json:"value"`
		}
		if err := decode(raw, &p); err != nil || p.Value == nil {
			return nil, errors.New("name and boolean value are required")
		}
		if err := s.store.SetLocalSetting(ctx, p.Name, *p.Value); err != nil {
			return nil, err
		}
		settings, err := s.store.LocalSettings(ctx)
		if err == nil {
			s.events.Publish(events.Event{Name: "preferences.updated", Data: settings})
		}
		return settings, err
	case "notifications.set":
		var p struct {
			Name  string `json:"name"`
			Value *bool  `json:"value"`
		}
		if err := decode(raw, &p); err != nil || p.Value == nil {
			return nil, errors.New("name and boolean value are required")
		}
		if err := s.store.SetNotificationSetting(ctx, p.Name, *p.Value); err != nil {
			return nil, err
		}
		settings, err := s.store.NotificationSettings(ctx)
		if err == nil {
			s.events.Publish(events.Event{Name: "notifications.updated", Data: settings})
		}
		return settings, err
	case "update.status":
		return s.updateStatus(), nil
	case "update.check":
		// The settings page asks for this when the reader presses the button,
		// so the answer is the fresh one rather than whatever the last tick
		// found.
		s.checkForUpdate(ctx)
		return s.updateStatus(), nil
	case "update.download":
		// The download runs in the background and reports itself with
		// update.progress, update.ready and update.failed.
		return s.startUpdateDownload()
	case "bugreport.environment":
		// The desktop shows this to the reader before anything is sent, so
		// nobody files a report without seeing what travels with it.
		environment := s.bugReportEnvironment()
		return map[string]any{"fields": environment, "rendered": environment.Render(),
			"program": bugreport.Program, "endpoint": bugreport.Endpoint,
			"public_url":              bugreport.PublicReportURL,
			"authenticated_available": bugreport.AuthenticatedAvailable()}, nil
	case "bugreport.submit":
		var params struct {
			Subject string `json:"subject"`
			Body    string `json:"body"`
		}
		if err := decode(raw, &params); err != nil {
			return nil, err
		}
		subject, body, err := bugreport.Validate(params.Subject, params.Body)
		if err != nil {
			return nil, err
		}
		report := body + "\n\n" + s.bugReportEnvironment().Render()
		url, err := s.reporter.Submit(ctx, subject, report)
		if err != nil {
			return nil, err
		}
		return map[string]any{"url": url}, nil
	case "connection.connect":
		return okResult(), s.gateway.Connect(ctx)
	case "connection.disconnect":
		s.gateway.Disconnect()
		return okResult(), nil
	case "pairing.start":
		return okResult(), s.gateway.StartPairing(ctx)
	case "pairing.phone":
		var p phoneParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		p.Phone = strings.TrimSpace(p.Phone)
		if p.Phone == "" {
			return nil, errors.New("phone is required")
		}
		code, err := s.gateway.PairPhone(ctx, p.Phone)
		if err != nil {
			return nil, err
		}
		return map[string]string{"code": code}, nil
	case "account.logout":
		return okResult(), s.gateway.Logout(ctx)
	case "chats.list":
		var p chatListParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		var chats []model.Chat
		var err error
		if p.Archived {
			chats, err = s.store.ListArchivedChats(ctx, p.Limit, p.Offset, p.Query)
		} else {
			chats, err = s.store.ListChats(ctx, p.Limit, p.Offset, p.Query)
		}
		if err != nil {
			return nil, err
		}
		for i := range chats {
			m := s.resolveMessageMentions(ctx, model.Message{ChatJID: chats[i].JID,
				Kind: chats[i].LastMessageKind, Body: chats[i].LastMessagePreview})
			chats[i].LastMessagePreview = model.MentionDisplayText(m.Body, m.Mentions)
		}
		s.nameUnsavedChats(ctx, chats)
		return chats, nil
	case "chats.search":
		var p searchParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		chats, err := s.store.SearchChats(ctx, p.Query, p.Limit)
		if err != nil {
			return nil, err
		}
		s.nameUnsavedChats(ctx, chats)
		return chats, nil
	case "chats.archived_count":
		count, err := s.store.ArchivedChatCount(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]int{"count": count}, nil
	case "chats.unread_count":
		count, err := s.store.UnreadMessageCount(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]int{"count": count}, nil
	case "chat.info":
		var p messageListParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if strings.TrimSpace(p.ChatJID) == "" {
			return nil, errors.New("chat_jid is required")
		}
		info, err := s.store.ChatInfo(ctx, p.ChatJID)
		if err != nil {
			return nil, err
		}
		s.normalizeStickerMessages(ctx, info.Preview)
		named := []model.Chat{info.Chat}
		s.nameUnsavedChats(ctx, named)
		info.Chat = named[0]
		return info, nil
	case "media.shared":
		var p sharedListParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.Category == "stickers" || p.Category == "starred_stickers" {
			s.identifyStickers(ctx)
		}
		page, err := s.store.ListAllSharedMessages(ctx, p.Category, p.Offset, p.Limit)
		if err != nil {
			return nil, err
		}
		s.normalizeStickerMessages(ctx, page.Messages)
		return page, nil
	case "chat.shared":
		var p sharedListParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		page, err := s.store.ListSharedMessages(ctx, p.ChatJID, p.Category, p.Offset, p.Limit)
		if err != nil {
			return nil, err
		}
		s.normalizeStickerMessages(ctx, page.Messages)
		return page, nil
	// "chat.read" already marks messages read for receipts; this one changes
	// the conversation's own read state, which WhatsApp tracks separately.
	case "labels.list":
		labels, err := s.store.ListLabels(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"labels": labels}, nil
	case "label.create":
		var p struct {
			Name  string `json:"name"`
			Color int    `json:"color"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		label, err := s.gateway.CreateLabel(ctx, p.Name, p.Color)
		if err != nil {
			return nil, err
		}
		return label, nil
	case "chat.label":
		var p struct {
			ChatJID string `json:"chat_jid"`
			LabelID string `json:"label_id"`
			Value   bool   `json:"value"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" || p.LabelID == "" {
			return nil, errors.New("chat_jid and label_id are required")
		}
		if err := s.gateway.SetChatLabeled(ctx, p.ChatJID, p.LabelID, p.Value); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	case "chat.labels":
		var p chatFlagParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		ids, err := s.store.ChatLabelIDs(ctx, p.ChatJID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"label_ids": ids}, nil
	case "contact.block":
		var p chatFlagParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" {
			return nil, errors.New("chat_jid is required")
		}
		if err := s.gateway.SetContactBlocked(ctx, p.ChatJID, p.Value); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	case "contacts.blocked":
		blocked, err := s.gateway.BlockedContacts(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"blocked": blocked}, nil
	case "group.create":
		var p struct {
			Name         string   `json:"name"`
			Participants []string `json:"participants"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		chat, err := s.gateway.CreateGroup(ctx, p.Name, p.Participants)
		if err != nil {
			return nil, err
		}
		return chat, nil
	case "group.set_info":
		return s.handleGroupInfoEdit(ctx, raw)
	case "group.set_permission":
		return s.handleGroupPermissionEdit(ctx, raw)
	case "group.set_photo":
		return s.handleGroupPhoto(ctx, raw)
	case "poll.info", "poll.create", "poll.vote", "event.info", "group.invite_preview", "group.join_previewed", "group.invite_qr", "community.info", "community.description", "community.link", "status.audience_contacts":
		return s.handleInteractiveFeature(ctx, method, raw)
	case "group.requests.list", "group.requests.review":
		return s.handleGroupRequests(ctx, method, raw)
	case "group.info", "group.invite_link", "group.members", "group.leave":
		return s.handleGroup(ctx, method, raw)
	case "chats.mark_all_read":
		cleared, err := s.gateway.MarkAllChatsRead(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "cleared": cleared}, nil
	case "chat.delete":
		var p chatFlagParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" {
			return nil, errors.New("chat_jid is required")
		}
		if err := s.gateway.DeleteChat(ctx, p.ChatJID); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	case "chat.clear":
		var p chatFlagParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" {
			return nil, errors.New("chat_jid is required")
		}
		if err := s.gateway.ClearChat(ctx, p.ChatJID); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	case "chat.disappearing":
		var p chatFlagParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" {
			return nil, errors.New("chat_jid is required")
		}
		if err := s.gateway.SetChatDisappearing(ctx, p.ChatJID, int64(p.DurationSeconds)); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	case "channel.create":
		var p struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		return s.gateway.CreateChannel(ctx, p.Name, p.Description)
	case "channel.follow_link":
		var p struct {
			Link string `json:"link"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		return s.gateway.FollowChannelLink(ctx, p.Link)
	case "community.create":
		var p struct {
			Name string `json:"name"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		return s.gateway.CreateCommunity(ctx, p.Name)
	case "group.join_link":
		var p struct {
			Link string `json:"link"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		return s.gateway.JoinGroupLink(ctx, p.Link)
	case "channel.follow", "channel.mute":
		var p struct {
			JID   string `json:"jid"`
			Value bool   `json:"value"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.JID == "" {
			return nil, errors.New("jid is required")
		}
		var err error
		if method == "channel.follow" {
			err = s.gateway.SetChannelFollowed(ctx, p.JID, p.Value)
		} else {
			err = s.gateway.SetChannelMuted(ctx, p.JID, p.Value)
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	case "status.post":
		var p struct {
			Text       string `json:"text"`
			Path       string `json:"path"`
			Caption    string `json:"caption"`
			Background int    `json:"background"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.Path != "" {
			return s.gateway.PostMediaStatus(ctx, p.Path, p.Caption)
		}
		if p.Text == "" {
			return nil, errors.New("text or path is required")
		}
		return s.gateway.PostTextStatus(ctx, p.Text, p.Background)
	case "privacy.get":
		settings, err := s.gateway.PrivacySettings(ctx)
		if err != nil {
			return nil, err
		}
		return settings, nil
	case "contact.about":
		var p struct {
			JID string `json:"jid"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		jid := strings.TrimSpace(p.JID)
		// A person's profile only: groups, channels and lists have no About.
		if !strings.HasSuffix(jid, "@s.whatsapp.net") && !strings.HasSuffix(jid, "@lid") {
			return nil, errors.New("jid must be a person's address such as 123@lid")
		}
		reader, ok := s.gateway.(gateway.ContactAboutReader)
		if !ok {
			return nil, errors.New("profiles are unavailable with this backend")
		}
		about, err := reader.ContactAbout(ctx, jid)
		if err != nil {
			return nil, err
		}
		return map[string]string{"about": about}, nil
	case "profile.get", "status.audience":
		if err := decode(raw, &struct{}{}); err != nil {
			return nil, err
		}
		reader, ok := s.gateway.(gateway.AccountSettingsReader)
		if !ok {
			return nil, errors.New("account settings are unavailable with this backend")
		}
		if method == "profile.get" {
			return reader.OwnProfile(ctx)
		}
		return reader.StatusAudience(ctx)
	case "privacy.default_timer.set":
		var p struct {
			Seconds *int64 `json:"seconds"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.Seconds == nil {
			return nil, errors.New("seconds is required")
		}
		if *p.Seconds != 0 && *p.Seconds != 86400 && *p.Seconds != 604800 && *p.Seconds != 7776000 {
			return nil, errors.New("seconds must be 0, 86400, 604800 or 7776000")
		}
		editor, ok := s.gateway.(gateway.DefaultTimerEditor)
		if !ok {
			return nil, errors.New("default timer editing is unavailable with this backend")
		}
		if err := editor.SetDefaultDisappearingTimer(ctx, time.Duration(*p.Seconds)*time.Second); err != nil {
			return nil, err
		}
		// The library has a setter but no current-value getter. This is an
		// acknowledgement, not a cached assertion about future account state.
		return map[string]any{"ok": true, "seconds": *p.Seconds}, nil
	case "privacy.set":
		var p struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.Name == "" || p.Value == "" {
			return nil, errors.New("name and value are required")
		}
		settings, err := s.gateway.SetPrivacySetting(ctx, p.Name, p.Value)
		if err != nil {
			return nil, err
		}
		return settings, nil
	case "profile.set_name":
		var p struct {
			Name string `json:"name"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		editor, ok := s.gateway.(gateway.ProfileEditor)
		if !ok {
			return nil, errors.New("profile editing is unavailable with this backend")
		}
		return okResult(), editor.SetProfileName(ctx, p.Name)
	case "profile.set_photo":
		var p struct {
			Path   string `json:"path"`
			Remove bool   `json:"remove"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if (p.Path == "") != p.Remove {
			return nil, errors.New("provide a photo path, or remove=true without a path")
		}
		editor, ok := s.gateway.(gateway.ProfilePhotoEditor)
		if !ok {
			return nil, errors.New("profile photo editing is unavailable with this backend")
		}
		if err := editor.SetProfilePhoto(ctx, p.Path, p.Remove); err != nil {
			return nil, err
		}
		return okResult(), nil
	case "profile.set_about":
		var p struct {
			Text string `json:"text"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if err := s.gateway.SetAbout(ctx, p.Text); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	case "profile.export":
		var p struct {
			Path string `json:"path"`
			// Attachments are the difference between an archive of tens of
			// megabytes and one of several gigabytes, and a profile without
			// them still holds every message, so they are opt-in.
			IncludeMedia bool `json:"include_media"`
			// Deactivate retires this copy once the archive exists, so the
			// account cannot be opened here again. Without it, nothing but
			// memory stops the same identity running in two places.
			Deactivate bool `json:"deactivate"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if strings.TrimSpace(p.Path) == "" {
			return nil, errors.New("path is required")
		}
		if s.paths.DeviceDB == "" {
			return nil, errors.New("this daemon does not know where its profile lives")
		}
		result, err := profile.Export(ctx, s.paths, p.Path, p.IncludeMedia, p.Deactivate)
		if err != nil {
			return nil, err
		}
		if result.Deactivated && s.shutdown != nil {
			// After the answer has been written, not before: the caller still
			// needs to be told where the archive is.
			go func() {
				time.Sleep(time.Second)
				s.shutdown()
			}()
		}
		return result, nil
	case "chat.export":
		var p struct {
			ChatJID string `json:"chat_jid"`
			Path    string `json:"path"`
			// Replacing a file is the caller's decision, not a default. The
			// desktop's save dialog has already asked; a script has not.
			Replace bool `json:"replace"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" || p.Path == "" {
			return nil, errors.New("chat_jid and path are required")
		}
		written, err := s.gateway.ExportChat(ctx, p.ChatJID, p.Path, p.Replace)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "path": written}, nil
	case "chat.favorite":
		var p chatFlagParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" {
			return nil, errors.New("chat_jid is required")
		}
		if err := s.gateway.SetChatFavorite(ctx, p.ChatJID, p.Value); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	case "chat.pin", "chat.mute", "chat.archive", "chat.set_read":
		var p chatFlagParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" {
			return nil, errors.New("chat_jid is required")
		}
		var err error
		switch method {
		case "chat.pin":
			err = s.gateway.SetChatPinned(ctx, p.ChatJID, p.Value)
		case "chat.mute":
			if p.DurationSeconds < 0 {
				return nil, errors.New("duration_seconds cannot be negative")
			}
			err = s.gateway.SetChatMuted(ctx, p.ChatJID, p.Value, time.Duration(p.DurationSeconds)*time.Second)
		case "chat.archive":
			err = s.gateway.SetChatArchived(ctx, p.ChatJID, p.Value)
		default:
			err = s.gateway.SetChatRead(ctx, p.ChatJID, p.Value)
		}
		return okResult(), err
	case "statuses.list":
		return s.store.ListStatusGroups(ctx, time.Now().Add(-24*time.Hour).UnixMilli(), 200)
	case "calls.list":
		return s.store.ListCallLogs(ctx, 200)
	case "channels.list":
		channels, err := s.gateway.ListChannels(ctx)
		if err != nil {
			return nil, err
		}
		// A followed channel's posts arrive like any message, so the row can
		// show the newest one, when it came and how many are unread.
		for i := range channels {
			chat, err := s.store.GetChat(ctx, channels[i].JID)
			if err != nil {
				continue
			}
			channels[i].LastMessageAt = chat.LastMessageAt
			channels[i].LastMessagePreview = chat.LastMessagePreview
			channels[i].UnreadCount = chat.UnreadCount
		}
		return channels, nil
	case "channel.messages":
		var p struct {
			JID   string `json:"jid"`
			Count int    `json:"count"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if strings.TrimSpace(p.JID) == "" {
			return nil, errors.New("jid is required")
		}
		return s.gateway.ChannelMessages(ctx, p.JID, p.Count)
	case "channel.post":
		var p struct {
			JID  string `json:"jid"`
			Text string `json:"text"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		// A post goes only to a channel; message.send keeps refusing these
		// addresses, so nothing that sends a message can reach one by mistake.
		if !strings.HasSuffix(strings.TrimSpace(p.JID), "@newsletter") {
			return nil, errors.New("jid must be a channel address such as 123@newsletter")
		}
		if strings.TrimSpace(p.Text) == "" {
			return nil, errors.New("text is required")
		}
		msg, err := s.gateway.PostToChannel(ctx, p.JID, p.Text)
		if err != nil {
			return nil, err
		}
		if err := s.store.UpsertMessage(ctx, msg, "", false); err != nil {
			return nil, fmt.Errorf("save the post: %w", err)
		}
		s.events.Publish(events.Event{Name: "message.upsert", Data: msg})
		s.playOutgoingSound()
		return msg, nil
	case "communities.list":
		return s.gateway.ListCommunities(ctx)
	case "messages.list":
		var p messageListParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		// Opening a chat, not paging back through it: Reply privately opens
		// the writer's chat at the address the group gave them, which the
		// store may not yet know as theirs.
		if linker, ok := s.gateway.(gateway.ChatIdentityLinker); ok && p.Before == 0 && p.BeforeID == "" {
			linker.LinkChatIdentity(ctx, p.ChatJID)
		}
		page, err := s.store.ListMessagesBefore(ctx, p.ChatJID, p.Before, p.BeforeID, p.Limit)
		if err != nil {
			return nil, err
		}
		s.normalizeStickerMessages(ctx, page.Messages)
		for i := range page.Messages {
			page.Messages[i] = s.resolveMessageMentions(ctx, page.Messages[i])
		}
		if namer, ok := s.gateway.(gateway.SenderNamer); ok {
			namer.NameGroupSenders(ctx, page.Messages)
		}
		return page, nil
	case "messages.search":
		var p searchParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		return s.store.SearchMessages(ctx, p.ChatJID, p.Query, p.Limit)
	case "contacts.list":
		var p searchParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		return s.store.SearchContacts(ctx, p.Query, p.Limit)
	case "contacts.all":
		if err := decode(raw, &struct{}{}); err != nil {
			return nil, err
		}
		reader, ok := s.gateway.(gateway.AddressBookReader)
		if !ok {
			return nil, errors.New("the address book is unavailable with this backend")
		}
		return reader.AddressBook(ctx)
	case "contacts.shareable":
		var p searchParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		return s.store.ShareableContacts(ctx, p.Query)
	case "link.preview":
		var p linkPreviewParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if !s.store.LinkPreviewsAllowed(ctx) {
			return model.LinkPreview{}, nil
		}
		preview, err := linkpreview.Resolve(ctx, p.Text)
		if err != nil {
			// Missing or blocked metadata is a normal composer state, not a
			// daemon error or a toast-worthy failure.
			return model.LinkPreview{}, nil
		}
		return preview, nil
	case "link.preview.refresh":
		var p downloadParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" || p.MessageID == "" {
			return nil, errors.New("chat_jid and message_id are required")
		}
		return s.gateway.RefreshLinkPreview(ctx, p.ChatJID, p.MessageID)
	case "history.request":
		var p historyRequestParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" {
			return nil, errors.New("chat_jid is required")
		}
		if p.Limit <= 0 || p.Limit > 200 {
			p.Limit = 50
		}
		return okResult(), s.gateway.RequestHistory(ctx, p.ChatJID, p.Limit)
	case "history.refresh":
		var p historyRequestParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" {
			return nil, errors.New("chat_jid is required")
		}
		if p.Limit <= 0 || p.Limit > 200 {
			p.Limit = 50
		}
		return okResult(), s.gateway.RefreshHistory(ctx, p.ChatJID, p.Limit)
	case "message.get":
		var p downloadParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" || p.MessageID == "" {
			return nil, errors.New("chat_jid and message_id are required")
		}
		message, err := s.store.MessageDetail(ctx, p.ChatJID, p.MessageID)
		if err != nil {
			return nil, err
		}
		// normalizeStickerMessages works on the slice it is given, so the
		// answer has to come back out of that slice.
		items := []model.Message{message}
		s.normalizeStickerMessages(ctx, items)
		return items[0], nil
	case "message.download":
		var p downloadParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" || p.MessageID == "" {
			return nil, errors.New("chat_jid and message_id are required")
		}
		message, err := s.gateway.DownloadMedia(ctx, p.ChatJID, p.MessageID)
		if err != nil {
			return nil, err
		}
		items := []model.Message{message}
		s.normalizeStickerMessages(ctx, items)
		return items[0], nil
	case "message.played":
		var p playedParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" || p.MessageID == "" {
			return nil, errors.New("chat_jid and message_id are required")
		}
		if p.Timestamp <= 0 {
			p.Timestamp = time.Now().UnixMilli()
		}
		if err := s.gateway.MarkPlayed(ctx, p.ChatJID, p.SenderJID, p.MessageID, p.Timestamp); err != nil {
			return nil, err
		}
		if err := s.store.UpdateReceipt(ctx, p.ChatJID, []string{p.MessageID}, "played", p.Timestamp); err != nil {
			return nil, err
		}
		s.events.Publish(events.Event{Name: "message.receipt", Data: map[string]any{
			"chat_jid": p.ChatJID, "message_ids": []string{p.MessageID}, "status": "played", "timestamp": p.Timestamp,
		}})
		return okResult(), nil
	case "message.send":
		var p sendTextParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if err := model.ValidateSendTarget(p.ChatJID); err != nil {
			return nil, err
		}
		if strings.TrimSpace(p.Text) == "" {
			return nil, errors.New("text is required")
		}
		mentions, err := model.NormalizeMentions(p.ChatJID, p.Text, p.Mentions)
		if err != nil {
			return nil, err
		}
		if !s.store.LinkPreviewsAllowed(ctx) {
			p.LinkPreview = model.LinkPreview{}
		}
		msg, err := s.gateway.SendText(ctx, gateway.TextRequest{
			ChatJID: p.ChatJID, Text: p.Text, ReplyTo: p.ReplyTo,
			ReplyChatJID: p.ReplyChatJID, Preview: p.LinkPreview, Mentions: mentions,
		})
		if err != nil {
			return nil, err
		}
		if err := s.store.UpsertMessage(ctx, msg, "", false); err != nil {
			return nil, fmt.Errorf("save outgoing message: %w", err)
		}
		s.events.Publish(events.Event{Name: "message.upsert", Data: msg})
		s.playOutgoingSound()
		return msg, nil
	case "message.schedule":
		var p scheduleParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		return s.scheduleMessage(ctx, p)
	case "messages.scheduled":
		var p struct {
			ChatJID string `json:"chat_jid"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		return s.store.ScheduledMessages(ctx, p.ChatJID)
	case "message.unschedule":
		var p struct {
			ID string `json:"id"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if strings.TrimSpace(p.ID) == "" {
			return nil, errors.New("id is required")
		}
		if err := s.store.CancelScheduledMessage(ctx, p.ID); err != nil {
			return nil, err
		}
		s.events.Publish(events.Event{Name: "schedule.updated", Data: map[string]any{"id": p.ID}})
		return map[string]any{"cancelled": true}, nil
	case "message.send_contact":
		var p gateway.ContactCardRequest
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if err := model.ValidateSendTarget(p.ChatJID); err != nil {
			return nil, err
		}
		card, err := model.NewContactCard(p.Contact.Name, p.Contact.Phone)
		if err != nil {
			return nil, err
		}
		p.Contact = card
		sender, ok := s.gateway.(gateway.ContactCardSender)
		if !ok {
			return nil, errors.New("contact sharing is unavailable")
		}
		msg, err := sender.SendContactCard(ctx, p)
		if err != nil {
			return nil, err
		}
		if err := s.store.UpsertMessage(ctx, msg, "", false); err != nil {
			return nil, err
		}
		s.events.Publish(events.Event{Name: "message.upsert", Data: msg})
		s.playOutgoingSound()
		return msg, nil
	case "message.send_buttons":
		var p struct {
			ChatJID string               `json:"chat_jid"`
			ReplyTo string               `json:"reply_to"`
			Text    string               `json:"text"`
			Footer  string               `json:"footer"`
			Buttons []model.PromptButton `json:"buttons"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if err := model.ValidateSendTarget(p.ChatJID); err != nil {
			return nil, err
		}
		prompt, err := model.NewButtonPrompt(p.Text, p.Footer, p.Buttons)
		if err != nil {
			return nil, err
		}
		sender, ok := s.gateway.(gateway.ButtonPromptSender)
		if !ok {
			return nil, errors.New("interactive prompts are unavailable")
		}
		msg, err := sender.SendButtonPrompt(ctx, gateway.ButtonPromptRequest{ChatJID: p.ChatJID, ReplyTo: p.ReplyTo, Prompt: prompt})
		if err != nil {
			return nil, err
		}
		if err := s.store.UpsertMessage(ctx, msg, "", false); err != nil {
			return nil, err
		}
		s.events.Publish(events.Event{Name: "message.upsert", Data: msg})
		s.playOutgoingSound()
		return msg, nil
	case "message.send_list":
		var p struct {
			ChatJID  string                `json:"chat_jid"`
			ReplyTo  string                `json:"reply_to"`
			Text     string                `json:"text"`
			Footer   string                `json:"footer"`
			Button   string                `json:"button_text"`
			Sections []model.PromptSection `json:"sections"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if err := model.ValidateSendTarget(p.ChatJID); err != nil {
			return nil, err
		}
		prompt, err := model.NewListPrompt(p.Text, p.Footer, p.Button, p.Sections)
		if err != nil {
			return nil, err
		}
		sender, ok := s.gateway.(gateway.ListPromptSender)
		if !ok {
			return nil, errors.New("interactive prompts are unavailable")
		}
		msg, err := sender.SendListPrompt(ctx, gateway.ListPromptRequest{ChatJID: p.ChatJID, ReplyTo: p.ReplyTo, Prompt: prompt})
		if err != nil {
			return nil, err
		}
		if err := s.store.UpsertMessage(ctx, msg, "", false); err != nil {
			return nil, err
		}
		s.events.Publish(events.Event{Name: "message.upsert", Data: msg})
		s.playOutgoingSound()
		return msg, nil
	case "message.answer_prompt":
		var p struct {
			ChatJID   string `json:"chat_jid"`
			MessageID string `json:"message_id"`
			ChoiceID  string `json:"choice_id"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if err := model.ValidateSendTarget(p.ChatJID); err != nil {
			return nil, err
		}
		sender, ok := s.gateway.(gateway.PromptAnswerSender)
		if !ok {
			return nil, errors.New("interactive prompts are unavailable")
		}
		msg, err := sender.SendPromptAnswer(ctx, gateway.PromptAnswerRequest{
			ChatJID: p.ChatJID, MessageID: p.MessageID, ChoiceID: p.ChoiceID})
		if err != nil {
			return nil, err
		}
		if err := s.store.UpsertMessage(ctx, msg, "", false); err != nil {
			return nil, err
		}
		s.events.Publish(events.Event{Name: "message.upsert", Data: msg})
		s.playOutgoingSound()
		return msg, nil
	case "message.send_media":
		var p sendMediaParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.Path == "" {
			return nil, errors.New("path is required")
		}
		if err := model.ValidateSendTarget(p.ChatJID); err != nil {
			return nil, err
		}
		modes := 0
		for _, enabled := range []bool{p.Document, p.Voice, p.GIF, p.Sticker} {
			if enabled {
				modes++
			}
		}
		if modes > 1 {
			return nil, errors.New("document, voice, gif and sticker are mutually exclusive")
		}
		video, err := p.videoPreview()
		if err != nil {
			return nil, err
		}
		msg, err := s.gateway.SendMedia(ctx, gateway.MediaRequest{ChatJID: p.ChatJID, Path: p.Path, Caption: p.Caption, ReplyTo: p.ReplyTo, Voice: p.Voice, Document: p.Document, GIF: p.GIF, Sticker: p.Sticker, Video: video})
		if err != nil {
			return nil, err
		}
		if err := s.store.UpsertMessage(ctx, msg, "", false); err != nil {
			return nil, err
		}
		display := []model.Message{msg}
		s.normalizeStickerMessages(ctx, display)
		msg = display[0]
		s.events.Publish(events.Event{Name: "message.upsert", Data: msg})
		s.playOutgoingSound()
		return msg, nil
	case "sticker.send":
		var p struct {
			ChatJID   string `json:"chat_jid"`
			MessageID string `json:"message_id"`
			ToChatJID string `json:"to_chat_jid"`
			ReplyTo   string `json:"reply_to"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" || p.MessageID == "" {
			return nil, errors.New("chat_jid and message_id are required")
		}
		if err := model.ValidateSendTarget(p.ToChatJID); err != nil {
			return nil, err
		}
		sender, ok := s.gateway.(gateway.StickerSender)
		if !ok {
			return nil, errors.New("sticker sending is unavailable")
		}
		msg, err := sender.SendStoredSticker(ctx, p.ChatJID, p.MessageID, p.ToChatJID, p.ReplyTo)
		if err != nil {
			return nil, err
		}
		if err := s.store.UpsertMessage(ctx, msg, "", false); err != nil {
			return nil, err
		}
		display := []model.Message{msg}
		s.normalizeStickerMessages(ctx, display)
		msg = display[0]
		s.events.Publish(events.Event{Name: "message.upsert", Data: msg})
		s.playOutgoingSound()
		return msg, nil
	case "message.react":
		var p reactionParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" || p.MessageID == "" {
			return nil, errors.New("chat_jid and message_id are required")
		}
		if err := s.refuseTimerNotice(ctx, p.ChatJID, p.MessageID); err != nil {
			return nil, err
		}
		return okResult(), s.gateway.SendReaction(ctx, p.ChatJID, p.MessageID, p.SenderJID, p.Emoji)
	case "message.pin":
		var p messagePinParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" || p.MessageID == "" {
			return nil, errors.New("chat_jid and message_id are required")
		}
		if err := s.refuseTimerNotice(ctx, p.ChatJID, p.MessageID); err != nil {
			return nil, err
		}
		duration := time.Duration(p.DurationSeconds) * time.Second
		if duration != 24*time.Hour && duration != 7*24*time.Hour && duration != 30*24*time.Hour {
			return nil, errors.New("duration_seconds must be 86400, 604800, or 2592000")
		}
		return okResult(), s.gateway.PinMessage(ctx, p.ChatJID, p.MessageID, p.SenderJID, duration)
	case "message.unpin":
		var p messagePinParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" || p.MessageID == "" {
			return nil, errors.New("chat_jid and message_id are required")
		}
		if err := s.refuseTimerNotice(ctx, p.ChatJID, p.MessageID); err != nil {
			return nil, err
		}
		return okResult(), s.gateway.UnpinMessage(ctx, p.ChatJID, p.MessageID, p.SenderJID)
	case "message.star":
		var p messageStarParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" || p.MessageID == "" {
			return nil, errors.New("chat_jid and message_id are required")
		}
		// The gateway emits message.starred itself, and every gateway event is
		// forwarded to the broker, so publishing here would deliver it twice.
		if err := s.gateway.SetMessageStarred(ctx, p.ChatJID, p.MessageID, p.SenderJID, p.FromMe, p.Starred); err != nil {
			return nil, err
		}
		return okResult(), nil
	case "messages.starred":
		var p starredListParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		items, err := s.store.ListStarredMessagesInChat(ctx, p.ChatJID, p.Limit)
		if err != nil {
			return nil, err
		}
		// Starred names a group's writer as the chat does: saved name first.
		if namer, ok := s.gateway.(gateway.SenderNamer); ok {
			namer.NameGroupSenders(ctx, items)
		}
		return map[string]any{"items": items}, nil
	case "message.forward":
		var p messageForwardParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" || p.MessageID == "" {
			return nil, errors.New("chat_jid and message_id are required")
		}
		if err := s.refuseTimerNotice(ctx, p.ChatJID, p.MessageID); err != nil {
			return nil, err
		}
		if err := model.ValidateSendTarget(p.ToChatJID); err != nil {
			return nil, err
		}
		sent, err := s.gateway.ForwardMessage(ctx, p.ChatJID, p.MessageID, p.ToChatJID)
		if err != nil {
			return nil, err
		}
		if err := s.store.UpsertMessage(ctx, sent, "", false); err != nil {
			return nil, err
		}
		display := []model.Message{sent}
		s.normalizeStickerMessages(ctx, display)
		sent = display[0]
		s.events.Publish(events.Event{Name: "message.upsert", Data: sent})
		s.playOutgoingSound()
		return sent, nil
	case "message.edit":
		var p editParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" || p.MessageID == "" || strings.TrimSpace(p.Text) == "" {
			return nil, errors.New("chat_jid, message_id, and text are required")
		}
		if err := s.refuseTimerNotice(ctx, p.ChatJID, p.MessageID); err != nil {
			return nil, err
		}
		if err := s.gateway.EditText(ctx, p.ChatJID, p.MessageID, p.Text); err != nil {
			return nil, err
		}
		if err := s.store.EditMessage(ctx, p.ChatJID, p.MessageID, p.Text); err != nil {
			return nil, err
		}
		s.events.Publish(events.Event{Name: "message.edited", Data: map[string]any{"chat_jid": p.ChatJID, "message_id": p.MessageID, "body": p.Text}})
		return okResult(), nil
	case "message.delete":
		var p editParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" || p.MessageID == "" {
			return nil, errors.New("chat_jid and message_id are required")
		}
		if err := s.refuseTimerNotice(ctx, p.ChatJID, p.MessageID); err != nil {
			return nil, err
		}
		if err := s.gateway.DeleteMessage(ctx, p.ChatJID, p.MessageID, p.SenderJID); err != nil {
			return nil, err
		}
		if err := s.store.MarkRevoked(ctx, p.ChatJID, p.MessageID); err != nil {
			return nil, err
		}
		s.events.Publish(events.Event{Name: "message.revoked", Data: map[string]string{"chat_jid": p.ChatJID, "message_id": p.MessageID}})
		return okResult(), nil
	case "message.delete_for_me":
		var p struct {
			ChatJID   string `json:"chat_jid"`
			MessageID string `json:"message_id"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if strings.TrimSpace(p.ChatJID) == "" || strings.TrimSpace(p.MessageID) == "" {
			return nil, errors.New("chat_jid and message_id are required")
		}
		deleter, ok := s.gateway.(gateway.MessageForMeDeleter)
		if !ok {
			return nil, errors.New("delete for me is not available")
		}
		// The gateway emits message.deleted itself, as it does for a delete
		// made on the phone.
		if err := deleter.DeleteMessageForMe(ctx, p.ChatJID, p.MessageID); err != nil {
			return nil, err
		}
		return okResult(), nil
	case "contact.resolve":
		var p phoneParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		p.Phone = strings.TrimSpace(p.Phone)
		if p.Phone == "" {
			return nil, errors.New("phone is required")
		}
		chat, err := s.gateway.ResolvePhone(ctx, p.Phone)
		if err != nil {
			return nil, err
		}
		if err := s.store.UpsertChat(ctx, chat); err != nil {
			return nil, err
		}
		return chat, nil
	case "contact.save":
		var p saveContactParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		p.Phone = strings.TrimSpace(p.Phone)
		p.Name = strings.TrimSpace(p.Name)
		if p.Phone == "" || p.Name == "" {
			return nil, errors.New("phone and name are required")
		}
		chat, err := s.gateway.ResolvePhone(ctx, p.Phone)
		if err != nil {
			return nil, err
		}
		chat.Title = p.Name
		if err := s.store.UpsertChat(ctx, chat); err != nil {
			return nil, err
		}
		if err := s.store.SetLocalChatTitle(ctx, chat.JID, p.Name); err != nil {
			return nil, err
		}
		s.events.Publish(events.Event{Name: "chat.updated", Data: map[string]string{"jid": chat.JID, "title": p.Name}})
		return chat, nil
	case "message.revisions":
		var p struct {
			ChatJID   string `json:"chat_jid"`
			MessageID string `json:"message_id"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if strings.TrimSpace(p.ChatJID) == "" || strings.TrimSpace(p.MessageID) == "" {
			return nil, errors.New("chat_jid and message_id are required")
		}
		revisions, err := s.store.ListMessageRevisions(ctx, p.ChatJID, p.MessageID)
		if err != nil {
			return nil, err
		}
		return revisions, nil
	case "message.receipts":
		var p struct {
			ChatJID   string `json:"chat_jid"`
			MessageID string `json:"message_id"`
		}
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if strings.TrimSpace(p.ChatJID) == "" || strings.TrimSpace(p.MessageID) == "" {
			return nil, errors.New("chat_jid and message_id are required")
		}
		return s.store.MessageReceipts(ctx, p.ChatJID, p.MessageID)
	case "chat.avatar":
		var p messageListParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" {
			return nil, errors.New("chat_jid is required")
		}
		var path string
		var err error
		if p.Refresh {
			path, err = s.gateway.RefreshAvatar(ctx, p.ChatJID)
		} else {
			path, err = s.gateway.FetchAvatar(ctx, p.ChatJID)
		}
		if err != nil {
			return nil, err
		}
		if path != "" {
			if err := s.store.UpdateChatAvatar(ctx, p.ChatJID, path); err != nil {
				return nil, err
			}
			s.events.Publish(events.Event{Name: "chat.updated", Data: map[string]string{"jid": p.ChatJID, "avatar_path": path}})
		}
		return map[string]string{"path": path}, nil
	case "chat.read":
		var p readParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" {
			return nil, errors.New("chat_jid is required")
		}
		// A timer notice is this app's own note: no receipt names it.
		ids := make([]string, 0, len(p.MessageIDs))
		for _, id := range p.MessageIDs {
			if s.refuseTimerNotice(ctx, p.ChatJID, id) == nil {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			if err := s.gateway.MarkRead(ctx, p.ChatJID, p.SenderJID, ids, p.Timestamp); err != nil {
				return nil, err
			}
		}
		if err := s.store.MarkChatRead(ctx, p.ChatJID); err != nil {
			return nil, err
		}
		s.events.Publish(events.Event{Name: "chat.updated", Data: map[string]any{"jid": p.ChatJID, "unread_count": 0}})
		return okResult(), nil
	case "chat.typing":
		var p typingParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		return okResult(), s.gateway.SetTyping(ctx, p.ChatJID, p.Typing)
	case "contact.presence.subscribe":
		var p presenceParams
		if err := decode(raw, &p); err != nil {
			return nil, err
		}
		if p.ChatJID == "" {
			return nil, errors.New("chat_jid is required")
		}
		return okResult(), s.gateway.SubscribePresence(ctx, p.ChatJID)
	default:
		return nil, fmt.Errorf("unknown method %q", method)
	}
}

func decode(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		raw = []byte(`{}`)
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}
func okResult() map[string]bool { return map[string]bool{"ok": true} }

var _ = model.Message{}

// nameUnsavedChats asks the gateway which direct chats WhatsApp titles by
// number; see model.Chat.UnsavedNumber.
func (s *Service) nameUnsavedChats(ctx context.Context, chats []model.Chat) {
	if namer, ok := s.gateway.(gateway.ChatNamer); ok {
		namer.NameUnsavedChats(ctx, chats)
	}
}
