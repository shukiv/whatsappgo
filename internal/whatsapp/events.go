package whatsapp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	waEvents "go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/shukiv/whatsappgo/internal/gateway"
	"github.com/shukiv/whatsappgo/internal/mediaformat"
	"github.com/shukiv/whatsappgo/internal/mediastore"
	"github.com/shukiv/whatsappgo/internal/model"
	"github.com/shukiv/whatsappgo/internal/notify"
	localstore "github.com/shukiv/whatsappgo/internal/store"
)

func (c *Client) handleEvent(raw any) {
	switch evt := raw.(type) {
	case *waEvents.Connected:
		c.setStatus(func(s *model.ConnectionStatus) {
			s.State = "connected"
			s.Connected = true
			s.LoggedIn = c.wa.Store.ID != nil
			s.LastError = ""
			if c.wa.Store.ID != nil {
				s.UserJID = c.wa.Store.ID.String()
				s.UserName = c.wa.Store.PushName
			}
		})
		// Extracting previews only reads local data, so it runs on its own
		// rather than queueing behind directory and app-state synchronisation,
		// which wait on the network and can take minutes.
		go c.backfillThumbnails()
		go c.backfillLinkPreviews()
		// Every connection, not only the one that starts a sweep: a
		// reconnect while a sweep runs used to leave this device offline to
		// WhatsApp, and the last seen shown here stopped changing.
		go c.renewPresence(context.Background())
		// Reconnecting is routine on a flaky network, and a sweep can run for
		// hours. Without this guard a second sweep races the first: its page
		// requests are suppressed as duplicates, it waits for answers that
		// were never requested on its behalf, and it concludes conversations
		// are exhausted, marking them finished for good.
		if !c.beginConnectSweep() {
			return
		}
		go func() {
			defer c.endConnectSweep()
			c.syncDirectory()
			if err := c.store.RecalculateUnreadCounts(context.Background()); err == nil {
				c.emit(gateway.Event{Name: "chat.updated"})
			}
			c.backfillCallLogs()
			c.backfillChatSettings()
			c.backfillLabelTypes()
			c.catchUpAppState()
			go c.backfillReactions()
			// Older messages and their attachments are collected side by
			// side. Queueing the files behind the whole history would leave
			// pictures missing for hours; both streams are slow enough on
			// their own that running them together is still gentle.
			ctx := c.baseCtx
			if ctx == nil {
				ctx = context.Background()
			}
			go c.collectMedia(ctx)
			c.collectHistory(ctx)
		}()
	case *waEvents.Disconnected:
		c.setStatus(func(s *model.ConnectionStatus) { s.State = "disconnected"; s.Connected = false })
	case *waEvents.ClientOutdated:
		go c.handleClientOutdated()
	case *waEvents.LoggedOut:
		// WhatsApp gives a reason code and nothing more. A device removed
		// from the phone arrives as a plain 401 whatever the cause.
		account := c.Status()
		reason := "WhatsApp logged this device out (" + evt.Reason.String() + ")"
		c.recordAccount("logged out by WhatsApp: account=%s reason=%s on_connect=%v", account.UserJID, evt.Reason, evt.OnConnect)
		c.setStatus(func(s *model.ConnectionStatus) {
			s.State = "logged_out"
			s.Connected = false
			s.LoggedIn = false
			s.UserJID = ""
			s.LastError = reason
		})
		// Said aloud, because otherwise nobody learns of it until they next
		// open this profile and find its link page.
		c.deliverAlert("", "WhatsApp logged out "+accountName(account), reason+". Open WhatsAppGo to link it again.", false)
	case *waEvents.PairSuccess:
		c.recordAccount("linked: account=%s", evt.ID)
		c.setStatus(func(s *model.ConnectionStatus) {
			s.State = "paired"
			s.LoggedIn = true
			s.UserJID = evt.ID.String()
			s.LastError = ""
		})
	case *waEvents.Message:
		c.handleMessage(evt)
	case *waEvents.UndecryptableMessage:
		// This is intentional unavailability, not a decryption failure to
		// retry. Retain the timeline entry without requesting its contents.
		if evt.IsUnavailable && evt.UnavailableType == waEvents.UnavailableTypeViewOnce {
			c.handleMessage(&waEvents.Message{Info: evt.Info, IsViewOnce: true})
			return
		}
		// Every other one leaves a hole. The library asks for the message
		// again, and until that answer arrives it is simply missing, with
		// nothing in the conversation to show that anything was lost. A
		// correction made on another device disappears exactly this quietly,
		// so record it rather than let it pass without a trace.
		log.Printf("could not read message %s in %s from %s: unavailable=%v type=%q mode=%q",
			evt.Info.ID, evt.Info.Chat, evt.Info.Sender, evt.IsUnavailable, evt.UnavailableType, evt.DecryptFailMode)
	case *waEvents.CallOffer:
		c.notifyCall(evt.BasicCallMeta)
	case *waEvents.CallOfferNotice:
		c.notifyCall(evt.BasicCallMeta)
	case *waEvents.IdentityChange:
		c.notifyIdentityChange(evt)
	case *waEvents.UserAbout:
		if c.isOwnIdentity(evt.JID) {
			c.emit(gateway.Event{Name: "profile.changed", Data: map[string]any{"about": evt.Status}})
		}
	case *waEvents.PushNameSetting:
		if evt.Action != nil {
			c.setStatus(func(s *model.ConnectionStatus) { s.UserName = evt.Action.GetName() })
		}
	case *waEvents.PrivacySettings:
		c.emit(gateway.Event{Name: "privacy.changed", Data: map[string]any{"settings": privacyModel(evt.NewSettings)}})
	case *waEvents.Receipt:
		c.handleReceipt(evt)
	case *waEvents.MediaRetry:
		c.handleMediaRetry(evt)
	case *waEvents.ChatPresence:
		if data := c.chatPresenceData(evt); data != nil {
			c.emit(gateway.Event{Name: "chat.presence", Data: data})
		}
	case *waEvents.Presence:
		jid := evt.From.String()
		if c.store != nil {
			jid = c.store.CanonicalChatJID(context.Background(), jid)
		}
		lastSeen := int64(0)
		if !evt.LastSeen.IsZero() {
			lastSeen = evt.LastSeen.UnixMilli()
		}
		if lastSeen > 0 && c.store != nil {
			_ = c.store.UpdateChatLastSeen(context.Background(), jid, lastSeen)
		}
		c.emit(gateway.Event{Name: "contact.presence", Data: map[string]any{"jid": jid, "unavailable": evt.Unavailable, "last_seen": lastSeen}})
	case *waEvents.HistorySync:
		go c.handleHistorySync(evt)
	case *waEvents.AppState:
		c.handleAppState(evt)
	case *waEvents.LabelEdit:
		c.handleLabelEdit(evt)
	case *waEvents.LabelAssociationChat:
		c.handleLabelAssociationChat(evt)
	case *waEvents.AppStateSyncComplete:
		c.handleAppStateSyncComplete(evt)
	case *waEvents.Contact:
		// A full sync ends in AppStateSyncComplete, which syncs them all.
		if !evt.FromFullSync && c.wa != nil {
			ctx := context.Background()
			if info, err := c.wa.Store.Contacts.GetContact(ctx, evt.JID); err == nil {
				c.syncContact(ctx, evt.JID.ToNonAD(), info)
				c.emit(gateway.Event{Name: "chat.updated", Data: map[string]any{"jid": evt.JID.String()}})
			}
		}
	case *waEvents.Pin:
		if evt.Action != nil {
			_ = c.store.UpdateChatPinnedAt(context.Background(), evt.JID.String(), evt.Action.GetPinned(), evt.Timestamp.UnixMilli())
			c.emit(gateway.Event{Name: "chat.updated", Data: map[string]any{"jid": evt.JID.String(), "pinned": evt.Action.GetPinned()}})
		}
	case *waEvents.Star:
		if evt.Action != nil {
			// A star set on the phone or another linked device only reaches us
			// as this app-state event, so without it the flag would be
			// write-only from this client's side.
			_ = c.store.SetMessageStarred(context.Background(), evt.ChatJID.String(), evt.MessageID, evt.Action.GetStarred())
			c.emit(gateway.Event{Name: "message.starred", Data: map[string]any{
				"chat_jid": evt.ChatJID.String(), "message_id": evt.MessageID, "starred": evt.Action.GetStarred(),
			}})
		}
	case *waEvents.DeleteForMe:
		// "Delete for me" on the phone or another linked device reaches us
		// only as this app-state event; the message stayed here otherwise.
		if err := c.store.DeleteMessageForMe(context.Background(), evt.ChatJID.String(), evt.MessageID); err == nil {
			c.emit(gateway.Event{Name: "message.deleted", Data: map[string]any{
				"chat_jid": evt.ChatJID.String(), "message_id": evt.MessageID,
			}})
		}
	case *waEvents.MarkChatAsRead:
		if evt.Action != nil {
			// A full app-state snapshot contains the last explicit
			// mark-read/mark-unread action for a chat, even when the chat was
			// subsequently read normally. Replaying those old actions as current
			// state resurrects unread badges. Current cross-device changes arrive
			// as live app-state events or receipts (including offline replay).
			if evt.FromFullSync {
				return
			}
			if evt.Action.GetRead() {
				// Read through the last message the other device had, not up
				// to now: what arrived since is still unread. The range is in
				// seconds; 0 (no range) means now.
				through := evt.Action.GetMessageRange().GetLastMessageTimestamp()
				if through > 0 {
					through = (through+1)*1000 - 1
				}
				_ = c.store.MarkChatReadThrough(context.Background(), evt.JID.String(), through)
			} else {
				_ = c.store.MarkChatUnread(context.Background(), evt.JID.String())
			}
			c.emit(gateway.Event{Name: "chat.updated", Data: map[string]any{"jid": evt.JID.String(), "read": evt.Action.GetRead()}})
		}
	case *waEvents.Mute:
		if evt.Action != nil {
			// "Not muted" wins over any end time beside it: this app's own
			// unmutes carried one, and the chat stayed muted until then.
			var until int64
			if evt.Action.GetMuted() {
				until = normalizeMuteTime(uint64(evt.Action.GetMuteEndTimestamp()))
			}
			_ = c.store.UpdateChatMuted(context.Background(), evt.JID.String(), until)
			c.emit(gateway.Event{Name: "chat.updated", Data: map[string]string{"jid": evt.JID.String()}})
		}
	case *waEvents.Archive:
		if evt.Action != nil {
			_ = c.store.UpdateChatArchived(context.Background(), evt.JID.String(), evt.Action.GetArchived())
			c.emit(gateway.Event{Name: "chat.updated", Data: map[string]string{"jid": evt.JID.String()}})
		}
	case *waEvents.JoinedGroup:
		_ = c.store.UpsertChat(context.Background(), model.Chat{JID: evt.JID.String(), Title: evt.Name, IsGroup: true})
		c.emit(gateway.Event{Name: "chat.updated", Data: map[string]string{"jid": evt.JID.String(), "title": evt.Name}})
	case *waEvents.GroupInfo:
		c.emit(gateway.Event{Name: "group.updated", Data: map[string]string{"jid": evt.JID.String()}})
		if evt.Ephemeral != nil {
			seconds := int64(0)
			if evt.Ephemeral.IsEphemeral {
				seconds = int64(evt.Ephemeral.DisappearingTimer)
			}
			if c.adoptTimer(context.Background(), evt.JID, seconds, evt.Timestamp.Unix(), evt.Timestamp) {
				notice := model.Message{ID: timerNoticeID(evt.Timestamp, seconds), ChatJID: evt.JID.String(), Timestamp: evt.Timestamp.UnixMilli()}
				if evt.Sender != nil {
					notice.SenderJID = evt.Sender.ToNonAD().String()
					notice.FromMe = c.isOwnIdentity(*evt.Sender)
				}
				c.recordTimerNotice(context.Background(), notice, seconds)
			}
		}
		if evt.Name != nil {
			_ = c.store.UpdateChatTitle(context.Background(), evt.JID.String(), evt.Name.Name)
			c.emit(gateway.Event{Name: "chat.updated", Data: map[string]string{"jid": evt.JID.String(), "title": evt.Name.Name}})
		}
	}
}

// Live media downloads run a few at a time, each bounded, so a backlog
// delivered on reconnect cannot start hundreds of transfers at once.
const liveMediaTimeout = 5 * time.Minute

var liveMediaSlots = make(chan struct{}, 4)

const callLogBackfillMetadataKey = "call_logs_app_state_backfill_v1"
const labelTypesBackfillMetadataKey = "label_types_app_state_backfill_v1"
const reactionBackfillMetadataKey = "reactions_history_backfill_v1"

// reactionBackfillChats is how many conversations are asked for their recent
// page again, and reactionBackfillPause is the gap between those requests.
// Enough to cover the conversations anybody is reading, gentle enough that a
// linked device does not look like it is scraping its own history.
const reactionBackfillChats = 25
const reactionBackfillPause = 3 * time.Second

// Replay once after adding durable pin/unpin action ordering. Older installs
// may have overwritten pins with history even though their v6 sync completed.
const chatSettingsBackfillMetadataKey = "chat_settings_app_state_backfill_v7"

// Call history lives in the regular app-state collection and chat settings in
// the low-priority one. A full sync is required once for installations that
// linked before either was imported, because reconnecting only fetches
// mutations newer than the cached collection version.
// catchUpAppState asks for everything the account changed elsewhere while this
// device was not listening, and repairs a collection that has stopped applying.
//
// whatsmeow fetches a collection when the server sends a notification saying it
// changed, which it can only do while this device is connected. A call taken, a
// conversation pinned or a contact blocked with the app closed is never
// collected afterwards: the notification went to nobody. Worse, when patches
// stop verifying the failure is written to a log and the stored version stays
// where it was, so every later notification fails in the same place and the
// collection is frozen for good - which is how a call list stops at a date
// months ago while every other part of the app keeps working.
func (c *Client) catchUpAppState() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	fetch := c.fetchAppState
	if fetch == nil {
		fetch = c.wa.FetchAppState
	}
	for _, name := range appstate.AllPatchNames {
		// The phone has been asked for this one and has not answered yet.
		// Fetching it again only repeats the failure that asked.
		if c.awaitingAppStateRecovery(ctx, name) {
			continue
		}
		err := fetch(ctx, name, false, false)
		if err == nil {
			continue
		}
		if !isAppStateHashMismatch(err) {
			// A collection that could not be reached is not a drifted one.
			// The next connection asks again.
			continue
		}
		if err := fetch(ctx, name, true, false); err != nil {
			if isAppStateHashMismatch(err) {
				// A fresh copy that still does not add up leaves only the
				// phone, which is asked at most once a day.
				c.recoverAppState(ctx, name, "account settings")
			}
			continue
		}
	}
	// Whatever arrived came as mutations the handlers have already stored; the
	// window is told to read them.
	c.emit(gateway.Event{Name: "calls.synced"})
	c.emit(gateway.Event{Name: "chat.updated"})
}

func (c *Client) backfillCallLogs() {
	c.backfillAppState(appstate.WAPatchRegular, callLogBackfillMetadataKey, "sync call history", "calls.synced")
}

func (c *Client) backfillChatSettings() {
	c.backfillAppState(appstate.WAPatchRegularLow, chatSettingsBackfillMetadataKey, "sync chat settings", "chat.updated")
}

// backfillLabelTypes fetches the lists again, once, where some were stored
// before their kind was kept. Until then WhatsApp's built-in Unread, Favorites
// and Groups lists showed up a second time next to the default filters.
func (c *Client) backfillLabelTypes() {
	if untyped, err := c.store.HasUntypedLabels(context.Background()); err != nil || !untyped {
		return
	}
	c.backfillAppState(appstate.WAPatchRegular, labelTypesBackfillMetadataKey, "sync chat lists", "labels.updated")
}

func (c *Client) backfillAppState(name appstate.WAPatchName, metadataKey, label, doneEvent string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, done, err := c.store.Metadata(ctx, metadataKey); err != nil || done {
		return
	}
	// A full sync deletes the cached collection and applies every mutation the
	// server sends on the way through, so a collection that fails to verify
	// halfway leaves the settings it did apply behind - pins have gone missing
	// this way. Once the phone has been asked for a clean copy, wait for its
	// answer instead of tearing the collection down again on every connection.
	if c.awaitingAppStateRecovery(ctx, name) {
		return
	}
	fetch := c.fetchAppState
	if fetch == nil {
		fetch = c.wa.FetchAppState
	}
	if err := fetch(ctx, name, true, false); err != nil {
		if shouldDeferAppStateBackfill(err) {
			return
		}
		if isAppStateHashMismatch(err) {
			// The collection the server sent does not add up to the hash it
			// signed, and asking again produces the same bytes. Only the phone
			// can settle it, so ask it for a plain copy and say nothing: this
			// sync is one nobody asked for, and a banner about a hash across
			// somebody's conversation helps no one.
			c.recoverAppState(ctx, name, label)
			return
		}
		c.emit(gateway.Event{Name: "daemon.error", Data: map[string]string{"message": label + ": " + err.Error()}})
		return
	}
	if err := c.store.SetMetadata(ctx, metadataKey, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return
	}
	c.emit(gateway.Event{Name: doneEvent})
}

// isAppStateConflict reports the one failure a second attempt can settle: the
// server refused the change because this device's copy of the collection is
// behind, and the catch-up patches it sent back do not add up to the hash it
// signed. whatsmeow has already retried once by then, so the copy has to be
// replaced before there is any point in trying again.
func isAppStateConflict(err error) bool {
	if !errors.Is(err, whatsmeow.ErrAppStateUpdate) {
		return false
	}
	return isAppStateHashMismatch(err) || strings.Contains(err.Error(), `code="409"`)
}

// sendAppStatePatch sends one change that belongs to the account rather than to
// this device - a pin, a mute, an archive, a label, the push name.
//
// These used to fail in front of the reader with a hash out of whatsmeow, which
// says nothing about what to do and nothing about whether the conversation is
// pinned now. A drifted copy is repairable: ask for the collection again and
// send the change once more. Only a fresh copy that still does not verify needs
// the phone, and that is the only case the reader hears about.
func (c *Client) sendAppStatePatch(ctx context.Context, patch appstate.PatchInfo) error {
	send := c.sendAppState
	if send == nil {
		send = c.wa.SendAppState
	}
	err := send(ctx, patch)
	if err == nil || !isAppStateConflict(err) {
		return err
	}
	fetch := c.fetchAppState
	if fetch == nil {
		fetch = c.wa.FetchAppState
	}
	if fetchErr := fetch(ctx, patch.Type, true, false); fetchErr != nil {
		if isAppStateHashMismatch(fetchErr) {
			c.recoverAppState(ctx, patch.Type, "settings change")
			return fmt.Errorf("this device's copy of the account settings had drifted and could not be " +
				"rebuilt here, so your phone was asked for a fresh one; try again in a moment")
		}
		return err
	}
	return send(ctx, patch)
}

// appStateRecoveryMetadataKey remembers when the phone was last asked for a
// collection, so a mismatch that the phone cannot fix does not send it a
// request on every connection.
func appStateRecoveryMetadataKey(name appstate.WAPatchName) string {
	return "app_state_recovery_" + string(name)
}

const appStateRecoveryInterval = 24 * time.Hour

// awaitingAppStateRecovery reports whether the phone has been asked for this
// collection recently enough that its answer is still worth waiting for.
func (c *Client) awaitingAppStateRecovery(ctx context.Context, name appstate.WAPatchName) bool {
	value, _, err := c.store.Metadata(ctx, appStateRecoveryMetadataKey(name))
	if err != nil || value == "" {
		return false
	}
	asked, parseErr := time.Parse(time.RFC3339, value)
	return parseErr == nil && time.Since(asked) < appStateRecoveryInterval
}

// recoverAppState asks the phone for an unencrypted copy of one app-state
// collection. The reply arrives as a peer message that whatsmeow applies on its
// own; it finishes as an AppStateSyncComplete, which is where the backfill is
// marked done.
func (c *Client) recoverAppState(ctx context.Context, name appstate.WAPatchName, label string) {
	if c.awaitingAppStateRecovery(ctx, name) {
		return
	}
	key := appStateRecoveryMetadataKey(name)
	send := c.sendPeerMessage
	if send == nil {
		send = c.wa.SendPeerMessage
	}
	if _, err := send(ctx, whatsmeow.BuildAppStateRecoveryRequest(name)); err != nil {
		log.Printf("%s: could not ask the phone for %s: %v", label, name, err)
		return
	}
	log.Printf("%s: %s did not verify; asked the phone for a fresh copy", label, name)
	_ = c.store.SetMetadata(ctx, key, time.Now().UTC().Format(time.RFC3339))
}

// backfillReactions asks the busiest conversations for their recent page once.
//
// Reactions arrive with history rather than as events, and they were dropped
// before this version, so the messages already stored carry none. Nothing that
// arrives later mentions them: without asking again, a conversation everybody
// reacted to would look untouched for as long as it is kept.
func (c *Client) backfillReactions() {
	ctx := c.baseCtx
	if ctx == nil {
		ctx = context.Background()
	}
	c.backfillReactionsWith(ctx, c.RefreshHistory, reactionBackfillChats, reactionBackfillPause)
}

func (c *Client) backfillReactionsWith(ctx context.Context,
	refresh func(context.Context, string, int) error, chats int, pause time.Duration) {
	if !c.reactionBackfilling.CompareAndSwap(false, true) {
		return
	}
	defer c.reactionBackfilling.Store(false)
	if _, done, err := c.store.Metadata(ctx, reactionBackfillMetadataKey); err != nil || done {
		return
	}
	conversations, err := c.store.ListChats(ctx, chats, 0, "")
	if err != nil {
		return
	}
	for _, chat := range conversations {
		// A conversation with nothing stored has no message to anchor a page
		// request to. The rest still get theirs.
		if err := refresh(ctx, chat.JID, 50); err != nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
	_ = c.store.SetMetadata(ctx, reactionBackfillMetadataKey, time.Now().UTC().Format(time.RFC3339))
}

func shouldDeferAppStateBackfill(err error) bool {
	return errors.Is(err, appstate.ErrKeyNotFound)
}

// isAppStateHashMismatch reports the one failure a retry cannot help with: the
// mutations decoded, but the running hash does not match the one the server
// signed, so the collection has to come from the phone instead.
func isAppStateHashMismatch(err error) bool {
	return errors.Is(err, appstate.ErrMismatchingLTHash)
}

func (c *Client) handleAppStateSyncComplete(evt *waEvents.AppStateSyncComplete) {
	if evt == nil {
		return
	}
	ctx := context.Background()
	switch evt.Name {
	case appstate.WAPatchCriticalUnblockLow:
		// The address book. On a new link it arrives after the directory
		// sync that ran at connect, so that sync named nobody.
		go c.syncDirectory()
	case appstate.WAPatchRegular:
		_ = c.store.SetMetadata(ctx, callLogBackfillMetadataKey, time.Now().UTC().Format(time.RFC3339))
		c.emit(gateway.Event{Name: "calls.synced"})
	case appstate.WAPatchRegularLow:
		_ = c.store.SetMetadata(ctx, chatSettingsBackfillMetadataKey, time.Now().UTC().Format(time.RFC3339))
		c.emit(gateway.Event{Name: "chat.updated"})
	}
}

func (c *Client) handleAppState(evt *waEvents.AppState) {
	if evt == nil || len(evt.Index) == 0 {
		return
	}
	switch evt.Index[0] {
	case appstate.IndexCallLog:
		record := evt.GetCallLogAction().GetCallLogRecord()
		call, ok := callLogFromRecord(record)
		if !ok {
			return
		}
		if err := c.store.UpsertCallLog(context.Background(), call); err != nil {
			c.emit(gateway.Event{Name: "daemon.error", Data: map[string]string{"message": "save call history: " + err.Error()}})
			return
		}
		c.emit(gateway.Event{Name: "call.upsert", Data: call})
	case appstate.IndexFavorites:
		action := evt.GetFavoritesAction()
		if action == nil {
			return
		}
		favorites := make([]string, 0, len(action.GetFavorites()))
		for _, favorite := range action.GetFavorites() {
			if jid := strings.TrimSpace(favorite.GetID()); jid != "" {
				favorites = append(favorites, jid)
			}
		}
		if err := c.store.UpdateChatFavorites(context.Background(), favorites); err != nil {
			c.emit(gateway.Event{Name: "daemon.error", Data: map[string]string{"message": "save favorite chats: " + err.Error()}})
			return
		}
		c.emit(gateway.Event{Name: "chat.updated"})
	}
}

// handleLabelEdit saves a chat list made, changed or deleted on any device.
func (c *Client) handleLabelEdit(evt *waEvents.LabelEdit) {
	action := evt.Action
	if action == nil || evt.LabelID == "" {
		return
	}
	label := model.Label{
		ID: evt.LabelID, Name: action.GetName(), Color: int(action.GetColor()),
		ListType: int(action.GetType()), Inactive: action.IsActive != nil && !action.GetIsActive(),
	}
	if err := c.store.UpsertLabel(context.Background(), label, action.GetDeleted()); err != nil {
		c.emit(gateway.Event{Name: "daemon.error", Data: map[string]string{"message": "save chat list: " + err.Error()}})
		return
	}
	c.emit(gateway.Event{Name: "labels.updated"})
}

// handleLabelAssociationChat saves a chat put in or taken out of a list.
func (c *Client) handleLabelAssociationChat(evt *waEvents.LabelAssociationChat) {
	if evt.Action == nil || evt.JID.IsEmpty() || evt.LabelID == "" {
		return
	}
	if err := c.store.SetChatLabeled(context.Background(), evt.JID.String(), evt.LabelID, evt.Action.GetLabeled()); err != nil {
		c.emit(gateway.Event{Name: "daemon.error", Data: map[string]string{"message": "save chat list membership: " + err.Error()}})
		return
	}
	c.emit(gateway.Event{Name: "labels.updated"})
}

func (c *Client) syncDirectory() {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if contacts, err := c.wa.Store.Contacts.GetAllContacts(ctx); err == nil {
		// Saved names affect what the user sees, so resolve them before the
		// potentially large alias-only pass. Go map iteration is random and the
		// directory operation has a timeout; a single mixed pass made startup
		// naming depend on iteration order.
		for pass := 0; pass < 2; pass++ {
			for jid, info := range contacts {
				name := authoritativeContactName(info)
				if (pass == 0) != (name != "") {
					continue
				}
				c.syncContact(ctx, jid, info)
			}
		}
	}
	// History can contain a LID whose phone mapping is known locally even when
	// the contact table has never fetched that user's verified business name.
	// Ask WhatsApp for all such identities in one batch; GetUserInfo persists
	// verified names into the whatsmeow contact store, after which the normal
	// strength rules below can safely upgrade only numeric placeholders.
	c.enrichPlaceholderContacts(ctx)
	if groups, err := c.wa.GetJoinedGroups(ctx); err == nil {
		for _, group := range groups {
			_ = c.store.UpsertChat(ctx, model.Chat{JID: group.JID.String(), Title: group.Name, LastMessageAt: group.GroupCreated.UnixMilli(), IsGroup: true})
		}
	}
	c.emit(gateway.Event{Name: "directory.synced"})
}

// syncContact applies one directory entry, under the LID when one is known.
func (c *Client) syncContact(ctx context.Context, jid types.JID, info types.ContactInfo) {
	var lid types.JID
	if jid.Server == types.DefaultUserServer && c.wa != nil {
		lid, _ = c.wa.Store.LIDs.GetLIDForPN(ctx, jid)
	}
	if err := syncDirectoryContactInfo(ctx, c.store, jid, lid, info); err != nil {
		c.emit(gateway.Event{Name: "daemon.error", Data: map[string]string{"message": "merge contact history: " + err.Error()}})
	}
}

// applyHistoryPushNames names placeholder chats from the push names a newly
// linked device is sent. whatsmeow stores them in the background, so the
// directory sync that ran when the device connected never saw them, and the
// chats kept their "Contact · NNNN" names until the next start.
func (c *Client) applyHistoryPushNames(names []*waHistorySync.Pushname) {
	ctx := context.Background()
	named := false
	for _, entry := range names {
		jid, err := types.ParseJID(entry.GetID())
		name := strings.TrimSpace(entry.GetPushname())
		if err != nil || name == "" || (jid.Server != types.DefaultUserServer && jid.Server != types.HiddenUserServer) {
			continue
		}
		c.syncContact(ctx, jid.ToNonAD(), types.ContactInfo{PushName: name})
		named = true
	}
	if named {
		c.emit(gateway.Event{Name: "chat.updated"})
	}
}

// linkChatIdentity keeps WhatsApp's two addresses for one person on a single
// conversation. A message arrives addressed either to the privacy-preserving
// LID or to the phone number, and whichever form is used opens a conversation
// of its own. Until something links them the reader sees the same contact
// twice, one row named and one a bare number, with the thread split between
// them - which is what a freshly linked device shows, because the directory
// sync that used to be the only place this happened knows nothing yet about a
// contact it has not fetched.
//
// alt is the other address the message itself carried. It is trusted first;
// the device's own mapping table answers when the message carried nothing.
func (c *Client) linkChatIdentity(ctx context.Context, chat, alt types.JID) {
	if c.store == nil {
		return
	}
	chat = chat.ToNonAD()
	alt = alt.ToNonAD()
	var lid, pn types.JID
	switch chat.Server {
	case types.HiddenUserServer:
		lid = chat
		if alt.Server == types.DefaultUserServer {
			pn = alt
		} else {
			pn = c.mappedIdentity(ctx, lid)
		}
	case types.DefaultUserServer:
		pn = chat
		if alt.Server == types.HiddenUserServer {
			lid = alt
		} else {
			lid = c.mappedIdentity(ctx, pn)
		}
	default:
		// Groups and broadcasts have one address each.
		return
	}
	if lid.IsEmpty() || pn.IsEmpty() || lid.Server != types.HiddenUserServer || pn.Server != types.DefaultUserServer {
		return
	}
	// The LID is the canonical side, as it is for a contact from the
	// directory: one rule, or the two paths would move rows back and forth.
	_ = c.store.LinkChatAliases(ctx, lid.String(), pn.String())
}

var _ gateway.ChatIdentityLinker = (*Client)(nil)

// LinkChatIdentity links a person's two addresses before their chat is read,
// as a message from them would. Reply privately opens the writer's chat at the
// address the group gave them, their LID; their chat was kept under their
// phone number, and the store, which had not yet seen the two together,
// opened an empty second chat. The window is told when the list changed.
func (c *Client) LinkChatIdentity(ctx context.Context, chatJID string) {
	chat, err := types.ParseJID(chatJID)
	if err != nil || c.store == nil || (chat.Server != types.HiddenUserServer && chat.Server != types.DefaultUserServer) {
		return
	}
	chat = chat.ToNonAD()
	other := c.mappedIdentity(ctx, chat)
	if other.IsEmpty() {
		return
	}
	before := c.store.CanonicalChatJID(ctx, other.String())
	c.linkChatIdentity(ctx, chat, other)
	if after := c.store.CanonicalChatJID(ctx, other.String()); after != before {
		c.emit(gateway.Event{Name: "chat.updated", Data: map[string]string{"jid": after}})
	}
}

// mappedIdentity asks the device's own table for a user's other address.
func (c *Client) mappedIdentity(ctx context.Context, jid types.JID) types.JID {
	if c.lookupIdentity != nil {
		return c.lookupIdentity(ctx, jid)
	}
	if c.wa == nil || c.wa.Store == nil || c.wa.Store.LIDs == nil {
		return types.JID{}
	}
	other, _ := c.wa.Store.GetAltJID(ctx, jid)
	return other
}

// sameWriter reports whether a message arriving under the ID of a stored one,
// an edit or a copy of it, comes from whoever wrote the stored message.
// WhatsApp's apps ignore anything else; taking it let anyone in a group or
// among a status's viewers put words into another person's message.
func (c *Client) sameWriter(ctx context.Context, info types.MessageInfo, previous model.Message) bool {
	if previous.FromMe || info.IsFromMe {
		return previous.FromMe == info.IsFromMe
	}
	// shortcut: a row that never recorded its writer is not checked; such rows predate sender_jid.
	if oneWriter(info.Chat) || previous.SenderJID == "" {
		return true
	}
	return c.sentBy(ctx, info, previous.SenderJID)
}

// sentBy reports whether the message's sender is the person at the address,
// by either of the addresses WhatsApp knows them by.
func (c *Client) sentBy(ctx context.Context, info types.MessageInfo, address string) bool {
	wrote, err := types.ParseJID(address)
	if err != nil {
		return false
	}
	wrote = wrote.ToNonAD()
	// The message may be filed under the writer's other address.
	var other types.JID
	if c.wa != nil && c.wa.Store != nil && c.wa.Store.LIDs != nil {
		if wrote.Server == types.HiddenUserServer {
			other, _ = c.wa.Store.LIDs.GetPNForLID(ctx, wrote)
		} else {
			other, _ = c.wa.Store.LIDs.GetLIDForPN(ctx, wrote)
		}
	}
	for _, sender := range []types.JID{info.Sender, info.SenderAlt} {
		if sender.IsEmpty() {
			continue
		}
		if sender = sender.ToNonAD(); sender == wrote || (!other.IsEmpty() && sender == other.ToNonAD()) {
			return true
		}
	}
	return false
}

// applyRevoke takes down what a deletion for everyone may reach: the message
// and the replies' copies of it, each only if the sender wrote it, or all of
// them for this account's own devices and a group's admins. WhatsApp's apps
// ignore anything else; taking it let anyone in a group blank another
// member's message here. A reply can claim to quote anyone, so each copy is
// judged by the writer it names.
func (c *Client) applyRevoke(ctx context.Context, info types.MessageInfo, target string) {
	chat := info.Chat.String()
	previous, err := c.store.GetMessage(ctx, chat, target)
	stored := err == nil
	row := stored && c.sameWriter(ctx, info, previous)
	writers, _ := c.store.QuoteCopyWriters(ctx, chat, target)
	var theirs []string
	for _, writer := range writers {
		if (writer == "" && oneWriter(info.Chat)) || (writer != "" && c.sentBy(ctx, info, writer)) {
			theirs = append(theirs, writer)
		}
	}
	everything := info.IsFromMe || (row && len(theirs) == len(writers))
	if !everything && info.Chat.Server == types.GroupServer && ((stored && !row) || len(theirs) < len(writers)) {
		everything = c.groupAdmin(ctx, info.Chat, info.Sender, info.SenderAlt)
	}
	switch {
	case everything:
		row = stored
		_ = c.store.MarkRevoked(ctx, chat, target)
	case row || len(theirs) > 0:
		_ = c.store.MarkRevokedBy(ctx, chat, target, row, theirs)
	default:
		return
	}
	// The window takes this as the message itself deleted; a stored one that
	// stays is not named.
	if row || !stored {
		c.emit(gateway.Event{Name: "message.revoked", Data: map[string]string{"chat_jid": chat, "message_id": target}})
	}
}

// groupAdmin reports whether any of the addresses is an admin of the group,
// as WhatsApp lists its members now.
func (c *Client) groupAdmin(ctx context.Context, group types.JID, addresses ...types.JID) bool {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	info := c.lookUpGroup(ctx, group)
	if info == nil {
		return false
	}
	for _, p := range info.Participants {
		if !p.IsAdmin && !p.IsSuperAdmin {
			continue
		}
		for _, member := range []types.JID{p.JID, p.PhoneNumber, p.LID} {
			for _, address := range addresses {
				if !member.IsEmpty() && !address.IsEmpty() && member.ToNonAD() == address.ToNonAD() {
					return true
				}
			}
		}
	}
	return false
}

// oneWriter reports whether only one other party writes to this account in a
// chat: a one-to-one chat, or a channel, whose posts are all in its own name.
// Groups and status updates have many writers.
func oneWriter(chat types.JID) bool {
	switch chat.Server {
	case types.DefaultUserServer, types.HiddenUserServer, types.NewsletterServer:
		return true
	}
	return false
}

// messageAltAddress picks the other address of the person at the far end: for
// a message this account sent that is the recipient's, otherwise the sender's.
func messageAltAddress(evt *waEvents.Message) types.JID {
	if evt.Info.IsFromMe {
		return evt.Info.RecipientAlt
	}
	return evt.Info.SenderAlt
}

// authoritativeContactName deliberately excludes PushName. LID and phone-JID
// entries can describe the same person, and the LID entry often contains only
// a push name. Letting it overwrite the phone entry's address-book name made
// titles change nondeterministically on every reconnect.
func authoritativeContactName(info types.ContactInfo) string {
	return firstNonEmpty(info.FullName, info.FirstName, info.BusinessName)
}

// syncDirectoryContact consolidates the legacy phone-number address and the
// privacy-preserving LID before naming the conversation. WhatsApp history may
// contain both forms for the same person; leaving them separate makes the UI
// appear to have lost history even though all rows are present in SQLite.
func syncDirectoryContact(ctx context.Context, st *localstore.Store, pn, lid types.JID, name string) error {
	canonical := pn
	if !lid.IsEmpty() && lid.String() != pn.String() {
		if err := st.LinkChatAliases(ctx, lid.String(), pn.String()); err != nil {
			return err
		}
		canonical = lid
	}
	// A directory-only contact does not appear in the normal chat list until it
	// has messages, but retaining its identity lets status stories resolve the
	// same saved name WhatsApp Web shows.
	return st.UpsertChat(ctx, model.Chat{JID: canonical.String(), Title: name})
}

func syncDirectoryContactInfo(ctx context.Context, st *localstore.Store, pn, lid types.JID, info types.ContactInfo) error {
	name := authoritativeContactName(info)
	if err := syncDirectoryContact(ctx, st, pn, lid, name); err != nil {
		return err
	}
	if name != "" || strings.TrimSpace(info.PushName) == "" {
		return nil
	}
	canonical := pn
	if !lid.IsEmpty() && lid.String() != pn.String() {
		canonical = lid
	}
	return st.UpdateChatTitleIfPlaceholder(ctx, canonical.String(), info.PushName)
}

func (c *Client) enrichPlaceholderContacts(ctx context.Context) {
	stored, err := c.store.ListPlaceholderContactJIDs(ctx, 100)
	if err != nil || len(stored) == 0 {
		return
	}
	type identity struct {
		pn  types.JID
		lid types.JID
	}
	identities := make([]identity, 0, len(stored))
	queries := make([]types.JID, 0, len(stored))
	seen := make(map[string]bool)
	for _, raw := range stored {
		jid, err := types.ParseJID(raw)
		if err != nil {
			continue
		}
		current := identity{pn: jid}
		switch jid.Server {
		case types.HiddenUserServer:
			current.lid = jid
			current.pn, err = c.wa.Store.LIDs.GetPNForLID(ctx, jid)
		case types.DefaultUserServer:
			current.lid, _ = c.wa.Store.LIDs.GetLIDForPN(ctx, jid)
		default:
			continue
		}
		if err != nil || current.pn.IsEmpty() || current.pn.Server != types.DefaultUserServer {
			continue
		}
		identities = append(identities, current)
		if !seen[current.pn.String()] {
			seen[current.pn.String()] = true
			queries = append(queries, current.pn)
		}
	}
	if len(queries) == 0 {
		return
	}
	if _, err := c.wa.GetUserInfo(ctx, queries); err != nil {
		return
	}
	for _, current := range identities {
		info, err := c.wa.Store.Contacts.GetContact(ctx, current.pn)
		if err != nil {
			continue
		}
		_ = syncDirectoryContactInfo(ctx, c.store, current.pn, current.lid, info)
	}
}

func (c *Client) handleMessage(evt *waEvents.Message) {
	if evt.Message == nil && !eventIsViewOnce(evt) {
		return
	}
	if evt.Message.GetPollUpdateMessage() != nil && !eventIsViewOnce(evt) {
		c.receivePollVote(context.Background(), evt)
		return
	}
	if reaction := evt.Message.GetReactionMessage(); reaction != nil {
		r := model.Reaction{ChatJID: evt.Info.Chat.String(), MessageID: reaction.GetKey().GetID(), SenderJID: c.reactionSenderJID(evt.Info.Sender, evt.Info.IsFromMe), Emoji: reaction.GetText(), Timestamp: evt.Info.Timestamp.UnixMilli()}
		changed, err := c.store.UpsertReactionChanged(context.Background(), r)
		if err == nil && changed {
			c.emit(gateway.Event{Name: "message.reaction", Data: r})
			c.notifyReaction(evt, r)
		}
		return
	}
	if pin := evt.Message.GetPinInChatMessage(); pin != nil {
		target := pin.GetKey().GetID()
		if target == "" {
			return
		}
		pinned := pin.GetType() == waE2E.PinInChatMessage_PIN_FOR_ALL
		var err error
		if pinned {
			duration := time.Duration(evt.Message.GetMessageContextInfo().GetMessageAddOnDurationInSecs()) * time.Second
			if duration <= 0 {
				duration = 7 * 24 * time.Hour
			}
			err = c.store.SetMessagePinned(context.Background(), evt.Info.Chat.String(), target, evt.Info.Timestamp.Add(duration).UnixMilli())
		} else if pin.GetType() == waE2E.PinInChatMessage_UNPIN_FOR_ALL {
			err = c.store.ClearMessagePin(context.Background(), evt.Info.Chat.String())
		} else {
			return
		}
		if err == nil {
			c.emit(gateway.Event{Name: "message.pinned", Data: map[string]any{
				"chat_jid": evt.Info.Chat.String(), "message_id": target, "pinned": pinned,
			}})
		}
		return
	}
	if protocol := evt.Message.GetProtocolMessage(); protocol != nil && protocol.GetType() == waE2E.ProtocolMessage_EPHEMERAL_SETTING {
		// Either person in a one-to-one chat may set its timer this way; in a
		// group the group's own settings do, so a member's message is not taken.
		if oneToOne(evt.Info.Chat) {
			c.linkChatIdentity(context.Background(), evt.Info.Chat, messageAltAddress(evt))
			seconds := int64(protocol.GetEphemeralExpiration())
			if c.adoptTimer(context.Background(), evt.Info.Chat, seconds, protocol.GetEphemeralSettingTimestamp(), evt.Info.Timestamp) {
				notice := model.Message{ID: string(evt.Info.ID), ChatJID: evt.Info.Chat.String(), SenderJID: evt.Info.Sender.ToNonAD().String(),
					SenderName: evt.Info.PushName, FromMe: evt.Info.IsFromMe, Timestamp: evt.Info.Timestamp.UnixMilli()}
				c.recordTimerNotice(context.Background(), notice, seconds)
			}
		}
		return
	}
	if protocol := evt.Message.GetProtocolMessage(); protocol != nil && protocol.GetType() == waE2E.ProtocolMessage_REVOKE {
		c.applyRevoke(context.Background(), evt.Info, protocol.GetKey().GetID())
		return
	}
	if protocol := evt.Message.GetProtocolMessage(); protocol != nil && protocol.GetType() == waE2E.ProtocolMessage_MESSAGE_UNSCHEDULE {
		// The sender called off a scheduled message. Only the marker kept for
		// one is taken down: anyone in a group can send this, and it must not
		// reach a message somebody actually wrote.
		target := protocol.GetKey().GetID()
		if previous, err := c.store.GetMessage(context.Background(), evt.Info.Chat.String(), target); err == nil && previous.Kind == "scheduled" {
			_ = c.store.MarkRevoked(context.Background(), evt.Info.Chat.String(), target)
			c.emit(gateway.Event{Name: "message.revoked", Data: map[string]string{"chat_jid": evt.Info.Chat.String(), "message_id": target}})
		}
		return
	}
	c.linkChatIdentity(context.Background(), evt.Info.Chat, messageAltAddress(evt))
	msg := c.withSenderName(context.Background(), messageFromEvent(evt))
	if msg.ID == "" || msg.ChatJID == "" {
		c.reportUnmappedMessage(evt)
		return
	}
	// WhatsApp may name a person by either address it knows them by, and the
	// store keeps the conversation under one. The window opens a conversation
	// at the address its notification carries, and a picture fetched there
	// came back under the stored one and was dropped: it stayed on Download
	// until the conversation was opened again from the list.
	msg.ChatJID = c.store.CanonicalChatJID(context.Background(), msg.ChatJID)
	previous, previousErr := c.store.GetMessage(context.Background(), msg.ChatJID, msg.ID)
	// Only the writer may edit a message or send it again. Where many
	// people write, an edit for a message not stored here cannot be checked,
	// so it is not taken.
	if previousErr == nil && !c.sameWriter(context.Background(), evt.Info, previous) {
		return
	}
	if previousErr != nil && messageIsEdit(evt) && !oneWriter(evt.Info.Chat) {
		return
	}
	if messageIsEdit(evt) && previousErr == nil && previous.Body != "" && previous.Body != msg.Body {
		// Keep the version being replaced before the upsert overwrites it, so
		// the reader can still see what the message said before.
		_ = c.store.RecordMessageRevision(context.Background(), msg.ChatJID, msg.ID, msg.Timestamp)
	}
	if messageIsEdit(evt) && previousErr == nil && previous.Timestamp > 0 {
		// WhatsApp shows an edited message at the time it was sent, with
		// "Edited" beside it. The edit's own time stays with the revision.
		msg.Timestamp = previous.Timestamp
	}
	if previous.Kind == "view_once" {
		msg = model.ViewOncePlaceholder(msg)
	}
	msg = c.withCachedThumbnail(msg, evt.Message)
	msg = c.withCachedLinkPreview(msg, evt.Message)
	msg = c.withReplyPreview(context.Background(), msg)
	title := evt.Info.PushName
	if evt.Info.IsGroup {
		title = ""
	}
	// Every message in a timed chat carries the timer and when it was set,
	// so a change made while this device was away still reaches it.
	if info := messageContextInfo(evt.Message, false); info != nil && info.GetEphemeralSettingTimestamp() > 0 && oneToOne(evt.Info.Chat) {
		c.adoptTimer(context.Background(), evt.Info.Chat, int64(info.GetExpiration()), info.GetEphemeralSettingTimestamp(), evt.Info.Timestamp)
	}
	if err := c.store.UpsertMessage(context.Background(), msg, title, !msg.FromMe); err != nil {
		c.emit(gateway.Event{Name: "daemon.error", Data: map[string]string{"message": "save message: " + err.Error()}})
		return
	}
	c.rememberMediaPayload(msg, evt.Message)
	c.emit(gateway.Event{Name: "message.upsert", Data: msg})
	if answer, tapped := buttonTap(evt.Message); tapped {
		// message_id is the prompt that was tapped and tap_id this answer, so a
		// caller that sees the same answer twice can tell a redelivery from a
		// reader who tapped again. The title travels beside the identifier
		// because the identifier is read out of a JSON document whose key is
		// not documented anywhere: where it cannot be read, the title still
		// says which button was pressed.
		//
		// Everything in an answer is written by whoever sent it, including
		// which message it claims to answer and which button it claims was
		// pressed. Anyone able to write into a conversation can therefore send
		// a message shaped like an answer to a question nobody asked them, or
		// to a question asked of somebody else. Because a caller may be waiting
		// on one of these to approve something, the answer is checked against
		// the conversation before it goes out: the question has to be a message
		// this account actually sent, in this same chat.
		//
		// A check that fails marks the answer rather than dropping it. A
		// dropped answer is the failure this event exists to end, and an answer
		// to a question this device never saw - a prompt older than its history
		// - is unproven rather than forged. A caller acting on an answer must
		// require verified=1, and must still decide for itself whether
		// sender_jid is the person it asked: in a group, every member can see
		// the question and press the button.
		verified := "0"
		if msg.ReplyTo != "" && answer.ID != "" {
			prompt, err := c.store.GetMessage(context.Background(), msg.ChatJID, msg.ReplyTo)
			if err == nil && prompt.FromMe {
				// Not merely a message this account sent: a question it asked,
				// answered with one of the choices that question offered.
				// Otherwise any message of ours could be quoted and answered
				// with any identifier the sender cared to invent.
				if offered, err := c.store.PromptOffersChoice(context.Background(), msg.ChatJID, msg.ReplyTo, answer.ID); err == nil && offered {
					verified = "1"
				}
			}
		}
		c.emit(gateway.Event{Name: "message.tapped", Data: map[string]string{
			"chat_jid": msg.ChatJID, "message_id": msg.ReplyTo, "selected_id": answer.ID,
			"selected_title": answer.Title, "sender_jid": msg.SenderJID, "tap_id": msg.ID,
			"verified": verified,
		}})
	}
	if errors.Is(previousErr, sql.ErrNoRows) {
		c.notifyStatusUpdate(evt, msg)
	}
	if shouldNotifyMessage(msg) && errors.Is(previousErr, sql.ErrNoRows) && !messageIsEdit(evt) && evt.SourceWebMsg == nil {
		chatInfo, _ := c.store.GetChat(context.Background(), msg.ChatJID)
		notifyTitle := notificationTitle(chatInfo, title, msg.ChatJID)
		muted := chatInfo.MutedUntil > time.Now().UnixMilli()
		preferences, preferenceErr := c.store.NotificationSettings(context.Background())
		category := "messages"
		if evt.Info.IsGroup {
			category = "groups"
		}
		// A failed preference read must not leak a preview that was disabled.
		if !muted && preferenceErr == nil && preferences[category] {
			body := notificationBody(msg, evt.Info.IsGroup)
			text := notificationBody(msg, false)
			if !preferences["previews"] {
				body = "New message"
				text = body
			}
			sender, senderJID := "", ""
			if evt.Info.IsGroup {
				sender, senderJID = msg.SenderName, msg.SenderJID
			}
			// handled tells the desktop client whether this daemon already put
			// the message on screen. On Linux the freedesktop service does it
			// and the client must stay quiet; where no such service exists the
			// client presents the message itself.
			handled := "0"
			if c.notifier != nil && c.notifier.Presents() {
				handled = "1"
			}
			c.emit(gateway.Event{Name: "notification.received", Data: map[string]string{
				"chat_jid":    msg.ChatJID,
				"title":       notifyTitle,
				"body":        body,
				"avatar_path": chatInfo.AvatarPath,
				"handled":     handled,
			}})
			go func(notification notify.Message) {
				if notification.IconPath == "" {
					ctx, cancel := context.WithTimeout(c.baseCtx, 3*time.Second)
					defer cancel()
					if path, err := c.FetchAvatar(ctx, notification.ChatJID); err == nil && path != "" {
						notification.IconPath = path
						_ = c.store.UpdateChatAvatar(context.Background(), notification.ChatJID, path)
						c.emit(gateway.Event{Name: "chat.updated", Data: map[string]string{"jid": notification.ChatJID, "avatar_path": path}})
					}
				}
				if err := c.notifier.Notify(context.Background(), notification); err != nil {
					log.Printf("deliver desktop notification: %v", err)
					c.notificationFailed(notification)
				}
			}(notify.Message{ChatJID: msg.ChatJID, Title: notifyTitle, Body: body, IconPath: chatInfo.AvatarPath,
				Silent: !preferences["sounds"] || !preferences[category+"_sound"], Sender: sender, SenderJID: senderJID, Text: text, Group: evt.Info.IsGroup})
		}
	}
	if downloadable := downloadableFromMessage(evt.Message); downloadable != nil && !evt.IsViewOnce {
		go c.cacheMedia(msg, downloadable, evt.Message)
	}
}

func shouldNotifyMessage(msg model.Message) bool {
	return !msg.FromMe && msg.ChatJID != "status@broadcast"
}

// notificationTitle keeps native notifications consistent with the chat list.
// A message's PushName is self-published and may be stale (or simply unrelated
// to the name the user saved), so it is only a fallback for an unnamed chat.
func notificationTitle(chat model.Chat, pushName, chatJID string) string {
	if title := strings.TrimSpace(chat.Title); title != "" {
		return title
	}
	if title := strings.TrimSpace(pushName); title != "" {
		return title
	}
	return displayJID(chatJID)
}

// notificationBody summarises a message for a desktop notification: its text
// or caption when present, otherwise the capitalised message kind, prefixed
// with the sender's name inside groups.
func notificationBody(msg model.Message, isGroup bool) string {
	body := msg.Body
	if msg.Kind == "view_once" {
		body = "View once message — open WhatsApp on your phone"
	}
	if msg.Kind == "scheduled" {
		body = "Scheduled message — your phone shows it at its time"
	}
	if body == "" {
		body = capitalize(msg.Kind)
	}
	if isGroup && msg.SenderName != "" {
		body = msg.SenderName + ": " + body
	}
	return body
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	first, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(first)) + s[size:]
}

func (c *Client) handleReceipt(evt *waEvents.Receipt) {
	// Only the receipts that report progress may change a message's mark.
	// "server-error" and "inactive" also arrive here, and treating them as the
	// default put a delivered tick on messages that never got there.
	var status string
	switch evt.Type {
	case types.ReceiptTypeDelivered, types.ReceiptTypeSender:
		status = "delivered"
	case types.ReceiptTypeRead, types.ReceiptTypeReadSelf:
		status = "read"
	case types.ReceiptTypePlayed, types.ReceiptTypePlayedSelf:
		status = "played"
	default:
		return
	}
	ids := make([]string, len(evt.MessageIDs))
	for i, id := range evt.MessageIDs {
		ids[i] = string(id)
	}
	_ = c.store.UpdateReceipt(context.Background(), evt.Chat.String(), ids, status, evt.Timestamp.UnixMilli())
	// In a group each member's phone reports on its own. Message info lists
	// who got how far, so keep each one. This account's other devices are not
	// members, and the *Self receipts are about messages sent to this account.
	// whatsmeow marks broadcast lists and status views as groups too; those
	// are not a group's Message info.
	if evt.Chat.Server == types.GroupServer && !evt.IsFromMe && !evt.Sender.IsEmpty() {
		switch evt.Type {
		case types.ReceiptTypeDelivered, types.ReceiptTypeRead, types.ReceiptTypePlayed:
			_ = c.store.RecordParticipantReceipt(context.Background(), evt.Chat.String(), ids,
				evt.Sender.ToNonAD().String(), status, evt.Timestamp.UnixMilli())
		}
	}
	_ = c.store.RecalculateChatUnread(context.Background(), evt.Chat.String())
	// This account read the chat on another device: a read-self receipt when
	// read receipts are off, a read receipt from its own address when they are
	// on. That is chat state, not merely delivery state for one message. The
	// receipt names the messages that were seen, but the newest may be one this
	// device never stored - business templates were dropped that way - and
	// then the IDs alone moved nothing and the chat stayed unread here while
	// the phone and WhatsApp Web had it read. Everything up to the moment of
	// reading was read.
	if evt.Type == types.ReceiptTypeReadSelf || (evt.Type == types.ReceiptTypeRead && evt.IsFromMe) {
		_ = c.store.MarkChatReadThrough(context.Background(), evt.Chat.String(), evt.Timestamp.UnixMilli())
	}
	c.emit(gateway.Event{Name: "message.receipt", Data: map[string]any{"chat_jid": evt.Chat.String(), "message_ids": ids, "status": status, "timestamp": evt.Timestamp.UnixMilli()}})
}

func (c *Client) handleHistorySync(evt *waEvents.HistorySync) {
	if evt.Data == nil {
		return
	}
	// Counts only: whether the phone sent any history is the first question
	// when a newly linked device shows no chats.
	log.Printf("whatsapp: history sync %s: %d conversations, %d status updates",
		evt.Data.GetSyncType(), len(evt.Data.GetConversations()), len(evt.Data.GetStatusV3Messages()))
	if evt.Data.GetSyncType() == waHistorySync.HistorySync_PUSH_NAME {
		c.applyHistoryPushNames(evt.Data.GetPushnames())
	}
	// Only bootstrap, recent, and full syncs describe conversation settings.
	// On-demand history pages carry messages without mute, pin, or archive
	// state; their absent fields must not be written back as cleared settings.
	storeChat := c.store.UpsertChat
	carriesSettings := historySyncCarriesChatSettings(evt.Data.GetSyncType())
	if carriesSettings {
		storeChat = c.store.ApplyChatSnapshot
	}
	total := 0
	chatJIDs := make([]string, 0, len(evt.Data.GetConversations()))
	for _, conversation := range evt.Data.GetConversations() {
		chatJID, err := types.ParseJID(conversation.GetID())
		if err != nil {
			continue
		}
		// The conversation says its other address itself; the device's own
		// mapping, which whatsmeow stores in the background, may not have it yet.
		other := conversation.GetLidJID()
		if chatJID.Server == types.HiddenUserServer {
			other = conversation.GetPnJID()
		}
		alt, _ := types.ParseJID(other)
		c.linkChatIdentity(context.Background(), chatJID, alt)
		chatJIDs = append(chatJIDs, chatJID.String())
		title := conversation.GetName()
		if title == "" {
			title = conversation.GetDisplayName()
		}
		// A history conversation often carries the sender's push name, while
		// directory sync has the user's saved address-book name. Never let the
		// weaker history value replace an already resolved identity. A raw JID
		// placeholder is still upgraded normally.
		if existing, err := c.store.GetChat(context.Background(), chatJID.String()); err == nil &&
			strings.TrimSpace(existing.Title) != "" && existing.Title != displayJID(chatJID.String()) {
			title = ""
		}
		if err := storeChat(context.Background(), model.Chat{JID: chatJID.String(), Title: title, LastMessageAt: int64(conversation.GetLastMsgTimestamp()) * 1000, UnreadCount: int(conversation.GetUnreadCount()), MutedUntil: normalizeMuteTime(conversation.GetMuteEndTime()), Pinned: conversation.GetPinned() > 0, PinnedAt: int64(conversation.GetPinned()), Archived: conversation.GetArchived(), IsGroup: chatJID.Server == types.GroupServer}); err != nil {
			c.emit(gateway.Event{Name: "daemon.error", Data: map[string]string{"message": "save conversation: " + err.Error()}})
			continue
		}
		// The phone's record of the chat's timer; a newer one kept here stays.
		if setAt := conversation.GetEphemeralSettingTimestamp(); setAt > 0 || conversation.GetEphemeralExpiration() > 0 {
			c.adoptTimer(context.Background(), chatJID, int64(conversation.GetEphemeralExpiration()), setAt, time.Time{})
		}
		for _, historyMessage := range conversation.GetMessages() {
			parsed, err := c.wa.ParseWebMessage(chatJID, historyMessage.GetMessage())
			if err != nil {
				continue
			}
			if parsed.Message.GetPollUpdateMessage() != nil && !eventIsViewOnce(parsed) {
				c.receivePollVote(context.Background(), parsed)
				continue
			}
			msg := c.withSenderName(context.Background(), messageFromEvent(parsed))
			if msg.ID == "" {
				continue
			}
			if previous, err := c.store.GetMessage(context.Background(), msg.ChatJID, msg.ID); err == nil {
				// History comes from this account's own phone, which already
				// applied WhatsApp's rules on who may edit, and its edits can come
				// before the messages they correct. So an edit for a message not
				// stored yet is kept here, unlike on the live path.
				if !c.sameWriter(context.Background(), parsed.Info, previous) {
					continue
				}
				if previous.Kind == "view_once" {
					msg = model.ViewOncePlaceholder(msg)
				}
				if messageIsEdit(parsed) && previous.Body != "" && previous.Body != msg.Body {
					// A correction can also reach us through history, long after
					// it was made. Keep the version it replaces, exactly as the
					// live path does.
					_ = c.store.RecordMessageRevision(context.Background(), msg.ChatJID, msg.ID, msg.Timestamp)
				}
				if messageIsEdit(parsed) && previous.Timestamp > 0 {
					msg.Timestamp = previous.Timestamp
				}
			}
			msg = c.withCachedThumbnail(msg, parsed.Message)
			msg = c.withCachedLinkPreview(msg, parsed.Message)
			// History carries how far each of our own messages actually got.
			// Without this every synced message looks merely sent, so a
			// conversation full of read messages shows a single mark.
			if msg.FromMe {
				if delivered := deliveryFromWebStatus(historyMessage.GetMessage().GetStatus()); delivered != "" {
					msg.Status = delivered
				}
			}
			if err := c.store.UpsertMessage(context.Background(), msg, title, false); err == nil {
				c.rememberMediaPayload(msg, parsed.Message)
				if msg.Kind == "poll" && !msg.Revoked {
					for _, update := range historyMessage.GetMessage().GetPollUpdates() {
						sender := c.historyReactionSender(chatJID, update.GetPollUpdateMessageKey())
						if sender != "" && update.GetVote() != nil {
							_ = c.store.SavePollVote(context.Background(), model.PollVote{ChatJID: msg.ChatJID, PollID: msg.ID, Sender: sender, Timestamp: update.GetSenderTimestampMS(), Options: voteHashes(update.GetVote())})
						}
					}
				}
				// The upsert deliberately leaves the star alone so a
				// redelivered message keeps it. Only a set star is applied
				// here: an absent field and a cleared one look identical on
				// the wire, so honouring false would drop stars this device
				// already knows about. Unstarring arrives as a Star event.
				if historyMessage.GetMessage().GetStarred() {
					_ = c.store.SetMessageStarred(context.Background(), msg.ChatJID, msg.ID, true)
				}
				c.recordHistoryReactions(context.Background(), chatJID, msg,
					historyMessage.GetMessage().GetReactions())
				total++
			}
		}
		// Only a snapshot that carries settings states how much of the
		// conversation is unread; an on-demand page says nothing about it, and
		// its silence must not be read as "everything here has been read".
		if carriesSettings {
			if err := c.store.ApplyHistoryReadState(context.Background(), chatJID.String(),
				int(conversation.GetUnreadCount()), int64(conversation.GetLastMsgTimestamp())*1000); err != nil {
				c.emit(gateway.Event{Name: "daemon.error", Data: map[string]string{"message": "apply read state: " + err.Error()}})
			}
			// A chat the reader marked unread by hand has no unread messages
			// to count, and says so with its own flag.
			if conversation.GetMarkedAsUnread() {
				_ = c.store.MarkChatUnread(context.Background(), chatJID.String())
			}
		}
	}
	// Status updates posted before this device was linked come in a history
	// page of their own rather than as a conversation, so the loop above never
	// saw them: the Status tab said "No recent status updates" while the phone
	// and WhatsApp Web listed a dozen.
	for _, webMessage := range evt.Data.GetStatusV3Messages() {
		parsed, err := c.wa.ParseWebMessage(types.StatusBroadcastJID, webMessage)
		if err != nil {
			continue
		}
		msg := c.withSenderName(context.Background(), messageFromEvent(parsed))
		if msg.ID == "" || msg.ChatJID != types.StatusBroadcastJID.String() {
			continue
		}
		msg = c.withCachedThumbnail(msg, parsed.Message)
		msg = c.withCachedLinkPreview(msg, parsed.Message)
		if err := c.store.UpsertMessage(context.Background(), msg, "", false); err == nil {
			c.rememberMediaPayload(msg, parsed.Message)
			total++
		}
	}
	for _, record := range evt.Data.GetCallLogRecords() {
		if call, ok := callLogFromRecord(record); ok {
			_ = c.store.UpsertCallLog(context.Background(), call)
		}
	}
	_ = c.store.RecalculateUnreadCounts(context.Background())
	c.emit(gateway.Event{Name: "history.synced", Data: map[string]any{"messages": total, "chat_jids": chatJIDs}})
}

// recordHistoryReactions saves the reactions a synced message already carried.
//
// A reaction is a message of its own, so one left before this device was
// linked is never delivered as an event: it arrives only here, attached to the
// message it was left on. Without this a conversation everybody replied to
// with an emoji comes back looking untouched.
func (c *Client) recordHistoryReactions(ctx context.Context, chatJID types.JID,
	msg model.Message, reactions []*waWeb.Reaction) {
	for _, reaction := range reactions {
		emoji := reaction.GetText()
		if emoji == "" {
			continue
		}
		sender := c.historyReactionSender(chatJID, reaction.GetKey())
		if sender == "" {
			continue
		}
		_ = c.store.UpsertReaction(ctx, model.Reaction{
			ChatJID:   chatJID.String(),
			MessageID: msg.ID,
			SenderJID: sender,
			Emoji:     emoji,
			Timestamp: reaction.GetSenderTimestampMS(),
		})
	}
}

// historyReactionSender works out who left a reaction that came with history.
// Its key describes the reaction message, not the message reacted to: in a
// group the participant is the reader who left it, and in a direct chat the
// only two candidates are this account and the person on the other end.
func (c *Client) historyReactionSender(chatJID types.JID, key *waCommon.MessageKey) string {
	if key.GetFromMe() {
		return c.reactionSenderJID(types.EmptyJID, true)
	}
	if participant := key.GetParticipant(); participant != "" {
		sender, err := types.ParseJID(participant)
		if err != nil {
			return ""
		}
		return sender.ToNonAD().String()
	}
	if chatJID.Server == types.GroupServer {
		// Somebody in the group left it and the history did not say who.
		return ""
	}
	return chatJID.ToNonAD().String()
}

func historySyncCarriesChatSettings(syncType waHistorySync.HistorySync_HistorySyncType) bool {
	switch syncType {
	case waHistorySync.HistorySync_INITIAL_BOOTSTRAP, waHistorySync.HistorySync_RECENT, waHistorySync.HistorySync_FULL:
		return true
	default:
		return false
	}
}

// deliveryFromWebStatus translates the delivery state stored with a history
// message. An empty result means the message carries nothing better than what
// is already known about it.
func deliveryFromWebStatus(status waWeb.WebMessageInfo_Status) string {
	switch status {
	case waWeb.WebMessageInfo_PLAYED:
		return "played"
	case waWeb.WebMessageInfo_READ:
		return "read"
	case waWeb.WebMessageInfo_DELIVERY_ACK:
		return "delivered"
	default:
		return ""
	}
}

func callLogFromRecord(record *waSyncAction.CallLogRecord) (model.CallLog, bool) {
	if record == nil || record.GetCallID() == "" {
		return model.CallLog{}, false
	}
	peer := record.GetGroupJID()
	if peer == "" {
		peer = record.GetCallCreatorJID()
	}
	if !record.GetIsIncoming() && len(record.GetParticipants()) > 0 {
		peer = record.GetParticipants()[0].GetUserJID()
	}
	timestamp := record.GetStartTime()
	if timestamp > 0 && timestamp < 1_000_000_000_000 {
		timestamp *= 1000
	}
	return model.CallLog{
		ID:        record.GetCallID(),
		PeerJID:   peer,
		Timestamp: timestamp,
		Duration:  record.GetDuration(),
		Incoming:  record.GetIsIncoming(),
		Video:     record.GetIsVideo(),
		Result:    strings.ToLower(record.GetCallResult().String()),
	}, true
}

func (c *Client) rememberMediaPayload(msg model.Message, raw *waE2E.Message) {
	if msg.Kind == "view_once" || (downloadableFromMessage(raw) == nil && msg.Kind != "poll" && msg.Kind != "event") {
		return
	}
	payload, err := proto.Marshal(raw)
	if err == nil {
		_ = c.store.SaveMediaPayload(context.Background(), msg.ChatJID, msg.ID, payload)
	}
}

// cacheMedia downloads the file belonging to a message that just arrived.
//
// A reconnection can deliver a whole backlog at once, so these downloads are
// limited to a few at a time: without that they would all start together and
// undo the deliberate pacing the background collector keeps. They also follow
// the daemon's lifetime rather than running detached, and each one is bounded
// so a stalled transfer cannot hold a slot forever.
func (c *Client) cacheMedia(msg model.Message, media whatsmeow.DownloadableMessage, raw *waE2E.Message) {
	base := c.baseCtx
	if base == nil {
		base = context.Background()
	}
	select {
	case liveMediaSlots <- struct{}{}:
		defer func() { <-liveMediaSlots }()
	case <-base.Done():
		return
	}
	ctx, cancel := context.WithTimeout(base, liveMediaTimeout)
	defer cancel()
	// Recheck after waiting for a transfer slot: preferences may have changed
	// while this message was queued. Explicit downloads bypass this gate.
	if !c.store.AutoDownloadAllowed(ctx, msg.Kind) || msg.MediaSize > mediaSizeCeiling {
		return
	}
	_, _ = c.downloadMedia(ctx, msg, media, raw, true)
}

// cachePath is where a message's file is materialised for the desktop to read.
func (c *Client) cachePath(msg model.Message) string {
	return filepath.Join(c.mediaDir, msg.Kind, safeName(msg.ChatJID+"-"+msg.ID)+extensionForMIME(msg.MediaMIME))
}

func (c *Client) withDisplayableSticker(msg model.Message) model.Message {
	if msg.Kind != "sticker" || msg.MediaPath == "" {
		return msg
	}
	msg.StickerSource, msg.StickerAnimated = mediaformat.StickerSource(msg.MediaPath)
	if path, err := mediaformat.StickerPNG(msg.MediaPath); err == nil {
		msg.MediaPath = path
	}
	return msg
}

func (c *Client) downloadMedia(ctx context.Context, msg model.Message, media whatsmeow.DownloadableMessage, raw *waE2E.Message, someoneWaiting bool) (model.Message, error) {
	if msg.Kind == "view_once" || isViewOnce(raw) {
		return model.Message{}, errors.New("view-once messages can only be opened on your phone")
	}
	dir := filepath.Join(c.mediaDir, msg.Kind)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return model.Message{}, err
	}
	path := c.cachePath(msg)
	tmp, err := os.CreateTemp(dir, "download-*")
	if err != nil {
		return model.Message{}, err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		tmp.Close()
		if !ok {
			os.Remove(tmpName)
		}
	}()
	if err := c.fetchMedia(ctx, media, tmp); err != nil {
		if raw == nil || !isRefreshableMediaDownload(err) {
			return model.Message{}, err
		}
		downloadFresh := c.downloadWithPathToFile
		if downloadFresh == nil {
			downloadFresh = c.downloadFromPath
		}
		// The message carries a second address for the same attachment that
		// nothing has tried yet. It costs one request and it is the only copy
		// left when a refreshed direct path turned out to be a different
		// upload from the one this message's key opens.
		recovered := false
		if alternate := mediaURLPath(media); alternate != "" {
			if resetErr := emptyFile(tmp); resetErr != nil {
				return model.Message{}, resetErr
			}
			recovered = downloadFresh(ctx, alternate, media, tmp) == nil
		}
		if !recovered {
			if !someoneWaiting {
				// The phone is only worth troubling for an attachment
				// somebody is looking at.
				return model.Message{}, err
			}
			requestPath := c.requestMediaRetryPath
			if requestPath == nil {
				requestPath = c.awaitMediaRetryPath
			}
			freshPath, retryErr := requestPath(ctx, msg, media)
			if retryErr != nil {
				return model.Message{}, fmt.Errorf("could not fetch this attachment again: %w", retryErr)
			}
			if resetErr := emptyFile(tmp); resetErr != nil {
				return model.Message{}, resetErr
			}
			phoneCopy := false
			if retryErr := downloadFresh(ctx, freshPath, media, tmp); retryErr != nil {
				if !errors.Is(retryErr, whatsmeow.ErrInvalidMediaEncSHA256) && !errors.Is(retryErr, whatsmeow.ErrInvalidMediaSHA256) {
					return model.Message{}, retryErr
				}
				// The phone sent its own copy, which the message's hashes
				// do not describe. Its key still has to open it.
				if resetErr := emptyFile(tmp); resetErr != nil {
					return model.Message{}, resetErr
				}
				if openErr := c.openReupload(ctx, freshPath, media, tmp); openErr != nil {
					return model.Message{}, fmt.Errorf("could not fetch this attachment again: %w", openErr)
				}
				// Stored, but this path is not the attachment the message's
				// hashes describe, so it is not written into the message.
				phoneCopy = true
			}
			// Only now is the refreshed path known to be the attachment this
			// message describes. Writing it down before the download proved
			// it would replace an address that works with one that does not,
			// and the message carries no third address to fall back to.
			if !phoneCopy {
				if !setMediaDirectPath(raw, freshPath) {
					return model.Message{}, errors.New("could not fetch this attachment again: unsupported message type")
				}
				payload, marshalErr := proto.Marshal(raw)
				if marshalErr != nil {
					return model.Message{}, fmt.Errorf("save refreshed media path: %w", marshalErr)
				}
				if saveErr := c.store.SaveMediaPayload(ctx, msg.ChatJID, msg.ID, payload); saveErr != nil {
					return model.Message{}, fmt.Errorf("save refreshed media path: %w", saveErr)
				}
			}
		}
	}
	if err := tmp.Close(); err != nil {
		return model.Message{}, err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return model.Message{}, err
	}
	ok = true
	msg.MediaPath = path
	if info, err := os.Stat(path); err == nil {
		msg.MediaSize = info.Size()
	}
	if c.media != nil {
		info := mediastore.Info{MIME: msg.MediaMIME, Name: msg.MediaName, Size: msg.MediaSize}
		if err := c.media.PutFile(ctx, msg.ChatJID, msg.ID, info, path); err != nil {
			c.emit(gateway.Event{Name: "daemon.error", Data: map[string]string{"message": "store attachment: " + err.Error()}})
		}
	}
	msg = c.withDisplayableSticker(msg)
	if err := c.store.UpsertMessage(ctx, msg, "", false); err != nil {
		return model.Message{}, err
	}
	c.emit(gateway.Event{Name: "message.upsert", Data: msg})
	return msg, nil
}

// withReplyPreview fills in what a reply shows about the message it answers.
// The stored copy is better than the one attached to the reply: it carries the
// sender's real name rather than a phone number, and it reflects an edit or a
// deletion that happened after the reply was written.
func (c *Client) withReplyPreview(ctx context.Context, m model.Message) model.Message {
	m = c.withMentionNames(ctx, m)
	if m.ReplyTo == "" {
		return m
	}
	text, sender, senderJID, fromMe, ok := c.store.ReplyPreview(ctx, m.ChatJID, m.ReplyTo)
	if !ok {
		return m
	}
	if senderJID != "" {
		m.ReplySenderJID = senderJID
	}
	m.ReplyPreview = text
	if m.ReplyViewOnce {
		m.ReplyPreview = "View once message"
	} else if text == "View once message" {
		quoted, _ := c.store.GetMessage(ctx, m.ChatJID, m.ReplyTo)
		m.ReplyViewOnce = quoted.Kind == "view_once"
	}
	m.ReplyFromMe = fromMe
	if sender != "" {
		m.ReplySender = sender
	}
	return m
}

// withSenderName fills in the name shown above an incoming group message.
// WhatsApp Web always labels those bubbles; history sync frequently omits the
// push name, which left every synced group message unlabelled. The address
// book is consulted next, and the bare number is used last so the label never
// comes out empty.
func (c *Client) withSenderName(ctx context.Context, msg model.Message) model.Message {
	if msg.FromMe || strings.TrimSpace(msg.SenderName) != "" {
		return msg
	}
	sender, err := types.ParseJID(msg.SenderJID)
	if err != nil || sender.User == "" {
		return msg
	}
	chat, chatErr := types.ParseJID(msg.ChatJID)
	if chatErr != nil || chat.Server != types.GroupServer {
		return msg
	}
	if info, err := c.wa.Store.Contacts.GetContact(ctx, sender); err == nil {
		for _, candidate := range []string{info.FullName, info.PushName, info.BusinessName} {
			if name := strings.TrimSpace(candidate); name != "" {
				msg.SenderName = name
				return msg
			}
		}
	}
	if known, err := c.store.GetChat(ctx, sender.ToNonAD().String()); err == nil {
		if title := strings.TrimSpace(known.Title); title != "" && title != displayJID(known.JID) {
			msg.SenderName = title
			return msg
		}
	}
	msg.SenderName = "+" + displayJID(sender.ToNonAD().String())
	return msg
}

// messageIsEdit reports whether this message corrects an earlier one.
//
// A correction reaches us in more than one shape. Usually it is wrapped in
// editedMessage, which the library unwraps and marks. It can also arrive as
// the bare protocol envelope, with nothing to unwrap and so nothing marked;
// there the stanza's own edit attribute is what says so, and a newsletter
// carries the new text directly with only that attribute to go by. Missed,
// the correction is stored as a new and empty message while the reader goes
// on seeing what was written first.
func messageIsEdit(evt *waEvents.Message) bool {
	if evt.IsEdit {
		return true
	}
	if evt.Info.Edit == types.EditAttributeMessageEdit || evt.Info.Edit == types.EditAttributeAdminEdit {
		return true
	}
	return evt.Message.GetProtocolMessage().GetType() == waE2E.ProtocolMessage_MESSAGE_EDIT
}

func messageFromEvent(evt *waEvents.Message) model.Message {
	isEdit := messageIsEdit(evt)
	// The writer, not the device they wrote on: one person on their phone and
	// on a computer is one writer, and their chat is at this address.
	m := model.Message{ID: string(evt.Info.ID), ChatJID: evt.Info.Chat.String(), SenderJID: evt.Info.Sender.ToNonAD().String(), SenderName: evt.Info.PushName, Timestamp: evt.Info.Timestamp.UnixMilli(), FromMe: evt.Info.IsFromMe, Status: "received", Edited: isEdit}
	if m.FromMe {
		m.Status = "sent"
	}
	if eventIsViewOnce(evt) {
		return model.ViewOncePlaceholder(m)
	}
	msg := evt.Message
	if isEdit {
		// An edit arrives wrapped in editedMessage. The library unwraps that
		// much, which leaves a protocol envelope holding two things: the key of
		// the message being corrected, and the text that replaces it.
		//
		// Both have to be taken out of the envelope. The key becomes this
		// message's id so the correction lands on the original row instead of
		// arriving as a new message, and the replacement text becomes what is
		// parsed below. Reading only the key leaves the switch with an envelope
		// it cannot match, so the message is discarded as an empty one and the
		// reader goes on seeing what was written first.
		protocol := msg.GetProtocolMessage()
		if protocol == nil && evt.RawMessage != nil {
			protocol = evt.RawMessage.GetEditedMessage().GetMessage().GetProtocolMessage()
		}
		if protocol != nil {
			if id := protocol.GetKey().GetID(); id != "" {
				m.ID = id
			}
			if edited := protocol.GetEditedMessage(); edited != nil {
				msg = edited
			}
		}
	}
	if msg == nil {
		return m
	}
	liftHeaderMedia(msg)
	switch {
	case msg.GetConversation() != "":
		m.Kind = "text"
		m.Body = msg.GetConversation()
	case msg.GetExtendedTextMessage() != nil:
		v := msg.GetExtendedTextMessage()
		m.Kind = "text"
		m.Body = v.GetText()
		applyContext(&m, v.GetContextInfo())
		applyLinkPreview(&m, v)
	// A tap on a prompt arrives as a message of its own, in one of three
	// shapes depending on what the other side was sent. WhatsApp shows it in
	// the conversation as a reply carrying the chosen title, so it is read here
	// as text quoting the prompt and this client draws it like any other reply.
	// The identifier behind the choice is not stored on the message: it is
	// carried by the message.tapped event, for the caller that has to act on it.
	case msg.GetButtonsResponseMessage() != nil:
		v := msg.GetButtonsResponseMessage()
		m.Kind = "text"
		m.Body = firstNonEmpty(v.GetSelectedDisplayText(), v.GetSelectedButtonID())
		applyContext(&m, v.GetContextInfo())
	case msg.GetListResponseMessage() != nil:
		v := msg.GetListResponseMessage()
		m.Kind = "text"
		m.Body = firstNonEmpty(v.GetTitle(), v.GetSingleSelectReply().GetSelectedRowID())
		applyContext(&m, v.GetContextInfo())
	case msg.GetInteractiveResponseMessage() != nil:
		v := msg.GetInteractiveResponseMessage()
		m.Kind = "text"
		id, title := nativeFlowChoice(v.GetNativeFlowResponseMessage())
		m.Body = firstNonEmpty(v.GetBody().GetText(), title, id)
		applyContext(&m, v.GetContextInfo())
	case msg.GetTemplateButtonReplyMessage() != nil:
		v := msg.GetTemplateButtonReplyMessage()
		m.Kind = "text"
		m.Body = firstNonEmpty(v.GetSelectedDisplayText(), v.GetSelectedID())
		applyContext(&m, v.GetContextInfo())
	case msg.GetImageMessage() != nil:
		v := msg.GetImageMessage()
		m.Kind = "image"
		m.Body = v.GetCaption()
		m.MediaMIME = v.GetMimetype()
		m.MediaSize = int64(v.GetFileLength())
		applyContext(&m, v.GetContextInfo())
	case msg.GetVideoMessage() != nil:
		v := msg.GetVideoMessage()
		m.Kind = "video"
		m.GIFPlayback = v.GetGifPlayback()
		m.MediaDuration = int(v.GetSeconds())
		m.Body = v.GetCaption()
		m.MediaMIME = v.GetMimetype()
		m.MediaSize = int64(v.GetFileLength())
		applyContext(&m, v.GetContextInfo())
	case msg.GetAudioMessage() != nil:
		v := msg.GetAudioMessage()
		m.Kind = "audio"
		m.MediaMIME = v.GetMimetype()
		m.MediaSize = int64(v.GetFileLength())
		m.MediaDuration = int(v.GetSeconds())
		// The sender's client recorded these amplitude bars, so the waveform
		// shown is the real shape of the recording and needs no decoding here.
		for _, bar := range v.GetWaveform() {
			m.AudioWaveform = append(m.AudioWaveform, int(bar))
		}
		applyContext(&m, v.GetContextInfo())
	case msg.GetDocumentMessage() != nil:
		v := msg.GetDocumentMessage()
		m.Kind = "document"
		m.Body = v.GetCaption()
		m.MediaMIME = v.GetMimetype()
		m.MediaName = v.GetFileName()
		m.MediaSize = int64(v.GetFileLength())
		applyContext(&m, v.GetContextInfo())
	case msg.GetStickerMessage() != nil:
		v := msg.GetStickerMessage()
		m.Kind = "sticker"
		m.MediaMIME = v.GetMimetype()
		m.MediaSize = int64(v.GetFileLength())
		applyContext(&m, v.GetContextInfo())
	case msg.GetContactMessage() != nil:
		v := msg.GetContactMessage()
		m.Kind = "contact"
		m.ContactName = firstNonEmpty(v.GetDisplayName(), nameFromVCard(v.GetVcard()), "Contact")
		m.ContactPhone = phoneFromVCard(v.GetVcard())
		m.ContactCount = 1
		m.Body = m.ContactName
		applyContext(&m, v.GetContextInfo())
	case msg.GetContactsArrayMessage() != nil:
		v := msg.GetContactsArrayMessage()
		m.Kind = "contact"
		m.ContactCount = len(v.GetContacts())
		m.ContactName = firstNonEmpty(v.GetDisplayName(), "Contacts")
		if first := v.GetContacts(); len(first) > 0 {
			m.ContactName = firstNonEmpty(first[0].GetDisplayName(), nameFromVCard(first[0].GetVcard()), m.ContactName)
			m.ContactPhone = phoneFromVCard(first[0].GetVcard())
		}
		m.Body = m.ContactName
		applyContext(&m, v.GetContextInfo())
	case msg.GetLocationMessage() != nil:
		v := msg.GetLocationMessage()
		m.Kind = "location"
		m.Latitude = v.GetDegreesLatitude()
		m.Longitude = v.GetDegreesLongitude()
		m.Body = firstNonEmpty(v.GetName(), v.GetAddress(), "Location")
		applyContext(&m, v.GetContextInfo())
	case msg.GetLiveLocationMessage() != nil:
		v := msg.GetLiveLocationMessage()
		m.Kind = "location"
		m.Latitude = v.GetDegreesLatitude()
		m.Longitude = v.GetDegreesLongitude()
		m.Body = firstNonEmpty(v.GetCaption(), "Live location")
		applyContext(&m, v.GetContextInfo())
	case firstNonNilPoll(msg) != nil:
		m.Kind = "poll"
		m.Body = firstNonEmpty(firstNonNilPoll(msg).GetName(), "Poll")
	case msg.GetEventMessage() != nil:
		m.Kind = "event"
		m.Body = firstNonEmpty(msg.GetEventMessage().GetName(), "Event")
		applyContext(&m, msg.GetEventMessage().GetContextInfo())
	case msg.GetReactionMessage() != nil:
		v := msg.GetReactionMessage()
		m.Kind = "reaction"
		m.Body = v.GetText()
		m.ReplyTo = v.GetKey().GetID()
	case msg.GetConditionalRevealMessage() != nil:
		// A scheduled message. WhatsApp sends it when the sender schedules it,
		// locked with a key the server hands out at the scheduled time, and this
		// version of whatsmeow drops that key (tulir/whatsmeow#1402 adds it). The
		// words cannot be read here, but dropping the message left the chat with
		// no sign that anyone had written, so it is kept as a marker instead.
		m.Kind = "scheduled"
	case msg.GetProtocolMessage() != nil:
		// A protocol message is machinery: an ephemeral-timer change, a history
		// notification, a key share. Only a revocation is something a reader
		// sees. The rest used to be stored as an empty "system" message, which
		// drew a bubble with nothing in it but a clock.
		if msg.GetProtocolMessage().GetType() == waE2E.ProtocolMessage_REVOKE {
			m.Kind = "system"
			m.Revoked = true
			m.ReplyTo = msg.GetProtocolMessage().GetKey().GetID()
		}
	}
	// A question with tappable answers, in any of the four shapes WhatsApp has
	// for one. It is read after the switch rather than inside it so that the
	// kinds above keep whatever they already decided: an interactive message
	// can carry a picture or a document as well as the question, and the
	// reader must get both rather than one of them. Only a message the switch
	// could make nothing of becomes text here, which is what a question with
	// buttons under it is.
	if text, prompt, ok := promptFromMessage(msg); ok {
		m.Prompt = prompt
		if m.Kind == "" {
			m.Kind = "text"
			m.Body = text
		} else if m.Body == "" {
			m.Body = text
		}
		applyContext(&m, promptContext(msg))
	} else if text := businessText(msg); text != "" {
		if m.Kind == "" {
			m.Kind = "text"
			m.Body = text
		} else if m.Body == "" {
			m.Body = text
		}
		applyContext(&m, promptContext(msg))
	}
	if m.Kind == "" {
		// Key distribution and other transport-only envelopes aren't visible
		// chat messages. Keeping them created blank bubbles and generic previews.
		return model.Message{}
	}
	return m
}

// transportOnlyMessageFields carry no visible message. A message made only of
// these is machinery rather than something this client failed to read, so it
// stays out of the log instead of filling it on every key exchange.
var transportOnlyMessageFields = map[string]bool{
	"senderKeyDistributionMessage": true,
	"messageContextInfo":           true,
	"protocolMessage":              true,
}

// reportUnmappedMessage says what arrived when a received message maps to
// nothing this client can show. Such a message used to be dropped in silence,
// which is how a tapped button could be delivered, acknowledged to WhatsApp and
// then vanish with nothing in the log to show it had ever arrived. The field
// names are read off the message itself rather than listed here, so a shape
// nobody has seen yet still reports itself by name.
func (c *Client) reportUnmappedMessage(evt *waEvents.Message) {
	if evt == nil || evt.Message == nil || evt.Info.ID == "" {
		return
	}
	fields := setMessageFields(evt.Message)
	readable := false
	for _, field := range fields {
		if !transportOnlyMessageFields[field] {
			readable = true
		}
	}
	if !readable {
		return
	}
	carried := strings.Join(fields, ",")
	log.Printf("whatsapp: message %s in %s carries nothing this client can read: %s",
		evt.Info.ID, evt.Info.Chat, carried)
	c.emit(gateway.Event{Name: "message.unmapped", Data: map[string]string{
		"chat_jid": evt.Info.Chat.String(), "message_id": string(evt.Info.ID),
		"sender_jid": evt.Info.Sender.String(), "fields": carried,
	}})
}

// setMessageFields names the protobuf fields a message actually carries, in a
// fixed order so the report reads the same way twice.
func setMessageFields(msg *waE2E.Message) []string {
	var names []string
	msg.ProtoReflect().Range(func(field protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
		names = append(names, string(field.Name()))
		return true
	})
	sort.Strings(names)
	return names
}

// phoneFromVCard returns the first telephone number in a shared contact card.
// A vCard line looks like "TEL;type=CELL;waid=15551234567:+1 555 123 4567", so
// the number is whatever follows the last colon.
// vCardValue reads one property out of a contact card. A line is
// [group "."] name *(";" parameter) ":" value, and WhatsApp's own phone
// clients write the grouped form - item1.TEL;waid=573000000000:+57 300 0000000
// - which a reader matching the first letters of the line skips. A shared
// contact then arrived with no number: nothing to show under the name, and
// nothing for the Message button to dial, so the card sat there dead.
//
// A long line may be folded onto the next one with a leading space or tab, and
// a parameter may hold a quoted string with a colon in it, so the value starts
// at the first colon outside quotes rather than at the first or last one.
func vCardValue(card, property string) string {
	unfolded := strings.NewReplacer("\r\n ", "", "\r\n\t", "", "\n ", "", "\n\t", "").Replace(card)
	for _, line := range strings.Split(unfolded, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		colon, quoted := -1, false
		for i, char := range line {
			if char == '"' {
				quoted = !quoted
			} else if char == ':' && !quoted {
				colon = i
				break
			}
		}
		if colon < 0 || colon+1 >= len(line) {
			continue
		}
		name := line[:colon]
		if semicolon := strings.IndexByte(name, ';'); semicolon >= 0 {
			name = name[:semicolon]
		}
		// Only a dot before the parameters is a group: a parameter's value may
		// hold one of its own.
		if dot := strings.IndexByte(name, '.'); dot >= 0 {
			name = name[dot+1:]
		}
		if !strings.EqualFold(name, property) {
			continue
		}
		// A card may give the number as a tel: URI rather than bare digits.
		value := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line[colon+1:]), "tel:"))
		if value != "" {
			return value
		}
	}
	return ""
}

func phoneFromVCard(card string) string {
	return vCardValue(card, "TEL")
}

// nameFromVCard reads the formatted name a contact card carries.
func nameFromVCard(card string) string {
	return vCardValue(card, "FN")
}

func firstNonNilPoll(msg *waE2E.Message) *waE2E.PollCreationMessage {
	for _, poll := range []*waE2E.PollCreationMessage{
		msg.GetPollCreationMessage(), msg.GetPollCreationMessageV2(), msg.GetPollCreationMessageV3(),
		msg.GetPollCreationMessageV5(), msg.GetPollCreationMessageV6(),
	} {
		if poll != nil {
			return poll
		}
	}
	return nil
}

// applyLinkPreview copies the preview the sender's client resolved when the
// message was written. Nothing is fetched here, so opening a conversation
// never contacts the sites that were linked.
func applyLinkPreview(m *model.Message, v *waE2E.ExtendedTextMessage) {
	url := strings.TrimSpace(v.GetMatchedText())
	if url == "" {
		return
	}
	m.LinkURL = url
	m.LinkTitle = strings.TrimSpace(v.GetTitle())
	m.LinkDescription = strings.TrimSpace(v.GetDescription())
}

// quotedPreview describes the copy of the quoted message WhatsApp attaches to
// a reply. It is the only description available when the quoted message itself
// is older than this device's history.
func quotedPreview(msg *waE2E.Message) string {
	if isViewOnce(msg) {
		return "View once message"
	}
	if msg == nil {
		return ""
	}
	switch {
	case strings.TrimSpace(msg.GetConversation()) != "":
		return strings.TrimSpace(msg.GetConversation())
	case msg.GetExtendedTextMessage() != nil:
		return strings.TrimSpace(msg.GetExtendedTextMessage().GetText())
	case msg.GetImageMessage() != nil:
		return firstNonEmpty(strings.TrimSpace(msg.GetImageMessage().GetCaption()), "Image")
	case msg.GetVideoMessage() != nil:
		return firstNonEmpty(strings.TrimSpace(msg.GetVideoMessage().GetCaption()), "Video")
	case msg.GetAudioMessage() != nil:
		return "Audio"
	case msg.GetDocumentMessage() != nil:
		return firstNonEmpty(strings.TrimSpace(msg.GetDocumentMessage().GetFileName()), "Document")
	case msg.GetStickerMessage() != nil:
		return "Sticker"
	case msg.GetContactMessage() != nil:
		return firstNonEmpty(strings.TrimSpace(msg.GetContactMessage().GetDisplayName()), "Contact")
	case msg.GetLocationMessage() != nil:
		return firstNonEmpty(strings.TrimSpace(msg.GetLocationMessage().GetName()), "Location")
	}
	return ""
}

func applyContext(m *model.Message, ctx *waE2E.ContextInfo) {
	if ctx != nil {
		for _, jid := range ctx.GetMentionedJID() {
			if len(m.Mentions) >= 128 {
				break
			}
			mention, err := model.NormalizeMentions(m.ChatJID, m.Body, []model.Mention{{JID: jid}})
			if err == nil {
				m.Mentions = append(m.Mentions, mention...)
			}
		}
		m.ReplyTo = ctx.GetStanzaID()
		if remote := ctx.GetRemoteJID(); remote != "" && remote != m.ChatJID {
			m.ReplyChatJID = remote
		}
		// A reply carries its own copy of what it answers, which is what the
		// preview shows until - and unless - the quoted message itself is
		// found in this device's history.
		withQuotedCopy(m, ctx)
		// A forward chain carries its length in the context. WhatsApp marks
		// the message as forwarded without a score for the first hop, so the
		// flag alone still has to count as one.
		m.ForwardingScore = int(ctx.GetForwardingScore())
		if ctx.GetIsForwarded() && m.ForwardingScore < 1 {
			m.ForwardingScore = 1
		}
	}
}
func downloadableFromMessage(msg *waE2E.Message) whatsmeow.DownloadableMessage {
	if msg == nil || isViewOnce(msg) {
		return nil
	}
	switch {
	case msg.GetImageMessage() != nil:
		return msg.GetImageMessage()
	case msg.GetVideoMessage() != nil:
		return msg.GetVideoMessage()
	case msg.GetAudioMessage() != nil:
		return msg.GetAudioMessage()
	case msg.GetDocumentMessage() != nil:
		return msg.GetDocumentMessage()
	case msg.GetStickerMessage() != nil:
		return msg.GetStickerMessage()
	}
	return nil
}
func safeName(s string) string {
	r := strings.NewReplacer("/", "_", "\\", "_", "@", "_", ":", "_")
	return r.Replace(s)
}
func extensionForMIME(m string) string {
	if exts, _ := mimeExtensions(m); len(exts) > 0 {
		return exts[0]
	}
	return ""
}
func mimeExtensions(m string) ([]string, error) { return mime.ExtensionsByType(m) }

// accountName is how a logout notification names the account: its own name,
// else its phone number.
func accountName(status model.ConnectionStatus) string {
	if name := strings.TrimSpace(status.UserName); name != "" {
		return name
	}
	if jid, err := types.ParseJID(status.UserJID); err == nil && jid.User != "" {
		return "+" + jid.User
	}
	return "this profile"
}

func displayJID(jid string) string {
	if i := strings.IndexByte(jid, '@'); i > 0 {
		return jid[:i]
	}
	return jid
}

func normalizeMuteTime(value uint64) int64 {
	if value == 0 {
		return 0
	}
	if value > math.MaxInt64 {
		return math.MaxInt64
	}
	result := int64(value)
	if result < 1_000_000_000_000 {
		result *= 1000
	}
	return result
}
