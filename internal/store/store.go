package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/shukiv/whatsappgo/internal/model"
)

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	dsn := "file:" + path + separator + "_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func OpenMemory() (*Store, error) {
	return Open("file:whatsappgo-test?mode=memory&cache=shared")
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate(ctx context.Context) error {
	const schema = `
CREATE TABLE IF NOT EXISTS chats (
  jid TEXT PRIMARY KEY,
  title TEXT NOT NULL DEFAULT '',
  local_title TEXT NOT NULL DEFAULT '',
  avatar_path TEXT NOT NULL DEFAULT '',
  last_message_id TEXT NOT NULL DEFAULT '',
  last_message_at INTEGER NOT NULL DEFAULT 0,
  last_message_preview TEXT NOT NULL DEFAULT '',
  unread_count INTEGER NOT NULL DEFAULT 0,
  read_through_at INTEGER NOT NULL DEFAULT 0,
  muted_until INTEGER NOT NULL DEFAULT 0,
  pinned INTEGER NOT NULL DEFAULT 0,
  pinned_at INTEGER NOT NULL DEFAULT 0,
  pin_action_at INTEGER NOT NULL DEFAULT 0,
  favorite INTEGER NOT NULL DEFAULT 0,
  archived INTEGER NOT NULL DEFAULT 0,
  is_group INTEGER NOT NULL DEFAULT 0,
  last_seen INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS chat_aliases (
  alias_jid TEXT PRIMARY KEY,
  canonical_jid TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_chat_aliases_canonical ON chat_aliases(canonical_jid);
CREATE TABLE IF NOT EXISTS messages (
  id TEXT NOT NULL,
  chat_jid TEXT NOT NULL,
  sender_jid TEXT NOT NULL DEFAULT '',
  sender_name TEXT NOT NULL DEFAULT '',
  timestamp INTEGER NOT NULL,
  kind TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  from_me INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'received',
  delivered_at INTEGER NOT NULL DEFAULT 0,
  read_at INTEGER NOT NULL DEFAULT 0,
  played_at INTEGER NOT NULL DEFAULT 0,
  reply_to TEXT NOT NULL DEFAULT '',
  edited INTEGER NOT NULL DEFAULT 0,
  revoked INTEGER NOT NULL DEFAULT 0,
  media_mime TEXT NOT NULL DEFAULT '',
  media_name TEXT NOT NULL DEFAULT '',
  media_path TEXT NOT NULL DEFAULT '',
  media_thumbnail TEXT NOT NULL DEFAULT '',
  media_size INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (chat_jid, id),
  FOREIGN KEY (chat_jid) REFERENCES chats(jid) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_messages_chat_time ON messages(chat_jid, timestamp DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_messages_body ON messages(body) WHERE body <> '';
CREATE INDEX IF NOT EXISTS idx_messages_sender ON messages(sender_jid);
CREATE TABLE IF NOT EXISTS media_payloads (
  chat_jid TEXT NOT NULL,
  message_id TEXT NOT NULL,
  payload BLOB NOT NULL,
  PRIMARY KEY (chat_jid, message_id),
  FOREIGN KEY (chat_jid, message_id) REFERENCES messages(chat_jid, id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS reactions (
  chat_jid TEXT NOT NULL,
  message_id TEXT NOT NULL,
  sender_jid TEXT NOT NULL,
  emoji TEXT NOT NULL,
  timestamp INTEGER NOT NULL,
  PRIMARY KEY (chat_jid, message_id, sender_jid),
  FOREIGN KEY (chat_jid, message_id) REFERENCES messages(chat_jid, id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS poll_votes (
 chat_jid TEXT NOT NULL REFERENCES chats(jid) ON DELETE CASCADE,
 poll_id TEXT NOT NULL, sender TEXT NOT NULL, timestamp INTEGER NOT NULL,
 pending INTEGER NOT NULL, data BLOB NOT NULL,
 PRIMARY KEY(chat_jid,poll_id,sender)
);
CREATE TRIGGER IF NOT EXISTS delete_poll_votes AFTER DELETE ON messages BEGIN
 DELETE FROM poll_votes WHERE chat_jid=OLD.chat_jid AND poll_id=OLD.id;
END;
CREATE TRIGGER IF NOT EXISTS revoke_poll_votes AFTER UPDATE OF revoked,kind ON messages
 WHEN NEW.revoked=1 OR NEW.kind='view_once' BEGIN
 DELETE FROM poll_votes WHERE chat_jid=NEW.chat_jid AND poll_id=NEW.id;
END;
CREATE TABLE IF NOT EXISTS prompt_choices (
  chat_jid TEXT NOT NULL,
  message_id TEXT NOT NULL,
  choice_id TEXT NOT NULL,
  PRIMARY KEY (chat_jid, message_id, choice_id),
  FOREIGN KEY (chat_jid) REFERENCES chats(jid) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS message_revisions (
  chat_jid TEXT NOT NULL,
  message_id TEXT NOT NULL,
  revision INTEGER NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT '',
  recorded_at INTEGER NOT NULL DEFAULT 0,
  reason TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (chat_jid, message_id, revision),
  FOREIGN KEY (chat_jid) REFERENCES chats(jid) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS message_receipts (
  chat_jid TEXT NOT NULL,
  message_id TEXT NOT NULL,
  participant_jid TEXT NOT NULL,
  delivered_at INTEGER NOT NULL DEFAULT 0,
  read_at INTEGER NOT NULL DEFAULT 0,
  played_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (chat_jid, message_id, participant_jid),
  FOREIGN KEY (chat_jid) REFERENCES chats(jid) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS message_pins (
  chat_jid TEXT PRIMARY KEY,
  message_id TEXT NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS call_logs (
  id TEXT PRIMARY KEY,
  peer_jid TEXT NOT NULL DEFAULT '',
  timestamp INTEGER NOT NULL,
  duration INTEGER NOT NULL DEFAULT 0,
  incoming INTEGER NOT NULL DEFAULT 0,
  video INTEGER NOT NULL DEFAULT 0,
  result TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_call_logs_time ON call_logs(timestamp DESC, id DESC);
CREATE TABLE IF NOT EXISTS labels (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL DEFAULT '',
  color INTEGER NOT NULL DEFAULT 0,
  deleted INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS chat_labels (
  label_id TEXT NOT NULL,
  chat_jid TEXT NOT NULL,
  PRIMARY KEY (label_id, chat_jid)
);
CREATE INDEX IF NOT EXISTS idx_chat_labels_chat ON chat_labels(chat_jid);
CREATE TABLE IF NOT EXISTS scheduled_messages (
  id TEXT PRIMARY KEY,
  chat_jid TEXT NOT NULL,
  text TEXT NOT NULL,
  send_at INTEGER NOT NULL,
  created_at INTEGER NOT NULL,
  sent_at INTEGER NOT NULL DEFAULT 0,
  message_id TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_scheduled_due ON scheduled_messages(sent_at, send_at);
CREATE TABLE IF NOT EXISTS metadata (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);`
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return err
	}
	// Existing profiles predate chat filters and link previews. Keep migrations
	// additive so their message history and device identity remain untouched.
	// -1 marks a list stored before its kind was kept; see HasUntypedLabels.
	if err := s.ensureColumn(ctx, "labels", "list_type", "INTEGER NOT NULL DEFAULT -1"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "labels", "inactive", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "chats", "disappearing_seconds", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	// When the timer was set, in Unix seconds as WhatsApp stamps it; 0 when
	// unknown. A setting older than the kept one does not replace it.
	if err := s.ensureColumn(ctx, "chats", "disappearing_set_at", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "chats", "favorite", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "chats", "pinned_at", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "chats", "pin_action_at", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "chats", "read_through_at", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "chats", "local_title", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "chats", "last_seen", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	for _, column := range []string{"link_url", "link_title", "link_description", "link_thumbnail", "mentions", "prompt"} {
		if err := s.ensureColumn(ctx, "messages", column, "TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
	}
	// WhatsApp's own hash of the media file. The same sticker sent twenty
	// times is twenty messages, and the sticker picker is a list of stickers,
	// not of messages: without an identity for the file there is no way to
	// show each one once. It is recorded only where it is used, which today
	// means stickers.
	if err := s.ensureColumn(ctx, "messages", "media_sha", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx,
		`CREATE INDEX IF NOT EXISTS idx_messages_media_sha ON messages(media_sha) WHERE media_sha <> ''`); err != nil {
		return err
	}
	// A timer-change notice's new timer, in seconds (0 turned it off).
	if err := s.ensureColumn(ctx, "messages", "timer_seconds", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	// A reply's own copy of what it quotes, and who wrote that: shown when
	// the quoted message is not in this chat here (a private reply to a
	// group's message, a status, or history not loaded).
	for _, column := range []string{"reply_copy", "reply_copy_sender", "reply_copy_chat"} {
		if err := s.ensureColumn(ctx, "messages", column, "TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
	}
	if err := s.ensureColumn(ctx, "messages", "media_duration", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn(ctx, "messages", "audio_waveform", "BLOB"); err != nil {
		return err
	}
	for _, column := range []string{"delivered_at", "read_at", "played_at", "starred", "forwarding_score", "gif_playback", "reply_view_once"} {
		if err := s.ensureColumn(ctx, "messages", column, "INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	for _, column := range []string{"contact_name", "contact_phone"} {
		if err := s.ensureColumn(ctx, "messages", column, "TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
	}
	if err := s.ensureColumn(ctx, "messages", "contact_count", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	for _, column := range []string{"latitude", "longitude"} {
		if err := s.ensureColumn(ctx, "messages", column, "REAL NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	if err := s.repairHistoricalUnreadReplay(ctx); err != nil {
		return err
	}
	return s.backfillGroupSenderNames(ctx)
}

const groupSenderNameBackfillKey = "group_sender_name_backfill_v1"

// backfillGroupSenderNames labels group messages that were stored before the
// sender name was resolved. History sync often omits the push name, which left
// every synced group bubble without the name WhatsApp Web always shows. Names
// already known elsewhere are copied in: first from another message by the same
// sender, then from that sender's own conversation title. Anything still
// unknown is left empty for the client to render as a number.
func (s *Store) backfillGroupSenderNames(ctx context.Context) error {
	if done, ok, err := s.Metadata(ctx, groupSenderNameBackfillKey); err != nil {
		return err
	} else if ok && done == "1" {
		return nil
	}
	// Both passes join against a prepared set rather than running a subquery
	// per row: the correlated form was quadratic and blew the store's open
	// deadline on a real history.
	statements := []string{
		`UPDATE messages SET sender_name=names.name
		 FROM (SELECT sender_jid AS jid, MIN(TRIM(sender_name)) AS name FROM messages
		       WHERE from_me=0 AND TRIM(sender_name)<>'' GROUP BY sender_jid) AS names
		 WHERE messages.sender_jid=names.jid AND names.name<>''
		   AND messages.from_me=0 AND TRIM(messages.sender_name)=''
		   AND messages.chat_jid LIKE '%@g.us'`,
		`UPDATE messages SET sender_name=TRIM(c.title)
		 FROM chats c
		 WHERE c.jid=messages.sender_jid AND TRIM(c.title)<>''
		   AND messages.from_me=0 AND TRIM(messages.sender_name)=''
		   AND messages.chat_jid LIKE '%@g.us'`,
	}
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return s.SetMetadata(ctx, groupSenderNameBackfillKey, "1")
}

const unreadReplayRepairMetadataKey = "unread_full_sync_repair_v1"

// v5 of the chat-settings backfill treated historical markChatAsRead app-state
// entries as the current unread list. WhatsApp replays the last explicit action
// there, even if a chat was later read normally, so that migration could create
// stale badges and synthetic read boundaries. Clear that derived cache once;
// missed messages and receipts are replayed by WhatsApp after connection and
// rebuild the live unread state.
func (s *Store) repairHistoricalUnreadReplay(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var repaired, affected bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM metadata WHERE key=?)`, unreadReplayRepairMetadataKey).Scan(&repaired); err != nil {
		return err
	}
	if repaired {
		return tx.Commit()
	}
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM metadata WHERE key='chat_settings_app_state_backfill_v5')`).Scan(&affected); err != nil {
		return err
	}
	if affected {
		if _, err := tx.ExecContext(ctx, `UPDATE chats SET unread_count=0,read_through_at=0`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE messages SET status='received' WHERE from_me=0 AND status IN ('read','played')`); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO metadata(key,value) VALUES(?,?)`, unreadReplayRepairMetadataKey, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

// packWaveform stores the amplitude bars compactly. Each bar is a percentage,
// so one byte each is enough.
func packWaveform(bars []int) []byte {
	if len(bars) == 0 {
		return nil
	}
	packed := make([]byte, 0, len(bars))
	for _, bar := range bars {
		if bar < 0 {
			bar = 0
		}
		if bar > 100 {
			bar = 100
		}
		packed = append(packed, byte(bar))
	}
	return packed
}

func unpackWaveform(packed []byte) []int {
	if len(packed) == 0 {
		return nil
	}
	bars := make([]int, 0, len(packed))
	for _, value := range packed {
		bars = append(bars, int(value))
	}
	return bars
}

// ensureColumn adds a column when an older profile database lacks it.
func (s *Store) ensureColumn(ctx context.Context, table, column, definition string) error {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	// The table and column names are constants in this file, never user input.
	_, err = s.db.ExecContext(ctx, `ALTER TABLE `+table+` ADD COLUMN `+column+` `+definition)
	return err
}

func (s *Store) canonicalChatJID(ctx context.Context, jid string) string {
	if jid == "" {
		return jid
	}
	var canonical string
	if err := s.db.QueryRowContext(ctx, `SELECT canonical_jid FROM chat_aliases WHERE alias_jid=?`, jid).Scan(&canonical); err == nil && canonical != "" {
		return canonical
	}
	return jid
}

// CanonicalChatJID resolves a phone-number or device-address alias to the
// conversation key used by the desktop.
func (s *Store) CanonicalChatJID(ctx context.Context, jid string) string {
	return s.canonicalChatJID(ctx, jid)
}

// ChatIdentityJIDs includes historical keys used by the separate attachment
// archive. Keeping these aliases lets already-merged profiles recover old bytes
// without copying or rewriting their media database.
func (s *Store) ChatIdentityJIDs(ctx context.Context, jid string) ([]string, error) {
	canonical := s.canonicalChatJID(ctx, jid)
	rows, err := s.db.QueryContext(ctx, `SELECT alias_jid FROM chat_aliases WHERE canonical_jid=? ORDER BY alias_jid`, canonical)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jids := []string{canonical}
	for rows.Next() {
		var alias string
		if err := rows.Scan(&alias); err != nil {
			return nil, err
		}
		if alias != canonical {
			jids = append(jids, alias)
		}
	}
	return jids, rows.Err()
}

// LinkChatAliases consolidates WhatsApp's privacy-preserving LID and legacy
// phone-number JID into one local conversation without deleting history.
func (s *Store) LinkChatAliases(ctx context.Context, canonicalJID, aliasJID string) error {
	canonicalJID = strings.TrimSpace(canonicalJID)
	aliasJID = strings.TrimSpace(aliasJID)
	if canonicalJID == "" || aliasJID == "" || canonicalJID == aliasJID {
		return nil
	}
	if s.canonicalChatJID(ctx, aliasJID) == canonicalJID {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO chats
	 (jid,title,local_title,avatar_path,last_message_id,last_message_at,last_message_preview,unread_count,read_through_at,muted_until,pinned,pinned_at,pin_action_at,favorite,archived,is_group,last_seen,disappearing_seconds,disappearing_set_at)
	 SELECT ?,title,local_title,avatar_path,last_message_id,last_message_at,last_message_preview,unread_count,read_through_at,muted_until,pinned,pinned_at,pin_action_at,favorite,archived,is_group,last_seen,disappearing_seconds,disappearing_set_at
	 FROM chats WHERE jid=? ON CONFLICT(jid) DO NOTHING`, canonicalJID, aliasJID); err != nil {
		return err
	}
	if err := mergeChatPinState(ctx, tx, canonicalJID, aliasJID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE chats SET
	 title=CASE WHEN title='' THEN COALESCE((SELECT NULLIF(title,'') FROM chats WHERE jid=?),'') ELSE title END,
	 local_title=CASE WHEN local_title='' THEN COALESCE((SELECT NULLIF(local_title,'') FROM chats WHERE jid=?),'') ELSE local_title END,
	 avatar_path=CASE WHEN avatar_path='' THEN COALESCE((SELECT NULLIF(avatar_path,'') FROM chats WHERE jid=?),'') ELSE avatar_path END,
	 last_message_id=CASE WHEN COALESCE((SELECT last_message_at FROM chats WHERE jid=?),0)>last_message_at THEN COALESCE((SELECT last_message_id FROM chats WHERE jid=?),'') ELSE last_message_id END,
	 last_message_preview=CASE WHEN COALESCE((SELECT last_message_at FROM chats WHERE jid=?),0)>last_message_at THEN COALESCE((SELECT last_message_preview FROM chats WHERE jid=?),'') ELSE last_message_preview END,
	 last_message_at=MAX(last_message_at,COALESCE((SELECT last_message_at FROM chats WHERE jid=?),0)),
	 unread_count=MAX(unread_count,COALESCE((SELECT unread_count FROM chats WHERE jid=?),0)),
	 read_through_at=MAX(read_through_at,COALESCE((SELECT read_through_at FROM chats WHERE jid=?),0)),
	 muted_until=MAX(muted_until,COALESCE((SELECT muted_until FROM chats WHERE jid=?),0)),
	 favorite=MAX(favorite,COALESCE((SELECT favorite FROM chats WHERE jid=?),0)),
	 disappearing_seconds=CASE WHEN COALESCE((SELECT disappearing_set_at FROM chats WHERE jid=?),0)>disappearing_set_at
	  OR (disappearing_set_at=0 AND disappearing_seconds=0)
	  THEN COALESCE((SELECT disappearing_seconds FROM chats WHERE jid=?),disappearing_seconds) ELSE disappearing_seconds END,
	 disappearing_set_at=MAX(disappearing_set_at,COALESCE((SELECT disappearing_set_at FROM chats WHERE jid=?),0)),
	 archived=MIN(archived,COALESCE((SELECT archived FROM chats WHERE jid=?),archived)),
	 is_group=MAX(is_group,COALESCE((SELECT is_group FROM chats WHERE jid=?),0)),
	 last_seen=MAX(last_seen,COALESCE((SELECT last_seen FROM chats WHERE jid=?),0))
	 WHERE jid=?`, aliasJID, aliasJID, aliasJID, aliasJID, aliasJID, aliasJID, aliasJID,
		aliasJID, aliasJID, aliasJID, aliasJID, aliasJID, aliasJID, aliasJID, aliasJID, aliasJID, aliasJID, aliasJID, canonicalJID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, mergeAliasMessagesSQL, canonicalJID, aliasJID); err != nil {
		return err
	}
	// Quote copies name their chat by the address they were stored under;
	// they follow the merge, and a deletion already known there reaches them.
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET reply_copy_chat=? WHERE reply_copy_chat=?`, canonicalJID, aliasJID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET reply_copy=? WHERE reply_copy<>'' AND reply_copy_chat=?
 AND reply_to IN (SELECT id FROM messages WHERE chat_jid=? AND revoked=1)`, replyCopyDeleted, canonicalJID, canonicalJID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO media_payloads(chat_jid,message_id,payload)
	 SELECT ?,message_id,payload FROM media_payloads WHERE chat_jid=?`, canonicalJID, aliasJID); err != nil {
		return err
	}
	if err := redactViewOnceTx(ctx, tx, canonicalJID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO poll_votes(chat_jid,poll_id,sender,timestamp,pending,data)
 SELECT ?,poll_id,sender,timestamp,pending,data FROM poll_votes AS v WHERE chat_jid=?
 AND NOT EXISTS(SELECT 1 FROM messages WHERE chat_jid=? AND id=v.poll_id AND (revoked=1 OR kind='view_once'))
 ON CONFLICT(chat_jid,poll_id,sender) DO UPDATE SET timestamp=excluded.timestamp,pending=excluded.pending,data=excluded.data
 WHERE excluded.timestamp>poll_votes.timestamp OR (excluded.timestamp=poll_votes.timestamp AND poll_votes.pending=1 AND excluded.pending=0)`, canonicalJID, aliasJID, canonicalJID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO reactions(chat_jid,message_id,sender_jid,emoji,timestamp)
	 SELECT ?,message_id,sender_jid,emoji,timestamp FROM reactions WHERE chat_jid=?`, canonicalJID, aliasJID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO message_pins(chat_jid,message_id,expires_at)
	 SELECT ?,message_id,expires_at FROM message_pins WHERE chat_jid=?
	 ON CONFLICT(chat_jid) DO UPDATE SET message_id=excluded.message_id,expires_at=excluded.expires_at
	 WHERE excluded.expires_at>message_pins.expires_at`, canonicalJID, aliasJID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM message_pins WHERE chat_jid=?`, aliasJID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM chats WHERE jid=?`, aliasJID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE chat_aliases SET canonical_jid=? WHERE canonical_jid=?`, canonicalJID, aliasJID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO chat_aliases(alias_jid,canonical_jid) VALUES(?,?)
	 ON CONFLICT(alias_jid) DO UPDATE SET canonical_jid=excluded.canonical_jid`, aliasJID, canonicalJID); err != nil {
		return err
	}
	return tx.Commit()
}

// Duplicate identities can hold different revisions of one message. Deletions
// win in either direction; an edited copy wins over unedited history, and its
// link card travels with that revision. Other metadata fills gaps instead of
// being discarded by INSERT OR IGNORE before the alias chat is removed.
const mergeAliasMessagesSQL = `INSERT INTO messages
 (id,chat_jid,sender_jid,sender_name,timestamp,kind,body,from_me,status,reply_to,edited,revoked,
 media_mime,media_name,media_path,media_thumbnail,media_size,delivered_at,read_at,played_at,
 link_url,link_title,link_description,link_thumbnail,media_duration,audio_waveform,starred,
 forwarding_score,contact_name,contact_phone,contact_count,latitude,longitude,gif_playback,reply_view_once,mentions,prompt,timer_seconds,
 reply_copy,reply_copy_sender,reply_copy_chat)
 SELECT id,?,sender_jid,sender_name,timestamp,kind,body,from_me,status,reply_to,edited,revoked,
 media_mime,media_name,media_path,media_thumbnail,media_size,delivered_at,read_at,played_at,
 link_url,link_title,link_description,link_thumbnail,media_duration,audio_waveform,starred,
 forwarding_score,contact_name,contact_phone,contact_count,latitude,longitude,gif_playback,reply_view_once,mentions,prompt,timer_seconds,
 reply_copy,reply_copy_sender,reply_copy_chat
 FROM messages WHERE chat_jid=?
 ON CONFLICT(chat_jid,id) DO UPDATE SET
 sender_jid=COALESCE(NULLIF(messages.sender_jid,''),excluded.sender_jid),
 sender_name=COALESCE(NULLIF(messages.sender_name,''),excluded.sender_name),
 kind=CASE WHEN messages.kind='view_once' OR excluded.kind='view_once' THEN 'view_once'
   WHEN messages.revoked OR excluded.revoked THEN 'revoked'
   WHEN messages.kind IN ('','unknown') THEN excluded.kind ELSE messages.kind END,
 body=CASE WHEN messages.revoked OR excluded.revoked THEN ''
   WHEN messages.edited THEN messages.body WHEN excluded.edited THEN excluded.body
   ELSE COALESCE(NULLIF(messages.body,''),excluded.body) END,
 edited=MAX(messages.edited,excluded.edited),revoked=MAX(messages.revoked,excluded.revoked),
 mentions=CASE WHEN messages.revoked OR excluded.revoked OR messages.kind='view_once' OR excluded.kind='view_once' THEN ''
   WHEN messages.edited THEN messages.mentions WHEN excluded.edited THEN excluded.mentions
   WHEN messages.body='' THEN excluded.mentions
   WHEN messages.body=excluded.body THEN COALESCE(NULLIF(messages.mentions,''),excluded.mentions) ELSE messages.mentions END,
 -- A question's choices travel with it when two identities for one person are
 -- merged. Leaving them out here is how the same message would keep its text
 -- and lose its buttons.
 prompt=CASE WHEN messages.revoked OR excluded.revoked THEN ''
   ELSE COALESCE(NULLIF(messages.prompt,''),excluded.prompt) END,
 from_me=MAX(messages.from_me,excluded.from_me),
 status=CASE WHEN messages.status='played' OR excluded.status='played' THEN 'played'
   WHEN messages.status='read' OR excluded.status='read' THEN 'read'
   WHEN messages.status='delivered' OR excluded.status='delivered' THEN 'delivered'
   WHEN messages.status='sent' OR excluded.status='sent' THEN 'sent' ELSE messages.status END,
 reply_to=COALESCE(NULLIF(messages.reply_to,''),excluded.reply_to),
 reply_copy=CASE WHEN messages.reply_view_once OR excluded.reply_view_once THEN ''
   WHEN 'This message was deleted' IN (messages.reply_copy,excluded.reply_copy) THEN 'This message was deleted'
   ELSE COALESCE(NULLIF(messages.reply_copy,''),excluded.reply_copy) END,
 reply_copy_sender=CASE WHEN messages.reply_view_once OR excluded.reply_view_once THEN ''
   ELSE COALESCE(NULLIF(messages.reply_copy_sender,''),excluded.reply_copy_sender) END,
 reply_copy_chat=COALESCE(NULLIF(messages.reply_copy_chat,''),excluded.reply_copy_chat),
 media_mime=COALESCE(NULLIF(messages.media_mime,''),excluded.media_mime),
 media_name=COALESCE(NULLIF(messages.media_name,''),excluded.media_name),
 media_path=COALESCE(NULLIF(messages.media_path,''),excluded.media_path),
 media_thumbnail=COALESCE(NULLIF(messages.media_thumbnail,''),excluded.media_thumbnail),
 media_size=MAX(messages.media_size,excluded.media_size),
 media_duration=MAX(messages.media_duration,excluded.media_duration),
 timer_seconds=MAX(messages.timer_seconds,excluded.timer_seconds),
 gif_playback=MAX(messages.gif_playback,excluded.gif_playback),
 reply_view_once=MAX(messages.reply_view_once,excluded.reply_view_once),
 audio_waveform=COALESCE(messages.audio_waveform,excluded.audio_waveform),
 starred=MAX(messages.starred,excluded.starred),forwarding_score=MAX(messages.forwarding_score,excluded.forwarding_score),
 contact_name=COALESCE(NULLIF(messages.contact_name,''),excluded.contact_name),
 contact_phone=COALESCE(NULLIF(messages.contact_phone,''),excluded.contact_phone),
 contact_count=MAX(messages.contact_count,excluded.contact_count),
 latitude=CASE WHEN messages.latitude=0 AND messages.longitude=0 THEN excluded.latitude ELSE messages.latitude END,
 longitude=CASE WHEN messages.latitude=0 AND messages.longitude=0 THEN excluded.longitude ELSE messages.longitude END,
 delivered_at=CASE WHEN messages.delivered_at=0 THEN excluded.delivered_at WHEN excluded.delivered_at=0 THEN messages.delivered_at ELSE MIN(messages.delivered_at,excluded.delivered_at) END,
 read_at=CASE WHEN messages.read_at=0 THEN excluded.read_at WHEN excluded.read_at=0 THEN messages.read_at ELSE MIN(messages.read_at,excluded.read_at) END,
 played_at=CASE WHEN messages.played_at=0 THEN excluded.played_at WHEN excluded.played_at=0 THEN messages.played_at ELSE MIN(messages.played_at,excluded.played_at) END,
 link_url=CASE WHEN messages.revoked OR excluded.revoked THEN ''
   WHEN messages.edited>excluded.edited THEN messages.link_url WHEN excluded.edited>messages.edited THEN excluded.link_url
   WHEN messages.body='' AND messages.edited=0 THEN excluded.link_url
   WHEN messages.body=excluded.body THEN COALESCE(NULLIF(messages.link_url,''),excluded.link_url) ELSE messages.link_url END,
 link_title=CASE WHEN messages.revoked OR excluded.revoked THEN ''
   WHEN messages.edited>excluded.edited THEN messages.link_title WHEN excluded.edited>messages.edited THEN excluded.link_title
   WHEN (messages.body='' AND messages.edited=0) OR (messages.body=excluded.body AND messages.link_url='') THEN excluded.link_title
   WHEN messages.body=excluded.body AND messages.link_url=excluded.link_url THEN COALESCE(NULLIF(messages.link_title,''),excluded.link_title) ELSE messages.link_title END,
 link_description=CASE WHEN messages.revoked OR excluded.revoked THEN ''
   WHEN messages.edited>excluded.edited THEN messages.link_description WHEN excluded.edited>messages.edited THEN excluded.link_description
   WHEN (messages.body='' AND messages.edited=0) OR (messages.body=excluded.body AND messages.link_url='') THEN excluded.link_description
   WHEN messages.body=excluded.body AND messages.link_url=excluded.link_url THEN COALESCE(NULLIF(messages.link_description,''),excluded.link_description) ELSE messages.link_description END,
 link_thumbnail=CASE WHEN messages.revoked OR excluded.revoked THEN ''
   WHEN messages.edited>excluded.edited THEN messages.link_thumbnail WHEN excluded.edited>messages.edited THEN excluded.link_thumbnail
   WHEN (messages.body='' AND messages.edited=0) OR (messages.body=excluded.body AND messages.link_url='') THEN excluded.link_thumbnail
   WHEN messages.body=excluded.body AND messages.link_url=excluded.link_url THEN COALESCE(NULLIF(messages.link_thumbnail,''),excluded.link_thumbnail) ELSE messages.link_thumbnail END`

func (s *Store) UpsertMessage(ctx context.Context, msg model.Message, chatTitle string, incrementUnread bool) error {
	msg.ChatJID = s.canonicalChatJID(ctx, msg.ChatJID)
	if msg.Revoked {
		msg.Mentions = nil
	}
	// What a reply quotes, as it carried it, for when the quoted message is
	// not stored in this chat.
	var replyCopy, replyCopySender, replyCopyChat string
	if msg.ReplyTo != "" && !msg.ReplyViewOnce {
		replyCopy, replyCopySender = msg.ReplyPreview, msg.ReplySenderJID
		replyCopyChat = msg.ChatJID
		if msg.ReplyChatJID != "" {
			replyCopyChat = s.canonicalChatJID(ctx, msg.ReplyChatJID)
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	isGroup := strings.HasSuffix(msg.ChatJID, "@g.us")
	if replyCopy != "" {
		// What is already known of the quoted message wins over the copy:
		// deleted for everyone, or view-once.
		var quotedRevoked bool
		var quotedKind string
		if tx.QueryRowContext(ctx, `SELECT revoked,kind FROM messages WHERE chat_jid=? AND id=?`, replyCopyChat, msg.ReplyTo).
			Scan(&quotedRevoked, &quotedKind) == nil {
			switch {
			case quotedKind == "view_once":
				replyCopy, replyCopySender, msg.ReplyViewOnce = "", "", true
			case quotedRevoked:
				replyCopy = replyCopyDeleted
			}
		}
	}
	var alreadyExists bool
	var existingKind string
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM messages WHERE chat_jid=? AND id=?),
 COALESCE((SELECT kind FROM messages WHERE chat_jid=? AND id=?),'')`, msg.ChatJID, msg.ID, msg.ChatJID, msg.ID).Scan(&alreadyExists, &existingKind); err != nil {
		return err
	}
	// Protection is sticky across replays and history copies. It must not
	// depend on which device happened to supply the most recent payload.
	if msg.Kind == "view_once" || existingKind == "view_once" {
		msg = model.ViewOncePlaceholder(msg)
	}
	titleForInsert := chatTitle
	if titleForInsert == "" {
		titleForInsert = displayJID(msg.ChatJID)
	}
	unread := 0
	if incrementUnread && !msg.FromMe && !alreadyExists {
		unread = 1
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO chats
 (jid,title,last_message_id,last_message_at,last_message_preview,unread_count,is_group)
 VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(jid) DO UPDATE SET
  title=CASE WHEN ? AND (TRIM(chats.title)='' OR chats.title=substr(chats.jid,1,instr(chats.jid,'@')-1)) THEN excluded.title ELSE chats.title END,
  last_message_id=CASE WHEN excluded.last_message_at>=chats.last_message_at THEN excluded.last_message_id ELSE chats.last_message_id END,
  last_message_at=MAX(chats.last_message_at,excluded.last_message_at),
  last_message_preview=CASE WHEN excluded.last_message_at>=chats.last_message_at THEN excluded.last_message_preview ELSE chats.last_message_preview END,
	  unread_count=chats.unread_count+excluded.unread_count,
  is_group=excluded.is_group`,
		msg.ChatJID, titleForInsert, msg.ID, msg.Timestamp, preview(msg), unread, isGroup, chatTitle != "")
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO messages
	 (id,chat_jid,sender_jid,sender_name,timestamp,kind,body,from_me,status,reply_to,edited,revoked,media_mime,media_name,media_path,media_thumbnail,media_size,link_url,link_title,link_description,link_thumbnail,media_duration,audio_waveform,contact_name,contact_phone,contact_count,latitude,longitude,delivered_at,read_at,played_at,forwarding_score,gif_playback,reply_view_once,mentions,prompt,timer_seconds,reply_copy,reply_copy_sender,reply_copy_chat)
	 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(chat_jid,id) DO UPDATE SET
  sender_jid=excluded.sender_jid,sender_name=excluded.sender_name,timestamp=excluded.timestamp,
	  -- A deletion is a tombstone. History synchronisation redelivers the
	  -- original message, so an unguarded update here would restore the text
	  -- of a message the sender deleted for everyone.
	  kind=CASE WHEN messages.revoked=1 THEN messages.kind ELSE excluded.kind END,
	  -- An edit is newer than the copy history keeps. Redelivering the
	  -- original would otherwise put the text the sender replaced back on
	  -- screen, so a stored edit stands until another edit arrives.
	  body=CASE WHEN messages.revoked=1 THEN messages.body
	   WHEN messages.edited=1 AND excluded.edited=0 THEN messages.body
	   ELSE excluded.body END,
	  mentions=CASE WHEN messages.revoked OR excluded.revoked OR excluded.kind='view_once' THEN ''
	   WHEN messages.edited=1 AND excluded.edited=0 THEN messages.mentions
	   WHEN messages.body=excluded.body THEN COALESCE(NULLIF(messages.mentions,''),excluded.mentions)
	   ELSE excluded.mentions END,
	  -- A deleted message offers nothing, and history redelivering the
	  -- question must not put its buttons back under a message the sender
	  -- took away. Otherwise the stored choices stand unless new ones arrive,
	  -- since history sync carries the question without them.
	  prompt=CASE WHEN messages.revoked OR excluded.revoked THEN ''
	   ELSE COALESCE(NULLIF(excluded.prompt,''),messages.prompt) END,
	  from_me=excluded.from_me,
	  status=CASE
	   WHEN messages.status='played' THEN messages.status
	   WHEN messages.status='read' AND excluded.status IN ('sent','delivered','received') THEN messages.status
	   WHEN messages.status='delivered' AND excluded.status IN ('sent','received') THEN messages.status
	   ELSE excluded.status END,
  reply_to=excluded.reply_to,
  edited=CASE WHEN messages.edited=1 THEN 1 ELSE excluded.edited END,
  revoked=CASE WHEN messages.revoked=1 THEN 1 ELSE excluded.revoked END,
  media_mime=CASE WHEN excluded.media_mime<>'' THEN excluded.media_mime ELSE messages.media_mime END,
  media_name=CASE WHEN excluded.media_name<>'' THEN excluded.media_name ELSE messages.media_name END,
  -- A message that arrives again, for example through a history page, does not
  -- carry the local cache paths. Keeping the stored ones avoids losing an
  -- already downloaded file or an extracted preview.
  media_path=CASE WHEN excluded.media_path<>'' THEN excluded.media_path ELSE messages.media_path END,
  media_thumbnail=CASE WHEN excluded.media_thumbnail<>'' THEN excluded.media_thumbnail ELSE messages.media_thumbnail END,
  media_size=CASE WHEN excluded.media_size>0 THEN excluded.media_size ELSE messages.media_size END,
  -- The card belongs to the same revision as its text, not an older history copy.
  link_url=CASE WHEN messages.revoked=1 OR (messages.edited=1 AND excluded.edited=0) THEN messages.link_url
   WHEN excluded.edited=1 AND messages.body<>excluded.body THEN excluded.link_url
   WHEN excluded.link_url<>'' THEN excluded.link_url ELSE messages.link_url END,
  link_title=CASE WHEN messages.revoked=1 OR (messages.edited=1 AND excluded.edited=0) THEN messages.link_title
   WHEN excluded.edited=1 AND messages.body<>excluded.body THEN excluded.link_title
   WHEN excluded.link_url<>'' THEN excluded.link_title ELSE messages.link_title END,
  link_description=CASE WHEN messages.revoked=1 OR (messages.edited=1 AND excluded.edited=0) THEN messages.link_description
   WHEN excluded.edited=1 AND messages.body<>excluded.body THEN excluded.link_description
   WHEN excluded.link_url<>'' THEN excluded.link_description ELSE messages.link_description END,
  link_thumbnail=CASE WHEN messages.revoked=1 OR (messages.edited=1 AND excluded.edited=0) THEN messages.link_thumbnail
   WHEN excluded.edited=1 AND messages.body<>excluded.body THEN excluded.link_thumbnail
   WHEN excluded.link_url<>'' AND excluded.link_url<>messages.link_url THEN excluded.link_thumbnail
   WHEN excluded.link_thumbnail<>'' THEN excluded.link_thumbnail ELSE messages.link_thumbnail END,
  media_duration=CASE WHEN excluded.media_duration>0 THEN excluded.media_duration ELSE messages.media_duration END,
  timer_seconds=excluded.timer_seconds,
  -- A quote of a view-once message keeps no copy, whichever side knew it.
  reply_copy=CASE WHEN messages.reply_view_once OR excluded.reply_view_once THEN ''
    -- A deletion is a tombstone here too: a redelivered copy does not bring
    -- the words back.
    WHEN messages.reply_copy='This message was deleted' THEN messages.reply_copy
    WHEN excluded.reply_copy<>'' THEN excluded.reply_copy ELSE messages.reply_copy END,
  reply_copy_sender=CASE WHEN messages.reply_view_once OR excluded.reply_view_once THEN ''
    WHEN excluded.reply_copy_sender<>'' THEN excluded.reply_copy_sender ELSE messages.reply_copy_sender END,
  reply_copy_chat=CASE WHEN excluded.reply_copy_chat<>'' THEN excluded.reply_copy_chat ELSE messages.reply_copy_chat END,
  gif_playback=MAX(messages.gif_playback,excluded.gif_playback),
  reply_view_once=MAX(messages.reply_view_once,excluded.reply_view_once),
  audio_waveform=CASE WHEN excluded.audio_waveform IS NOT NULL THEN excluded.audio_waveform ELSE messages.audio_waveform END,
  contact_name=CASE WHEN excluded.contact_name<>'' THEN excluded.contact_name ELSE messages.contact_name END,
  contact_phone=CASE WHEN excluded.contact_phone<>'' THEN excluded.contact_phone ELSE messages.contact_phone END,
  contact_count=MAX(messages.contact_count,excluded.contact_count),
  latitude=CASE WHEN excluded.latitude<>0 THEN excluded.latitude ELSE messages.latitude END,
	  longitude=CASE WHEN excluded.longitude<>0 THEN excluded.longitude ELSE messages.longitude END,
  -- A redelivered copy of a forward carries the same chain length, but a
  -- history page for a plain message carries none. Never let a zero erase a
  -- count that is already known.
  forwarding_score=MAX(messages.forwarding_score,excluded.forwarding_score)`,
		msg.ID, msg.ChatJID, msg.SenderJID, msg.SenderName, msg.Timestamp, msg.Kind, msg.Body, msg.FromMe, msg.Status,
		msg.ReplyTo, msg.Edited, msg.Revoked, msg.MediaMIME, msg.MediaName, msg.MediaPath, msg.MediaThumbnail, msg.MediaSize,
		msg.LinkURL, msg.LinkTitle, msg.LinkDescription, msg.LinkThumbnail, msg.MediaDuration, packWaveform(msg.AudioWaveform),
		msg.ContactName, msg.ContactPhone, msg.ContactCount, msg.Latitude, msg.Longitude,
		msg.DeliveredAt, msg.ReadAt, msg.PlayedAt, msg.ForwardingScore, msg.GIFPlayback, msg.ReplyViewOnce,
		packMentions(msg.Mentions), packPrompt(msg.Prompt), msg.TimerSeconds, replyCopy, replyCopySender, replyCopyChat)
	if err != nil {
		return err
	}
	if msg.ReplyViewOnce && msg.ReplyTo != "" {
		// An explicit protection marker in a quote also protects an older
		// local copy of its target. Never fabricate a missing timeline row.
		if _, err := tx.ExecContext(ctx, `UPDATE messages SET kind='view_once' WHERE chat_jid=? AND id=? AND revoked=0`, msg.ChatJID, msg.ReplyTo); err != nil {
			return err
		}
	}
	if msg.Kind == "view_once" || msg.ReplyViewOnce {
		if err := redactViewOnceTx(ctx, tx, msg.ChatJID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ListChats(ctx context.Context, limit, offset int, query string) ([]model.Chat, error) {
	current := false
	return s.listChats(ctx, limit, offset, query, &current)
}

// ListArchivedChats returns the conversations that were put away.
func (s *Store) ListArchivedChats(ctx context.Context, limit, offset int, query string) ([]model.Chat, error) {
	archived := true
	return s.listChats(ctx, limit, offset, query, &archived)
}

// chatTitleExpr names a conversation the way the chat list does, so a search
// result and the row it opens never disagree about who the chat is with.
const chatTitleExpr = `CASE WHEN TRIM(c.local_title)<>'' THEN c.local_title
	     WHEN TRIM(c.title)<>'' AND c.title<>substr(c.jid,1,instr(c.jid,'@')-1) THEN c.title
      ELSE COALESCE((SELECT TRIM(s.sender_name) FROM messages s
                     WHERE s.chat_jid=c.jid AND s.from_me=0 AND TRIM(s.sender_name)<>''
                     ORDER BY s.timestamp DESC LIMIT 1), c.title) END`

// SearchChats answers the sidebar's Chats group. It spans both shelves because
// WhatsApp Web returns an archived conversation in search results and marks it
// as archived, rather than hiding it until the reader opens that list.
func (s *Store) SearchChats(ctx context.Context, query string, limit int) ([]model.Chat, error) {
	if strings.TrimSpace(query) == "" {
		return []model.Chat{}, nil
	}
	return s.listChats(ctx, limit, 0, query, nil)
}

// A nil archived filter spans both shelves.
func (s *Store) listChats(ctx context.Context, limit, offset int, query string, archived *bool) ([]model.Chat, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	args := []any{}
	// A conversation with a message waiting to go belongs in the list even
	// when nothing has been said in it yet: the reader left work there, and
	// this computer is the only place that knows about it.
	where := `WHERE c.jid NOT LIKE '%@broadcast'
	AND c.jid NOT LIKE '%@newsletter'
	AND (m.id IS NOT NULL OR c.pinned=1 OR c.favorite=1 OR pending.count>0)`
	if archived != nil {
		where += " AND c.archived=?"
		args = append(args, *archived)
	}
	if strings.TrimSpace(query) != "" {
		// The phone number matches too, as on Web, which for a chat kept
		// under its LID is the linked phone-number address.
		where += ` AND (c.local_title LIKE ? ESCAPE '\' OR c.title LIKE ? ESCAPE '\' OR c.jid LIKE ? ESCAPE '\'
		 OR EXISTS (SELECT 1 FROM chat_aliases a WHERE a.canonical_jid=c.jid AND a.alias_jid LIKE ? ESCAPE '\'))`
		q := "%" + escapeLike(strings.TrimSpace(query)) + "%"
		args = append(args, q, q, q, q)
	}
	args = append(args, limit, offset)
	// A conversation that was only ever synced from history often has no name:
	// the address book never knew the number, and no live message has set one.
	// The name the other side publishes is far better than a placeholder built
	// from their identifier, so it is used when nothing better is stored.
	rows, err := s.db.QueryContext(ctx, `SELECT c.jid,
	`+chatTitleExpr+`,
 c.avatar_path,COALESCE(m.id,''),COALESCE(m.timestamp,c.last_message_at),
 CASE
	  WHEN m.id IS NULL THEN ''
  WHEN m.revoked=1 AND m.from_me=1 THEN 'You deleted this message'
  WHEN m.revoked=1 THEN 'This message was deleted'
  WHEN m.kind='view_once' THEN 'View once message'
  WHEN m.kind='timer' AND m.from_me=1 AND m.timer_seconds>0 THEN 'You turned on disappearing messages'
  WHEN m.kind='timer' AND m.from_me=1 THEN 'You turned off disappearing messages'
  WHEN m.kind='timer' AND m.timer_seconds>0 THEN 'Disappearing messages were turned on'
  WHEN m.kind='timer' THEN 'Disappearing messages were turned off'
  WHEN TRIM(m.body)<>'' THEN TRIM(m.body)
  WHEN m.kind='image' THEN 'Image'
  WHEN m.kind='video' THEN 'Video'
  WHEN m.kind='audio' THEN 'Audio'
  WHEN m.kind='document' THEN 'Document'
  WHEN m.kind='sticker' THEN 'Sticker'
  ELSE 'Message'
 END,
 CASE WHEN m.revoked=1 THEN 'revoked' ELSE COALESCE(m.kind,'') END,COALESCE(m.from_me,0),COALESCE(m.status,''),COALESCE(m.media_duration,0),
 COALESCE((SELECT GROUP_CONCAT(cl.label_id) FROM chat_labels cl WHERE cl.chat_jid=c.jid),''),
 c.unread_count,c.muted_until,c.pinned,c.pinned_at,c.favorite,c.archived,c.is_group,c.disappearing_seconds,COALESCE(m.mentions,''),
 COALESCE(m.sender_jid,''),COALESCE(m.sender_name,''),pending.count
	FROM chats c
	LEFT JOIN (SELECT chat_jid,COUNT(*) AS count,MAX(created_at) AS created FROM scheduled_messages
	           WHERE sent_at=0 GROUP BY chat_jid) pending ON pending.chat_jid=c.jid
	LEFT JOIN messages m ON m.chat_jid=c.jid AND m.id=(
  SELECT latest.id FROM messages latest
  WHERE latest.chat_jid=c.jid AND latest.kind NOT IN ('unknown','system','')
  ORDER BY latest.timestamp DESC,latest.id DESC LIMIT 1
 ) `+where+`
	ORDER BY c.pinned DESC,c.pinned_at DESC,
	 MAX(COALESCE(m.timestamp,c.last_message_at),COALESCE(pending.created,0)) DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]model.Chat, 0)
	mentionRows := make([]string, 0)
	for rows.Next() {
		var c model.Chat
		var labelIDs, mentions string
		var pendingCount sql.NullInt64
		if err := rows.Scan(&c.JID, &c.Title, &c.AvatarPath, &c.LastMessageID, &c.LastMessageAt, &c.LastMessagePreview,
			&c.LastMessageKind, &c.LastMessageFromMe, &c.LastMessageStatus, &c.LastMessageDuration, &labelIDs,
			&c.UnreadCount, &c.MutedUntil, &c.Pinned, &c.PinnedAt, &c.Favorite, &c.Archived, &c.IsGroup,
			&c.DisappearingSeconds, &mentions, &c.LastMessageSenderJID, &c.LastMessageSenderName,
			&pendingCount); err != nil {
			return nil, err
		}
		if labelIDs != "" {
			c.LabelIDs = strings.Split(labelIDs, ",")
		}
		c.ScheduledCount = int(pendingCount.Int64)
		result = append(result, c)
		mentionRows = append(mentionRows, mentions)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range result {
		// Resolve only the participant of the selected latest message. A local
		// contact name wins over their push name, including PN/LID aliases.
		// Do this after closing rows: the store uses a single DB connection.
		c := &result[i]
		if c.IsGroup && !c.LastMessageFromMe && c.LastMessageSenderJID != "" {
			if sender, err := s.GetChat(ctx, c.LastMessageSenderJID); err == nil {
				name := strings.TrimSpace(sender.Title)
				if name != "" && name != sender.JID && name != displayJID(sender.JID) && name != "+"+displayJID(sender.JID) {
					c.LastMessageSenderName = name
				}
			}
		}
		m := s.ResolveMentionNames(ctx, model.Message{ChatJID: result[i].JID, Kind: result[i].LastMessageKind,
			Body: result[i].LastMessagePreview, Mentions: unpackMentions(mentionRows[i])})
		result[i].LastMessagePreview = model.MentionDisplayText(m.Body, m.Mentions)
	}
	return result, nil
}

func (s *Store) GetChat(ctx context.Context, jid string) (model.Chat, error) {
	jid = s.canonicalChatJID(ctx, jid)
	var c model.Chat
	err := s.db.QueryRowContext(ctx, `SELECT jid,COALESCE(NULLIF(local_title,''),title),avatar_path,last_message_id,last_message_at,last_message_preview,
	 unread_count,muted_until,pinned,pinned_at,favorite,archived,is_group,disappearing_seconds FROM chats WHERE jid=?`, jid).Scan(&c.JID, &c.Title, &c.AvatarPath, &c.LastMessageID, &c.LastMessageAt, &c.LastMessagePreview, &c.UnreadCount, &c.MutedUntil, &c.Pinned, &c.PinnedAt, &c.Favorite, &c.Archived, &c.IsGroup, &c.DisappearingSeconds)
	return c, err
}

// UpdateChatLastSeen retains the newest timestamp WhatsApp has disclosed for
// a contact. Presence events are transient and may not be replayed every time
// a conversation is reopened.
func (s *Store) UpdateChatLastSeen(ctx context.Context, jid string, lastSeen int64) error {
	if lastSeen <= 0 {
		return nil
	}
	jid = s.canonicalChatJID(ctx, jid)
	_, err := s.db.ExecContext(ctx, `UPDATE chats SET last_seen=MAX(last_seen,?) WHERE jid=?`, lastSeen, jid)
	return err
}

// ChatInfo returns contact metadata and exact shared-content counts from the
// local database. The phone alias is available for ordinary contacts even
// when WhatsApp uses a privacy-preserving LID as the canonical chat address.
// ChatPhone is the phone number of the person a direct chat is with, as
// digits: the chat's own address when it is a phone number's, otherwise the
// phone-number address linked to its LID. It is "" when none is known.
func (s *Store) ChatPhone(ctx context.Context, jid string) string {
	jid = s.canonicalChatJID(ctx, jid)
	if strings.HasSuffix(jid, "@s.whatsapp.net") {
		return strings.TrimSuffix(jid, "@s.whatsapp.net")
	}
	var alias string
	if err := s.db.QueryRowContext(ctx, `SELECT alias_jid FROM chat_aliases
	 WHERE canonical_jid=? AND alias_jid LIKE '%@s.whatsapp.net' LIMIT 1`, jid).Scan(&alias); err != nil {
		return ""
	}
	return strings.TrimSuffix(alias, "@s.whatsapp.net")
}

func (s *Store) ChatInfo(ctx context.Context, jid string) (model.ChatInfo, error) {
	jid = s.canonicalChatJID(ctx, jid)
	chat, err := s.GetChat(ctx, jid)
	if err != nil {
		return model.ChatInfo{}, err
	}
	info := model.ChatInfo{Chat: chat}
	if err := s.db.QueryRowContext(ctx, `SELECT last_seen FROM chats WHERE jid=?`, jid).Scan(&info.LastSeen); err != nil {
		return model.ChatInfo{}, err
	}
	if pinned, expiresAt, pinErr := s.PinnedMessage(ctx, jid); pinErr != nil {
		return model.ChatInfo{}, pinErr
	} else if pinned.ID != "" {
		info.PinnedMessage = &pinned
		info.PinnedUntil = expiresAt
	}
	if !chat.IsGroup {
		info.Phone = s.ChatPhone(ctx, jid)
	}
	err = s.db.QueryRowContext(ctx, `SELECT
	 COALESCE(SUM(CASE WHEN revoked=0 AND (kind IN ('image','video','sticker','document') OR link_url<>'' OR body LIKE '%http://%' OR body LIKE '%https://%') THEN 1 ELSE 0 END),0),
	 COALESCE(SUM(CASE WHEN revoked=0 AND kind IN ('image','video','sticker') THEN 1 ELSE 0 END),0),
	 COALESCE(SUM(CASE WHEN revoked=0 AND kind='document' THEN 1 ELSE 0 END),0),
	 COALESCE(SUM(CASE WHEN revoked=0 AND (link_url<>'' OR body LIKE '%http://%' OR body LIKE '%https://%') THEN 1 ELSE 0 END),0)
	 FROM messages WHERE chat_jid=?`, jid).Scan(&info.SharedCount, &info.MediaCount, &info.DocumentCount, &info.LinkCount)
	if err != nil {
		return model.ChatInfo{}, err
	}
	// Match WhatsApp's compact strip: it previews visual media only. Links and
	// documents remain included in SharedCount and are available in their own
	// tabs, but must not displace locally cached photo/video thumbnails here.
	preview, err := s.ListSharedMessages(ctx, jid, "media", 0, 6)
	if err != nil {
		return model.ChatInfo{}, err
	}
	info.Preview = preview.Messages
	return info, nil
}

// SetMessagePinned records the one message WhatsApp currently pins above a
// conversation. The action itself is sent through whatsmeow; this local row is
// the durable projection used by the desktop after a restart.
func (s *Store) SetMessagePinned(ctx context.Context, chatJID, messageID string, expiresAt int64) error {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	if strings.TrimSpace(chatJID) == "" || strings.TrimSpace(messageID) == "" {
		return errors.New("chat_jid and message_id are required")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO message_pins(chat_jid,message_id,expires_at) VALUES(?,?,?)
	 ON CONFLICT(chat_jid) DO UPDATE SET message_id=excluded.message_id,expires_at=excluded.expires_at`,
		chatJID, messageID, expiresAt)
	return err
}

// SetMessageStarred records a star locally. Starring belongs to the account
// rather than to this device, so the caller sends the app-state patch first and
// only records it here once WhatsApp has accepted it.
func (s *Store) SetMessageStarred(ctx context.Context, chatJID, messageID string, starred bool) error {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	if strings.TrimSpace(chatJID) == "" || strings.TrimSpace(messageID) == "" {
		return errors.New("chat_jid and message_id are required")
	}
	_, err := s.db.ExecContext(ctx, `UPDATE messages SET starred=? WHERE chat_jid=? AND id=?`,
		starred, chatJID, messageID)
	return err
}

// ListStarredMessages returns starred messages newest first, across every
// conversation, which is what the starred-messages destination shows.
func (s *Store) ListStarredMessages(ctx context.Context, limit int) ([]model.Message, error) {
	return s.ListStarredMessagesInChat(ctx, "", limit)
}

// An empty chat keeps the account-wide destination. Contact drawers filter in
// SQL, before LIMIT, so newer stars in other chats cannot hide this chat's stars.
func (s *Store) ListStarredMessagesInChat(ctx context.Context, chatJID string, limit int) ([]model.Message, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	where := "m.starred=1 AND m.revoked=0"
	args := []any{}
	if strings.TrimSpace(chatJID) != "" {
		where += " AND m.chat_jid=?"
		args = append(args, s.canonicalChatJID(ctx, chatJID))
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, `SELECT m.id,m.chat_jid,m.sender_jid,m.sender_name,m.timestamp,m.kind,m.body,
 m.from_me,m.status,m.media_mime,m.media_name,m.media_path,m.media_thumbnail,
 COALESCE(c.title,'') FROM messages m LEFT JOIN chats c ON c.jid=m.chat_jid
 WHERE `+where+` ORDER BY m.timestamp DESC,m.id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]model.Message, 0, limit)
	for rows.Next() {
		var m model.Message
		var chatTitle string
		if err := rows.Scan(&m.ID, &m.ChatJID, &m.SenderJID, &m.SenderName, &m.Timestamp, &m.Kind, &m.Body,
			&m.FromMe, &m.Status, &m.MediaMIME, &m.MediaName, &m.MediaPath, &m.MediaThumbnail, &chatTitle); err != nil {
			return nil, err
		}
		m.Starred = true
		// The starred list spans conversations, so each row has to say which
		// one it came from; the sender name alone is ambiguous in groups.
		if chatTitle != "" {
			m.ChatTitle = chatTitle
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

func (s *Store) ClearMessagePin(ctx context.Context, chatJID string) error {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	_, err := s.db.ExecContext(ctx, `DELETE FROM message_pins WHERE chat_jid=?`, chatJID)
	return err
}

func (s *Store) PinnedMessage(ctx context.Context, chatJID string) (model.Message, int64, error) {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	var messageID string
	var expiresAt int64
	err := s.db.QueryRowContext(ctx, `SELECT message_id,expires_at FROM message_pins WHERE chat_jid=?`, chatJID).
		Scan(&messageID, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Message{}, 0, nil
	}
	if err != nil {
		return model.Message{}, 0, err
	}
	if expiresAt > 0 && expiresAt <= time.Now().UnixMilli() {
		_ = s.ClearMessagePin(ctx, chatJID)
		return model.Message{}, 0, nil
	}
	message, err := s.GetMessage(ctx, chatJID, messageID)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Message{}, expiresAt, nil
	}
	return message, expiresAt, err
}

// ListSharedMessages pages the media, documents, or links belonging to one
// chat. Newest content is first, matching WhatsApp Web's information pane.
func (s *Store) ListSharedMessages(ctx context.Context, chatJID, category string, offset, limit int) (model.SharedMessagePage, error) {
	if strings.TrimSpace(chatJID) == "" {
		return model.SharedMessagePage{}, errors.New("chat_jid is required")
	}
	return s.sharedMessages(ctx, s.canonicalChatJID(ctx, chatJID), category, offset, limit)
}

// ListAllSharedMessages pages the same content across every conversation, which
// is what WhatsApp Web's "Media from all chats" browser shows.
func (s *Store) ListAllSharedMessages(ctx context.Context, category string, offset, limit int) (model.SharedMessagePage, error) {
	return s.sharedMessages(ctx, "", category, offset, limit)
}

// newestPerSticker keeps one row for each distinct sticker file: the most
// recent message carrying it. The picker is a list of stickers, so the same
// one sent in four conversations belongs in it once.
//
// A row whose hash is not known yet is never merged with anything. Merging on
// an unknown identity would hide a sticker that is not a duplicate, which is
// the one mistake this must not make.
func newestPerSticker(extra string) string {
	return ` AND (m.media_sha='' OR m.id=(SELECT x.id FROM messages x
	 WHERE x.media_sha=m.media_sha AND x.kind='sticker' AND x.revoked=0
	 AND x.chat_jid<>'status@broadcast'` + extra + `
	 ORDER BY x.timestamp DESC,x.id DESC LIMIT 1))`
}

// sharedMessages backs both browsers. An empty chatJID means every chat.
func (s *Store) sharedMessages(ctx context.Context, chatJID, category string, offset, limit int) (model.SharedMessagePage, error) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	condition := `(m.kind IN ('image','video','sticker') OR m.kind='document' OR m.link_url<>'' OR m.body LIKE '%http://%' OR m.body LIKE '%https://%')`
	switch category {
	case "media":
		condition = `m.kind IN ('image','video','sticker')`
	case "documents":
		condition = `m.kind='document'`
	case "stickers":
		condition = `m.kind='sticker' AND m.chat_jid<>'status@broadcast'` + newestPerSticker("")
	case "starred_stickers":
		condition = `m.kind='sticker' AND m.starred=1 AND m.chat_jid<>'status@broadcast'` + newestPerSticker(" AND x.starred=1")
	case "links":
		condition = `(m.link_url<>'' OR m.body LIKE '%http://%' OR m.body LIKE '%https://%')`
	case "all", "":
	default:
		return model.SharedMessagePage{}, fmt.Errorf("unknown shared-content category %q", category)
	}
	scope := ""
	args := []any{}
	if chatJID != "" {
		scope = "m.chat_jid=? AND "
		args = append(args, chatJID)
	}
	args = append(args, limit+1, offset)
	// The chat's title comes along because the browser across every chat labels
	// each item with the conversation it came from, which the message row alone
	// cannot say.
	rows, err := s.db.QueryContext(ctx, `SELECT m.id,m.chat_jid,m.sender_jid,m.sender_name,m.timestamp,m.kind,m.body,m.from_me,m.status,
	 m.reply_to,m.edited,m.revoked,m.media_mime,m.media_name,m.media_path,m.media_thumbnail,m.media_size,
	 m.link_url,m.link_title,m.link_description,m.link_thumbnail,m.media_duration,m.audio_waveform,
	 m.contact_name,m.contact_phone,m.contact_count,m.latitude,m.longitude,m.delivered_at,m.read_at,m.played_at,m.starred,m.forwarding_score,
	 COALESCE(c.title,''),m.gif_playback
	 FROM messages m LEFT JOIN chats c ON c.jid=m.chat_jid WHERE `+scope+`m.revoked=0 AND `+condition+`
	 ORDER BY m.timestamp DESC,m.id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return model.SharedMessagePage{}, err
	}
	defer rows.Close()
	items := make([]model.Message, 0, limit+1)
	for rows.Next() {
		var m model.Message
		var waveform []byte
		if err := rows.Scan(&m.ID, &m.ChatJID, &m.SenderJID, &m.SenderName, &m.Timestamp, &m.Kind, &m.Body, &m.FromMe,
			&m.Status, &m.ReplyTo, &m.Edited, &m.Revoked, &m.MediaMIME, &m.MediaName, &m.MediaPath, &m.MediaThumbnail,
			&m.MediaSize, &m.LinkURL, &m.LinkTitle, &m.LinkDescription, &m.LinkThumbnail, &m.MediaDuration, &waveform,
			&m.ContactName, &m.ContactPhone, &m.ContactCount, &m.Latitude, &m.Longitude,
			&m.DeliveredAt, &m.ReadAt, &m.PlayedAt, &m.Starred, &m.ForwardingScore, &m.ChatTitle, &m.GIFPlayback); err != nil {
			return model.SharedMessagePage{}, err
		}
		m.AudioWaveform = unpackWaveform(waveform)
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return model.SharedMessagePage{}, err
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	return model.SharedMessagePage{Messages: items, HasMore: hasMore, Offset: offset}, nil
}

// ListMessages returns the newest page of a conversation.
func (s *Store) ListMessages(ctx context.Context, chatJID string, before int64, limit int) (model.MessagePage, error) {
	return s.ListMessagesBefore(ctx, chatJID, before, "", limit)
}

// ListMessagesBefore returns the page immediately older than one message.
//
// WhatsApp timestamps have one-second resolution, so a burst of messages
// shares a single value. Paging on the timestamp alone skipped every message
// that shared the boundary second, and a page made entirely of them reported
// no cursor at all, which sent the reader back to the newest message. The
// cursor is therefore the (timestamp, id) pair the ordering already uses. An
// empty id sorts below every real one, so it means "everything at or before
// this instant" and preserves the plain timestamp behaviour.
func (s *Store) ListMessagesBefore(ctx context.Context, chatJID string, before int64, beforeID string, limit int) (model.MessagePage, error) {
	if chatJID == "" {
		return model.MessagePage{}, errors.New("chat_jid is required")
	}
	chatJID = s.canonicalChatJID(ctx, chatJID)
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	// Read the page and its unread boundary from one SQLite snapshot. A live
	// arrival between the two queries must not be counted without its row (or
	// included in the page but omitted from the divider count).
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return model.MessagePage{}, err
	}
	defer tx.Rollback()
	page := model.MessagePage{}
	if before <= 0 {
		// Incoming history may have no receipt metadata. Use the account's
		// unread total to locate the boundary, excluding outgoing messages and
		// protocol rows. Do not invent a boundary if that history is not local.
		err := tx.QueryRowContext(ctx, `SELECT unread_count, COALESCE(CASE WHEN unread_count>0 THEN (
		 SELECT id FROM messages WHERE chat_jid=? AND from_me=0 AND kind NOT IN ('unknown','system','timer','')
		 ORDER BY timestamp DESC,id DESC LIMIT 1 OFFSET
		 (SELECT MAX(unread_count-1,0) FROM chats WHERE jid=?)
		) END,'') FROM chats WHERE jid=?`, chatJID, chatJID, chatJID).Scan(&page.UnreadCount, &page.FirstUnreadID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return model.MessagePage{}, err
		}
	}
	if before <= 0 {
		before = time.Now().Add(24 * time.Hour).UnixMilli()
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.id,m.chat_jid,m.sender_jid,m.sender_name,m.timestamp,m.kind,m.body,m.from_me,m.status,
 m.reply_to,m.edited,m.revoked,m.media_mime,m.media_name,m.media_path,m.media_thumbnail,m.media_size,
 m.link_url,m.link_title,m.link_description,m.link_thumbnail,m.media_duration,m.audio_waveform,
 m.contact_name,m.contact_phone,m.contact_count,m.latitude,m.longitude,m.delivered_at,m.read_at,m.played_at,m.starred,m.forwarding_score,
 COALESCE(q.body,''),COALESCE(q.kind,''),COALESCE(q.sender_name,''),COALESCE(q.sender_jid,''),COALESCE(q.from_me,0),m.gif_playback,m.reply_view_once,m.mentions,m.prompt,m.timer_seconds,
 m.reply_copy,m.reply_copy_sender
 FROM messages m LEFT JOIN messages q ON q.chat_jid=m.chat_jid AND q.id=m.reply_to
 WHERE m.chat_jid=? AND (m.timestamp,m.id)<(?,?) AND m.kind NOT IN ('unknown','')
 AND NOT (m.kind='system' AND m.body='' AND m.revoked=0) ORDER BY m.timestamp DESC,m.id DESC LIMIT ?`, chatJID, before, beforeID, limit+1)
	if err != nil {
		return model.MessagePage{}, err
	}
	defer rows.Close()
	items := make([]model.Message, 0, limit+1)
	for rows.Next() {
		var m model.Message
		var quotedBody, quotedKind, mentions, prompt, replyCopy, replyCopySender string
		var waveform []byte
		if err := rows.Scan(&m.ID, &m.ChatJID, &m.SenderJID, &m.SenderName, &m.Timestamp, &m.Kind, &m.Body, &m.FromMe,
			&m.Status, &m.ReplyTo, &m.Edited, &m.Revoked, &m.MediaMIME, &m.MediaName, &m.MediaPath, &m.MediaThumbnail, &m.MediaSize,
			&m.LinkURL, &m.LinkTitle, &m.LinkDescription, &m.LinkThumbnail, &m.MediaDuration, &waveform,
			&m.ContactName, &m.ContactPhone, &m.ContactCount, &m.Latitude, &m.Longitude,
			&m.DeliveredAt, &m.ReadAt, &m.PlayedAt, &m.Starred, &m.ForwardingScore,
			&quotedBody, &quotedKind, &m.ReplySender, &m.ReplySenderJID, &m.ReplyFromMe, &m.GIFPlayback, &m.ReplyViewOnce, &mentions, &prompt, &m.TimerSeconds,
			&replyCopy, &replyCopySender); err != nil {
			return model.MessagePage{}, err
		}
		m.AudioWaveform = unpackWaveform(waveform)
		m.Mentions = unpackMentions(mentions)
		m.Prompt = unpackPrompt(prompt)
		if m.ReplyTo != "" {
			if quotedKind == "" && replyCopy != "" {
				// Not quoted from this chat's stored messages: the reply's own copy.
				m.ReplyPreview, m.ReplySenderJID = replyCopy, replyCopySender
			} else {
				m.ReplyPreview = preview(model.Message{Kind: quotedKind, Body: quotedBody})
			}
			m.ReplyViewOnce = m.ReplyViewOnce || quotedKind == "view_once"
			if m.ReplyViewOnce {
				m.ReplyPreview = "View once message"
			}
		}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return model.MessagePage{}, err
	}
	if err := rows.Close(); err != nil {
		return model.MessagePage{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.MessagePage{}, err
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	next := int64(0)
	nextID := ""
	if len(items) > 0 {
		next = items[0].Timestamp
		nextID = items[0].ID
	}
	if err := s.attachReactions(ctx, chatJID, items); err != nil {
		return model.MessagePage{}, err
	}
	for i := range items {
		items[i] = s.ResolveMentionNames(ctx, items[i])
	}
	page.Messages, page.HasMore, page.NextBefore, page.NextBeforeID = items, hasMore, next, nextID
	return page, nil
}

// ListStatusGroups returns active status stories grouped by their actual
// sender. Status messages live in one shared broadcast conversation, but the
// interface is contact-centric, so exposing those raw rows produces duplicate
// and mislabelled entries.
func (s *Store) ListStatusGroups(ctx context.Context, since int64, limit int) ([]model.StatusGroup, error) {
	page, err := s.ListMessages(ctx, "status@broadcast", 0, limit)
	if err != nil {
		return nil, err
	}
	groups := make([]model.StatusGroup, 0)
	indexes := make(map[string]int)
	for _, message := range page.Messages { // oldest first
		if message.Timestamp < since || message.FromMe || message.Revoked ||
			message.SenderJID == "" || message.Kind == "system" || message.Kind == "unknown" {
			continue
		}
		// Status messages can name a contact by either their privacy-preserving
		// LID or their legacy phone-number JID. Chat rows are already canonical,
		// so grouping on the raw sender would both duplicate stories and prevent
		// the sidebar from finding the matching contact.
		senderJID := s.canonicalChatJID(ctx, message.SenderJID)
		index, exists := indexes[senderJID]
		if !exists {
			name := strings.TrimSpace(message.SenderName)
			avatar := ""
			if chat, chatErr := s.GetChat(ctx, senderJID); chatErr == nil {
				if strings.TrimSpace(chat.Title) != "" {
					name = strings.TrimSpace(chat.Title)
				}
				avatar = chat.AvatarPath
			}
			if name == "" {
				name = displayJID(senderJID)
			}
			index = len(groups)
			indexes[senderJID] = index
			groups = append(groups, model.StatusGroup{
				SenderJID: senderJID, SenderName: name,
				AvatarPath: avatar, LatestAt: message.Timestamp,
			})
		}
		groups[index].Items = append(groups[index].Items, message)
		groups[index].LatestAt = message.Timestamp
	}
	sort.SliceStable(groups, func(left, right int) bool {
		return groups[left].LatestAt > groups[right].LatestAt
	})
	return groups, nil
}

func (s *Store) GetMessage(ctx context.Context, chatJID, messageID string) (model.Message, error) {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	var m model.Message
	var waveform []byte
	var mentions, prompt string
	err := s.db.QueryRowContext(ctx, `SELECT id,chat_jid,sender_jid,sender_name,timestamp,kind,body,from_me,status,
 reply_to,edited,revoked,media_mime,media_name,media_path,media_thumbnail,media_size,
 link_url,link_title,link_description,link_thumbnail,media_duration,audio_waveform,
 contact_name,contact_phone,contact_count,latitude,longitude,delivered_at,read_at,played_at,starred,forwarding_score,gif_playback,reply_view_once,mentions,prompt,timer_seconds,
 reply_copy,reply_copy_sender
 FROM messages WHERE chat_jid=? AND id=?`, chatJID, messageID).Scan(&m.ID, &m.ChatJID, &m.SenderJID, &m.SenderName, &m.Timestamp, &m.Kind, &m.Body, &m.FromMe, &m.Status, &m.ReplyTo, &m.Edited, &m.Revoked, &m.MediaMIME, &m.MediaName, &m.MediaPath, &m.MediaThumbnail, &m.MediaSize, &m.LinkURL, &m.LinkTitle, &m.LinkDescription, &m.LinkThumbnail, &m.MediaDuration, &waveform,
		&m.ContactName, &m.ContactPhone, &m.ContactCount, &m.Latitude, &m.Longitude,
		&m.DeliveredAt, &m.ReadAt, &m.PlayedAt, &m.Starred, &m.ForwardingScore, &m.GIFPlayback, &m.ReplyViewOnce, &mentions, &prompt, &m.TimerSeconds,
		&m.ReplyPreview, &m.ReplySenderJID)
	if m.ReplyTo == "" {
		// The copy belongs to a reply; MessageDetail prefers the quoted
		// message itself where it is stored.
		m.ReplyPreview, m.ReplySenderJID = "", ""
	}
	m.AudioWaveform = unpackWaveform(waveform)
	m.Mentions = unpackMentions(mentions)
	m.Prompt = unpackPrompt(prompt)
	if err == nil {
		m = s.ResolveMentionNames(ctx, m)
	}
	if m.ReplyViewOnce {
		m.ReplyPreview = "View once message"
	}
	return m, err
}

// MessageDetail returns one message the way a conversation page carries it:
// with its reactions and the line its reply quotes. A small change - a
// reaction, an edit, a deletion - can then be applied to the open conversation
// without reloading the page the reader is looking at.
func (s *Store) MessageDetail(ctx context.Context, chatJID, messageID string) (model.Message, error) {
	message, err := s.GetMessage(ctx, chatJID, messageID)
	if err != nil {
		return model.Message{}, err
	}
	if message.ReplyTo != "" {
		if text, sender, senderJID, fromMe, ok := s.ReplyPreview(ctx, message.ChatJID, message.ReplyTo); ok {
			message.ReplyPreview = text
			message.ReplySender = sender
			message.ReplySenderJID = senderJID
			message.ReplyFromMe = fromMe
			if !message.ReplyViewOnce && text == "View once message" {
				quoted, _ := s.GetMessage(ctx, message.ChatJID, message.ReplyTo)
				message.ReplyViewOnce = quoted.Kind == "view_once"
			}
		}
		if message.ReplyViewOnce {
			message.ReplyPreview = "View once message"
		}
	}
	items := []model.Message{message}
	if err := s.attachReactions(ctx, message.ChatJID, items); err != nil {
		return model.Message{}, err
	}
	return items[0], nil
}

// ReplyPreview describes a quoted message the way a reply bubble shows it: who
// wrote it and a line of what it said. ok is false when the quoted message is
// not in this database - history older than this device, most often - and the
// caller then has only the copy WhatsApp puts in the reply's context.
func (s *Store) ReplyPreview(ctx context.Context, chatJID, messageID string) (text, sender, senderJID string, fromMe, ok bool) {
	if chatJID == "" || messageID == "" {
		return "", "", "", false, false
	}
	chatJID = s.canonicalChatJID(ctx, chatJID)
	var body, kind, senderName, senderAddress string
	var quotedFromMe, revoked bool
	err := s.db.QueryRowContext(ctx, `SELECT body,kind,COALESCE(sender_name,''),COALESCE(sender_jid,''),from_me,revoked
 FROM messages WHERE chat_jid=? AND id=?`, chatJID, messageID).
		Scan(&body, &kind, &senderName, &senderAddress, &quotedFromMe, &revoked)
	if err != nil {
		return "", "", "", false, false
	}
	return preview(model.Message{Kind: kind, Body: body, Revoked: revoked}), senderName, senderAddress, quotedFromMe, true
}

func (s *Store) OldestMessage(ctx context.Context, chatJID string) (model.Message, error) {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	var m model.Message
	err := s.db.QueryRowContext(ctx, `SELECT id,chat_jid,sender_jid,sender_name,timestamp,kind,body,from_me,status,
 reply_to,edited,revoked,media_mime,media_name,media_path,media_thumbnail,media_size
 FROM messages WHERE chat_jid=? AND kind NOT IN ('unknown','timer','') ORDER BY timestamp ASC,id ASC LIMIT 1`, chatJID).Scan(
		&m.ID, &m.ChatJID, &m.SenderJID, &m.SenderName, &m.Timestamp, &m.Kind, &m.Body, &m.FromMe, &m.Status,
		&m.ReplyTo, &m.Edited, &m.Revoked, &m.MediaMIME, &m.MediaName, &m.MediaPath, &m.MediaThumbnail, &m.MediaSize)
	return m, err
}

// NewestMessage is the anchor WhatsApp wants when a conversation is archived
// or marked read: its app-state patches carry the last message's key. A timer
// notice is this app's own note and its key is not WhatsApp's, so it is never
// an anchor; nor for OldestMessage, the anchor of a history request.
func (s *Store) NewestMessage(ctx context.Context, chatJID string) (model.Message, error) {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	var m model.Message
	err := s.db.QueryRowContext(ctx, `SELECT id,chat_jid,sender_jid,timestamp,from_me
 FROM messages WHERE chat_jid=? AND kind NOT IN ('unknown','timer','') ORDER BY timestamp DESC,id DESC LIMIT 1`, chatJID).Scan(
		&m.ID, &m.ChatJID, &m.SenderJID, &m.Timestamp, &m.FromMe)
	return m, err
}

// DeleteChat removes a conversation and everything attached to it. The tables
// are not linked by foreign keys, so each one is cleared explicitly inside a
// single transaction: a partial delete would leave orphaned messages that the
// next history sync would resurrect the chat from.
func (s *Store) DeleteChat(ctx context.Context, chatJID string) error {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	statements := []string{
		`DELETE FROM reactions WHERE chat_jid=?`,
		`DELETE FROM message_pins WHERE chat_jid=?`,
		`DELETE FROM media_payloads WHERE chat_jid=?`,
		// Deleting the chat row cascades to this table, but only while foreign
		// keys are enforced. Saying it here keeps the deletion a property of
		// the statement rather than of the connection's settings.
		`DELETE FROM message_revisions WHERE chat_jid=?`,
		`DELETE FROM message_receipts WHERE chat_jid=?`,
		`DELETE FROM prompt_choices WHERE chat_jid=?`,
		`DELETE FROM messages WHERE chat_jid=?`,
		`DELETE FROM chat_aliases WHERE canonical_jid=? OR alias_jid=?`,
		`DELETE FROM chats WHERE jid=?`,
	}
	for _, statement := range statements {
		args := []any{chatJID}
		if strings.Count(statement, "?") == 2 {
			args = append(args, chatJID)
		}
		if _, err := tx.ExecContext(ctx, statement, args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpsertLabel records a list WhatsApp told us about, or that this device just
// created. A deleted label is kept as a tombstone so a later sync cannot
// resurrect it from an older patch.
func (s *Store) UpsertLabel(ctx context.Context, label model.Label, deleted bool) error {
	if strings.TrimSpace(label.ID) == "" {
		return errors.New("a label needs an id")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO labels(id,name,color,deleted,list_type,inactive) VALUES(?,?,?,?,?,?)
	 ON CONFLICT(id) DO UPDATE SET name=excluded.name,color=excluded.color,deleted=excluded.deleted,
	 list_type=excluded.list_type,inactive=excluded.inactive`,
		label.ID, label.Name, label.Color, deleted, label.ListType, label.Inactive)
	if err != nil || !deleted {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM chat_labels WHERE label_id=?`, label.ID)
	return err
}

// ListLabels returns the live lists, oldest id first so the order is stable
// between runs. WhatsApp's built-in lists (Unread, Favorites, Groups,
// Communities and the like) are left out: the default filters already are
// those lists, and listing them again showed them twice, named in the phone's
// language. Kinds 0, 4 and 5 are none, predefined and custom; -1 is unknown.
func (s *Store) ListLabels(ctx context.Context) ([]model.Label, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id,name,color FROM labels WHERE deleted=0 AND inactive=0 AND list_type IN (-1,0,4,5)
		 ORDER BY CAST(id AS INTEGER),id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	labels := make([]model.Label, 0)
	for rows.Next() {
		var l model.Label
		if err := rows.Scan(&l.ID, &l.Name, &l.Color); err != nil {
			return nil, err
		}
		labels = append(labels, l)
	}
	return labels, rows.Err()
}

// HasUntypedLabels reports a live list stored before its kind was kept. Only a
// fresh copy of the lists from WhatsApp can say whether it is a built-in one.
func (s *Store) HasUntypedLabels(ctx context.Context) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM labels WHERE deleted=0 AND list_type=-1)`).Scan(&found)
	return found, err
}

// SetChatLabeled adds or removes one chat from one list.
func (s *Store) SetChatLabeled(ctx context.Context, chatJID, labelID string, labeled bool) error {
	if strings.TrimSpace(chatJID) == "" || strings.TrimSpace(labelID) == "" {
		return errors.New("chat_jid and label_id are required")
	}
	chatJID = s.canonicalChatJID(ctx, chatJID)
	if !labeled {
		_, err := s.db.ExecContext(ctx, `DELETE FROM chat_labels WHERE label_id=? AND chat_jid=?`, labelID, chatJID)
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO chat_labels(label_id,chat_jid) VALUES(?,?) ON CONFLICT DO NOTHING`, labelID, chatJID)
	return err
}

// ChatLabelIDs reports which lists a chat belongs to.
func (s *Store) ChatLabelIDs(ctx context.Context, chatJID string) ([]string, error) {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	rows, err := s.db.QueryContext(ctx, `SELECT label_id FROM chat_labels WHERE chat_jid=? ORDER BY label_id`, chatJID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// NextLabelID picks an id for a list this device is creating. WhatsApp keys
// labels by a small integer, so the next free one keeps this device's choice
// from colliding with a list the account already has.
func (s *Store) NextLabelID(ctx context.Context) (string, error) {
	var highest sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(CAST(id AS INTEGER)) FROM labels`).Scan(&highest); err != nil {
		return "", err
	}
	next := int64(1)
	if highest.Valid && highest.Int64 >= 1 {
		next = highest.Int64 + 1
	}
	return strconv.FormatInt(next, 10), nil
}

// ArchivedChatCount reports how many conversations are put away.
func (s *Store) ArchivedChatCount(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM chats c WHERE c.archived=1
 AND c.jid NOT LIKE '%@broadcast' AND c.jid NOT LIKE '%@newsletter'`).Scan(&count)
	return count, err
}

// UnreadMessageCount is the exact unread total shown on an account switcher.
// Archived chats and non-chat broadcast/newsletter rows are intentionally not
// included, matching the main conversation list.
func (s *Store) UnreadMessageCount(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(unread_count),0) FROM chats
 WHERE archived=0 AND unread_count>0
 AND jid NOT LIKE '%@broadcast' AND jid NOT LIKE '%@newsletter'`).Scan(&count)
	return count, err
}

func (s *Store) SaveMediaPayload(ctx context.Context, chatJID, messageID string, payload []byte) error {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	if chatJID == "" || messageID == "" || len(payload) == 0 {
		return errors.New("chat_jid, message_id, and payload are required")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO media_payloads(chat_jid,message_id,payload)
 SELECT ?,?,? WHERE NOT EXISTS (SELECT 1 FROM messages WHERE chat_jid=? AND id=? AND kind='view_once')
 ON CONFLICT(chat_jid,message_id) DO UPDATE SET payload=excluded.payload`, chatJID, messageID, payload, chatJID, messageID)
	return err
}

// StickersWithoutMediaSha answers the rows whose sticker file has not been
// identified yet, newest first, with the stored payload the hash comes out of.
// Bounded, because this runs on the way to drawing a picker.
func (s *Store) StickersWithoutMediaSha(ctx context.Context, limit int) ([]StickerPayload, error) {
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := s.db.QueryContext(ctx, `SELECT m.chat_jid,m.id,p.payload
	 FROM messages m JOIN media_payloads p ON p.chat_jid=m.chat_jid AND p.message_id=m.id
	 WHERE m.kind='sticker' AND m.media_sha='' AND m.revoked=0
	 ORDER BY m.timestamp DESC,m.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	pending := []StickerPayload{}
	for rows.Next() {
		var item StickerPayload
		if err := rows.Scan(&item.ChatJID, &item.MessageID, &item.Payload); err != nil {
			return nil, err
		}
		pending = append(pending, item)
	}
	return pending, rows.Err()
}

// StickerPayload is one sticker message and the bytes its identity is read from.
type StickerPayload struct {
	ChatJID   string
	MessageID string
	Payload   []byte
}

// SetMediaSha records the identity of a message's media file.
func (s *Store) SetMediaSha(ctx context.Context, chatJID, messageID, sha string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE messages SET media_sha=? WHERE chat_jid=? AND id=?`,
		sha, s.canonicalChatJID(ctx, chatJID), messageID)
	return err
}

func (s *Store) MediaPayload(ctx context.Context, chatJID, messageID string) ([]byte, bool, error) {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	var payload []byte
	err := s.db.QueryRowContext(ctx, `SELECT payload FROM media_payloads WHERE chat_jid=? AND message_id=?`, chatJID, messageID).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	return payload, err == nil, err
}

// ScheduleMessage stores a message to send later. The caller supplies the id so
// the window can name the row it has just made without waiting to be told.
func (s *Store) ScheduleMessage(ctx context.Context, msg model.ScheduledMessage) error {
	if strings.TrimSpace(msg.ID) == "" || strings.TrimSpace(msg.ChatJID) == "" {
		return errors.New("a scheduled message needs an id and a conversation")
	}
	if strings.TrimSpace(msg.Text) == "" {
		return errors.New("a scheduled message needs something to say")
	}
	if msg.SendAt <= 0 {
		return errors.New("a scheduled message needs a time to go")
	}
	if msg.CreatedAt == 0 {
		msg.CreatedAt = time.Now().UnixMilli()
	}
	chatJID := s.canonicalChatJID(ctx, msg.ChatJID)
	// The chat list is built from the chats table, so a message scheduled to
	// somebody who has never been written to needs a row to hang off. Nothing
	// but the identifier is known yet; the title is derived from it until the
	// contact or a message supplies a better one.
	if _, err := s.db.ExecContext(ctx, `INSERT INTO chats(jid,title)
	 VALUES(?,substr(?,1,instr(?,'@')-1)) ON CONFLICT(jid) DO NOTHING`,
		chatJID, chatJID, chatJID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO scheduled_messages
	 (id,chat_jid,text,send_at,created_at) VALUES(?,?,?,?,?)
	 ON CONFLICT(id) DO UPDATE SET chat_jid=excluded.chat_jid,text=excluded.text,send_at=excluded.send_at`,
		msg.ID, chatJID, msg.Text, msg.SendAt, msg.CreatedAt)
	return err
}

// ScheduledMessages lists what is still waiting to go, soonest first. An empty
// chatJID asks for every conversation, which is what the window shows when it
// lists everything the account owes.
func (s *Store) ScheduledMessages(ctx context.Context, chatJID string) ([]model.ScheduledMessage, error) {
	query := `SELECT m.id,m.chat_jid,COALESCE(c.title,''),m.text,m.send_at,m.created_at,m.error
	 FROM scheduled_messages m LEFT JOIN chats c ON c.jid=m.chat_jid
	 WHERE m.sent_at=0`
	args := []any{}
	if strings.TrimSpace(chatJID) != "" {
		query += ` AND m.chat_jid=?`
		args = append(args, s.canonicalChatJID(ctx, chatJID))
	}
	query += ` ORDER BY m.send_at ASC, m.id ASC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	scheduled := []model.ScheduledMessage{}
	for rows.Next() {
		var msg model.ScheduledMessage
		if err := rows.Scan(&msg.ID, &msg.ChatJID, &msg.ChatTitle, &msg.Text, &msg.SendAt, &msg.CreatedAt, &msg.Error); err != nil {
			return nil, err
		}
		scheduled = append(scheduled, msg)
	}
	return scheduled, rows.Err()
}

// DueScheduledMessages is what should already have gone by the given moment,
// oldest first so a queue that built up while the app was closed goes out in
// the order it was written.
func (s *Store) DueScheduledMessages(ctx context.Context, now int64) ([]model.ScheduledMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,chat_jid,text,send_at,created_at,error
	 FROM scheduled_messages WHERE sent_at=0 AND send_at<=? ORDER BY send_at ASC, id ASC`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	due := []model.ScheduledMessage{}
	for rows.Next() {
		var msg model.ScheduledMessage
		if err := rows.Scan(&msg.ID, &msg.ChatJID, &msg.Text, &msg.SendAt, &msg.CreatedAt, &msg.Error); err != nil {
			return nil, err
		}
		due = append(due, msg)
	}
	return due, rows.Err()
}

// MarkScheduledSent records that a waiting message went, and which message it
// became. The row is kept rather than deleted so a second sweep cannot send the
// same words twice.
func (s *Store) MarkScheduledSent(ctx context.Context, id, messageID string, at int64) error {
	if at <= 0 {
		at = time.Now().UnixMilli()
	}
	_, err := s.db.ExecContext(ctx, `UPDATE scheduled_messages SET sent_at=?,message_id=?,error=''
	 WHERE id=? AND sent_at=0`, at, messageID, id)
	return err
}

// MarkScheduledFailed keeps a message in the queue and remembers why it did not
// go. A conversation that could not be reached now is usually reachable later,
// and dropping the message would lose words nobody has a copy of.
func (s *Store) MarkScheduledFailed(ctx context.Context, id, reason string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE scheduled_messages SET error=? WHERE id=? AND sent_at=0`, reason, id)
	return err
}

// CancelScheduledMessage removes one that has not gone yet. A message already
// sent is a message in a conversation, and this cannot reach it.
func (s *Store) CancelScheduledMessage(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM scheduled_messages WHERE id=? AND sent_at=0`, id)
	if err != nil {
		return err
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		return errors.New("that message has either gone already or was never scheduled")
	}
	return nil
}

func (s *Store) MarkChatRead(ctx context.Context, chatJID string) error {
	return s.MarkChatReadThrough(ctx, chatJID, time.Now().UnixMilli())
}

// MarkChatReadThrough applies a historical linked-device read action only when
// it covers the newest activity stored for the chat. Full app-state replay
// contains old actions which must not clear messages that arrived afterward.
func (s *Store) MarkChatReadThrough(ctx context.Context, chatJID string, through int64) error {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	if through <= 0 {
		through = time.Now().UnixMilli()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET status='read'
	 WHERE chat_jid=? AND from_me=0 AND timestamp<=? AND status NOT IN ('read','played')`, chatJID, through); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE chats SET
	 unread_count=CASE
	  WHEN EXISTS(SELECT 1 FROM messages r WHERE r.chat_jid=chats.jid AND r.from_me=0 AND r.status IN ('read','played'))
	  THEN (SELECT COUNT(*) FROM messages m WHERE m.chat_jid=chats.jid AND m.from_me=0
	        AND m.kind NOT IN ('unknown','system','timer','') AND m.timestamp>(
	          SELECT MAX(r.timestamp) FROM messages r WHERE r.chat_jid=chats.jid AND r.from_me=0 AND r.status IN ('read','played')))
	  WHEN last_message_at<=? THEN 0 ELSE unread_count END,
	 read_through_at=MAX(read_through_at,?)
	 WHERE jid=?`, through, through, chatJID); err != nil {
		return err
	}
	return tx.Commit()
}

// ApplyHistoryReadState records what a conversation snapshot says about how
// far the account has read. WhatsApp counts the unread messages of a chat on
// the phone; history carries that number but nothing about the individual
// messages, which all arrive looking merely received. Every message older than
// the newest unreadCount of them was therefore read somewhere else, and saying
// so is what stops a freshly linked device from showing badges on chats the
// phone considers finished.
//
// through bounds what the snapshot describes: it is the conversation's own
// last message time, so messages that arrived after the phone assembled it are
// never marked read.
func (s *Store) ApplyHistoryReadState(ctx context.Context, chatJID string, unreadCount int, through int64) error {
	if through <= 0 || unreadCount < 0 {
		return nil
	}
	chatJID = s.canonicalChatJID(ctx, chatJID)
	var boundary int64
	// The message one past the unread ones is the newest the phone has read.
	// An empty answer means this device holds fewer messages than the phone
	// counts as unread, so there is nothing here that was read.
	err := s.db.QueryRowContext(ctx, `SELECT timestamp FROM messages
	 WHERE chat_jid=? AND from_me=0 AND kind NOT IN ('unknown','system','timer','') AND timestamp<=?
	 ORDER BY timestamp DESC LIMIT 1 OFFSET ?`, chatJID, through, unreadCount).Scan(&boundary)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.MarkChatReadThrough(ctx, chatJID, boundary)
}

// RecalculateUnreadCounts repairs cached chat totals from receipt state while
// preserving WhatsApp snapshot totals for chats that have no local incoming
// read boundary. Outgoing read receipts are deliberately ignored.
func (s *Store) RecalculateUnreadCounts(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE chats SET unread_count=(
	 SELECT COUNT(*) FROM messages m WHERE m.chat_jid=chats.jid AND m.from_me=0
	 AND m.kind NOT IN ('unknown','system','timer','') AND m.timestamp>(
	  SELECT MAX(r.timestamp) FROM messages r WHERE r.chat_jid=chats.jid AND r.from_me=0 AND r.status IN ('read','played')))
	 WHERE EXISTS(SELECT 1 FROM messages r WHERE r.chat_jid=chats.jid AND r.from_me=0 AND r.status IN ('read','played'))`)
	return err
}

func (s *Store) RecalculateChatUnread(ctx context.Context, chatJID string) error {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	_, err := s.db.ExecContext(ctx, `UPDATE chats SET unread_count=(
	 SELECT COUNT(*) FROM messages m WHERE m.chat_jid=chats.jid AND m.from_me=0
	 AND m.kind NOT IN ('unknown','system','timer','') AND m.timestamp>(
	  SELECT MAX(r.timestamp) FROM messages r WHERE r.chat_jid=chats.jid AND r.from_me=0 AND r.status IN ('read','played')))
	 WHERE jid=? AND EXISTS(SELECT 1 FROM messages r WHERE r.chat_jid=chats.jid AND r.from_me=0 AND r.status IN ('read','played'))`, chatJID)
	return err
}

// chatIdentityUpsertSQL creates a conversation row or merges its identity:
// title, avatar, latest activity time, and the group flag. The trailing
// parameter carries the caller's raw title so an empty title never replaces a
// known one. Conversation settings are inserted for new rows only.
const chatIdentityUpsertSQL = `INSERT INTO chats(jid,title,avatar_path,last_message_at,unread_count,muted_until,pinned,pinned_at,favorite,archived,is_group)
 VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(jid) DO UPDATE SET
 title=CASE WHEN ?<>'' THEN excluded.title ELSE chats.title END,
 avatar_path=CASE WHEN excluded.avatar_path<>'' THEN excluded.avatar_path ELSE chats.avatar_path END,
 last_message_at=MAX(chats.last_message_at,excluded.last_message_at),
 is_group=MAX(chats.is_group,excluded.is_group)`

// chatSnapshotUpsertSQL additionally applies WhatsApp's conversation settings.
// A snapshot may lower the unread count when it covers at least the newest
// activity already stored. An older snapshot must not erase newer live
// messages; favorite is synchronised separately through app state. History's
// pin field is a bootstrap hint, not a versioned action: once app state has
// supplied a pin OR an unpin, delayed history must not replace it.
const chatSnapshotUpsertSQL = chatIdentityUpsertSQL + `,
 unread_count=CASE WHEN excluded.last_message_at>=chats.last_message_at THEN excluded.unread_count ELSE chats.unread_count END,
 muted_until=excluded.muted_until,
 pinned=CASE WHEN chats.pin_action_at=0 THEN excluded.pinned ELSE chats.pinned END,
 pinned_at=CASE WHEN chats.pin_action_at=0 THEN excluded.pinned_at ELSE chats.pinned_at END,
 archived=excluded.archived`

// UpsertChat ensures a conversation exists and merges its identity details.
// Callers such as directory sync, group metadata events, and contact
// resolution do not know the current mute, pin, archive, or unread state, so
// those settings are preserved on existing rows. Use ApplyChatSnapshot for
// authoritative conversation state from WhatsApp.
// MarkChatUnread puts one unread message back so the conversation shows as
// unread, which is what "mark as unread" means in the interface.
func (s *Store) MarkChatUnread(ctx context.Context, chatJID string) error {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	_, err := s.db.ExecContext(ctx, `UPDATE chats SET unread_count=MAX(unread_count,1) WHERE jid=?`, chatJID)
	return err
}

func (s *Store) UpsertChat(ctx context.Context, chat model.Chat) error {
	return s.upsertChat(ctx, chat, chatIdentityUpsertSQL)
}

// ApplyChatSnapshot stores an authoritative conversation snapshot, as
// delivered by an initial, recent, or full WhatsApp history sync. Mute and
// archive state replace local values; pin state only seeds chats for which no
// explicit app-state pin/unpin has been received.
func (s *Store) ApplyChatSnapshot(ctx context.Context, chat model.Chat) error {
	return s.upsertChat(ctx, chat, chatSnapshotUpsertSQL)
}

func (s *Store) upsertChat(ctx context.Context, chat model.Chat, query string) error {
	if chat.JID == "" {
		return errors.New("chat jid is required")
	}
	chat.JID = s.canonicalChatJID(ctx, chat.JID)
	title := strings.TrimSpace(chat.Title)
	titleForInsert := title
	if titleForInsert == "" {
		titleForInsert = displayJID(chat.JID)
	}
	_, err := s.db.ExecContext(ctx, query,
		chat.JID, titleForInsert, chat.AvatarPath, chat.LastMessageAt, chat.UnreadCount, chat.MutedUntil, chat.Pinned, chat.PinnedAt, chat.Favorite, chat.Archived, chat.IsGroup, title)
	return err
}

func (s *Store) UpdateChatTitle(ctx context.Context, jid, title string) error {
	if jid == "" || strings.TrimSpace(title) == "" {
		return nil
	}
	jid = s.canonicalChatJID(ctx, jid)
	_, err := s.db.ExecContext(ctx, `UPDATE chats SET title=? WHERE jid=?`, title, jid)
	return err
}

// SetLocalChatTitle stores an operator-supplied label separately from names
// synchronized by WhatsApp, so future directory/history updates cannot replace
// it. The linked-device protocol cannot write the phone's address book.
func (s *Store) SetLocalChatTitle(ctx context.Context, jid, title string) error {
	title = strings.TrimSpace(title)
	if jid == "" || title == "" {
		return errors.New("jid and title are required")
	}
	jid = s.canonicalChatJID(ctx, jid)
	_, err := s.db.ExecContext(ctx, `UPDATE chats SET local_title=? WHERE jid=?`, title, jid)
	return err
}

// UpdateChatTitleIfPlaceholder applies a weak identity (for example a push or
// verified-business name) only while the stored title is still the raw JID.
// Saved address-book names are stronger and must never be replaced here.
func (s *Store) UpdateChatTitleIfPlaceholder(ctx context.Context, jid, title string) error {
	title = strings.TrimSpace(title)
	if jid == "" || title == "" {
		return nil
	}
	jid = s.canonicalChatJID(ctx, jid)
	_, err := s.db.ExecContext(ctx, `UPDATE chats SET title=?
	 WHERE jid=? AND (TRIM(title)='' OR title=substr(jid,1,instr(jid,'@')-1))`, title, jid)
	return err
}

// ListPlaceholderContactJIDs returns direct conversations whose only local
// identity is their protocol identifier. The WhatsApp client can enrich these
// in one batched user-info request after connecting.
func (s *Store) ListPlaceholderContactJIDs(ctx context.Context, limit int) ([]string, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT jid FROM chats
	 WHERE is_group=0
	   AND (jid LIKE '%@lid' OR jid LIKE '%@s.whatsapp.net')
	   AND (TRIM(title)='' OR title=substr(jid,1,instr(jid,'@')-1))
	 ORDER BY last_message_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]string, 0)
	for rows.Next() {
		var jid string
		if err := rows.Scan(&jid); err != nil {
			return nil, err
		}
		result = append(result, jid)
	}
	return result, rows.Err()
}

func (s *Store) UpdateChatAvatar(ctx context.Context, jid, path string) error {
	jid = s.canonicalChatJID(ctx, jid)
	_, err := s.db.ExecContext(ctx, `INSERT INTO chats(jid,title,avatar_path) VALUES(?,?,?)
	 ON CONFLICT(jid) DO UPDATE SET avatar_path=excluded.avatar_path`, jid, displayJID(jid), path)
	return err
}

func (s *Store) UpdateChatPinned(ctx context.Context, jid string, pinned bool) error {
	return s.UpdateChatPinnedAt(ctx, jid, pinned, time.Now().UnixMilli())
}

// UpdateChatPinnedAt stores both the pin state and WhatsApp's action time so
// multiple pinned chats appear in the same order as on other linked devices.
// Unlike pinned_at (the display order, zero for unpinned), pin_action_at also
// remembers unpins. Older actions and delayed history cannot resurrect pins.
func (s *Store) UpdateChatPinnedAt(ctx context.Context, jid string, pinned bool, pinnedAt int64) error {
	if jid == "" {
		return errors.New("chat jid is required")
	}
	jid = s.canonicalChatJID(ctx, jid)
	actionAt := max(pinnedAt, 1) // Missing timestamps still mark an explicit action.
	if !pinned {
		pinnedAt = 0
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO chats(jid,title,pinned,pinned_at,pin_action_at) VALUES(?,?,?,?,?)
	 ON CONFLICT(jid) DO UPDATE SET pinned=excluded.pinned,pinned_at=excluded.pinned_at,pin_action_at=excluded.pin_action_at
	 WHERE excluded.pin_action_at>=chats.pin_action_at`, jid, displayJID(jid), pinned, pinnedAt, actionAt)
	return err
}

func (s *Store) UpdateChatMuted(ctx context.Context, jid string, mutedUntil int64) error {
	if jid == "" {
		return errors.New("chat jid is required")
	}
	jid = s.canonicalChatJID(ctx, jid)
	_, err := s.db.ExecContext(ctx, `INSERT INTO chats(jid,title,muted_until) VALUES(?,?,?)
 ON CONFLICT(jid) DO UPDATE SET muted_until=excluded.muted_until`, jid, displayJID(jid), mutedUntil)
	return err
}

func (s *Store) UpdateChatArchived(ctx context.Context, jid string, archived bool) error {
	if jid == "" {
		return errors.New("chat jid is required")
	}
	jid = s.canonicalChatJID(ctx, jid)
	_, err := s.db.ExecContext(ctx, `INSERT INTO chats(jid,title,archived) VALUES(?,?,?)
 ON CONFLICT(jid) DO UPDATE SET archived=excluded.archived`, jid, displayJID(jid), archived)
	return err
}

// ExportChatTranscript walks a conversation oldest-first and writes it in the
// plain-text shape WhatsApp itself exports, one line per message.
//
// The rows are streamed rather than collected: a long conversation is tens of
// thousands of messages, and holding all of them to join at the end would cost
// far more than the file itself.
func (s *Store) ExportChatTranscript(ctx context.Context, chatJID string, write func(string) error) error {
	if strings.TrimSpace(chatJID) == "" {
		return errors.New("chat_jid is required")
	}
	chatJID = s.canonicalChatJID(ctx, chatJID)
	rows, err := s.db.QueryContext(ctx, `SELECT timestamp,sender_name,sender_jid,from_me,kind,body,media_name,revoked
	 FROM messages WHERE chat_jid=? ORDER BY timestamp ASC,id ASC`, chatJID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			timestamp  int64
			senderName string
			senderJID  string
			fromMe     bool
			kind       string
			body       string
			mediaName  string
			revoked    bool
		)
		if err := rows.Scan(&timestamp, &senderName, &senderJID, &fromMe, &kind, &body, &mediaName, &revoked); err != nil {
			return err
		}
		author := strings.TrimSpace(senderName)
		if fromMe {
			author = "You"
		} else if author == "" {
			author = displayJID(senderJID)
		}
		text := strings.TrimSpace(body)
		switch {
		case revoked:
			text = "This message was deleted"
		case text == "" && strings.TrimSpace(mediaName) != "":
			text = mediaName + " (file attached)"
		case text == "":
			// A row with neither text nor a filename is still worth a line, so
			// the transcript keeps the same shape as the conversation.
			label := strings.TrimSpace(kind)
			if label == "" || label == "text" {
				label = "message"
			}
			text = "<" + label + " omitted>"
		}
		line := fmt.Sprintf("[%s] %s: %s\n",
			time.UnixMilli(timestamp).Format("02/01/2006, 15:04:05"), author, text)
		if err := write(line); err != nil {
			return err
		}
	}
	return rows.Err()
}

// SetChatDisappearing records the disappearing-message timer this account
// has just set for a conversation, in seconds (zero is off), and when. The
// owner's own change is kept whatever was kept before.
func (s *Store) SetChatDisappearing(ctx context.Context, chatJID string, seconds, setAt int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO chats(jid,title,disappearing_seconds,disappearing_set_at) VALUES(?,?,?,?)
	 ON CONFLICT(jid) DO UPDATE SET disappearing_seconds=excluded.disappearing_seconds,disappearing_set_at=excluded.disappearing_set_at`,
		chatJID, displayJID(chatJID), seconds, setAt)
	return err
}

// ChatDisappearing returns a conversation's disappearing-message timer in
// seconds and when it was set (Unix seconds, 0 when unknown). A chat not
// stored yet has none.
func (s *Store) ChatDisappearing(ctx context.Context, chatJID string) (seconds, setAt int64, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT disappearing_seconds,disappearing_set_at FROM chats WHERE jid=?`, chatJID).Scan(&seconds, &setAt)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	return seconds, setAt, err
}

// SetChatDisappearingAt records a timer set at setAt (Unix seconds) unless
// the kept one was set later, as WhatsApp's apps settle two changes that
// cross. A setting with no time (0) is taken as it comes. It reports
// whether the timer now differs from before.
func (s *Store) SetChatDisappearingAt(ctx context.Context, chatJID string, seconds, setAt int64) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var oldSeconds, oldSetAt int64
	err = tx.QueryRowContext(ctx, `SELECT disappearing_seconds,disappearing_set_at FROM chats WHERE jid=?`, chatJID).Scan(&oldSeconds, &oldSetAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if setAt != 0 && setAt < oldSetAt {
		return false, nil
	}
	if setAt == 0 {
		setAt = oldSetAt
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO chats(jid,title,disappearing_seconds,disappearing_set_at) VALUES(?,?,?,?)
	 ON CONFLICT(jid) DO UPDATE SET disappearing_seconds=excluded.disappearing_seconds,disappearing_set_at=excluded.disappearing_set_at`,
		chatJID, displayJID(chatJID), seconds, setAt); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return seconds != oldSeconds, nil
}

// FavoriteChatJIDs lists the chats currently marked favourite. WhatsApp carries
// favourites as one whole-list app-state action rather than a flag per chat, so
// changing one means sending all of them.
func (s *Store) FavoriteChatJIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT jid FROM chats WHERE favorite<>0 ORDER BY last_message_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jids := make([]string, 0, 8)
	for rows.Next() {
		var jid string
		if err := rows.Scan(&jid); err != nil {
			return nil, err
		}
		jids = append(jids, jid)
	}
	return jids, rows.Err()
}

// DeleteMessageForMe removes one message from this account's copy of the
// conversation, which is what WhatsApp's "Delete for me" does: the others in
// the chat keep theirs. What hangs off the message goes with it.
func (s *Store) DeleteMessageForMe(ctx context.Context, chatJID, messageID string) error {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	if strings.TrimSpace(chatJID) == "" || strings.TrimSpace(messageID) == "" {
		return errors.New("chat_jid and message_id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, statement := range []string{
		`DELETE FROM poll_votes WHERE chat_jid=? AND poll_id=?`,
		`DELETE FROM reactions WHERE chat_jid=? AND message_id=?`,
		`DELETE FROM message_pins WHERE chat_jid=? AND message_id=?`,
		`DELETE FROM media_payloads WHERE chat_jid=? AND message_id=?`,
		`DELETE FROM message_revisions WHERE chat_jid=? AND message_id=?`,
		`DELETE FROM message_receipts WHERE chat_jid=? AND message_id=?`,
		`DELETE FROM prompt_choices WHERE chat_jid=? AND message_id=?`,
		`DELETE FROM messages WHERE chat_jid=? AND id=?`,
		// The list reads its last line from the messages that are left.
		`UPDATE chats SET last_message_id='' WHERE jid=? AND last_message_id=?`,
	} {
		if _, err := tx.ExecContext(ctx, statement, chatJID, messageID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ClearChatMessages empties a conversation without removing it, which is what
// WhatsApp Web's "Clear chat" does: the row stays in the list, its history does
// not.
func (s *Store) ClearChatMessages(ctx context.Context, chatJID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, statement := range []string{
		`DELETE FROM poll_votes WHERE chat_jid=?`,
		`DELETE FROM reactions WHERE chat_jid=?`,
		`DELETE FROM message_pins WHERE chat_jid=?`,
		// By conversation, not by message id: the same id can appear in two
		// conversations, and clearing one used to take the other's attachment
		// payload with it, leaving a message that could never be downloaded.
		`DELETE FROM media_payloads WHERE chat_jid=?`,
		// Earlier versions of an edited message are the message too. Clearing a
		// conversation left them behind, because this table hangs off the chat
		// row rather than the message rows, and the chat row is kept here.
		`DELETE FROM message_revisions WHERE chat_jid=?`,
		// Who read a message goes with the message.
		`DELETE FROM message_receipts WHERE chat_jid=?`,
		`DELETE FROM prompt_choices WHERE chat_jid=?`,
		`DELETE FROM messages WHERE chat_jid=?`,
	} {
		if _, err := tx.ExecContext(ctx, statement, chatJID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE chats SET last_message_id='',last_message_at=0,last_message_preview='',
	 unread_count=0 WHERE jid=?`, chatJID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) UpdateChatFavorites(ctx context.Context, jids []string) error {
	for i := range jids {
		jids[i] = s.canonicalChatJID(ctx, jids[i])
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE chats SET favorite=0 WHERE favorite<>0`); err != nil {
		return err
	}
	for _, jid := range jids {
		jid = strings.TrimSpace(jid)
		if jid == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO chats(jid,title,favorite) VALUES(?,?,1)
		 ON CONFLICT(jid) DO UPDATE SET favorite=1`, jid, displayJID(jid)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) UpdateReceipt(ctx context.Context, chatJID string, ids []string, status string, timestamp int64) error {
	if len(ids) == 0 {
		return nil
	}
	chatJID = s.canonicalChatJID(ctx, chatJID)
	if status != "sent" && status != "delivered" && status != "read" && status != "played" {
		return fmt.Errorf("invalid receipt status %q", status)
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(ids)), ",")
	if timestamp <= 0 {
		timestamp = time.Now().UnixMilli()
	}
	assignment := `status=CASE
	 WHEN status='played' THEN status
	 WHEN status='read' AND ? IN ('sent','delivered') THEN status
	 WHEN status='delivered' AND ?='sent' THEN status
	 ELSE ? END`
	args := make([]any, 0, len(ids)+8)
	args = append(args, status, status, status)
	switch status {
	case "delivered":
		assignment += `,delivered_at=CASE WHEN delivered_at=0 OR ?<delivered_at THEN ? ELSE delivered_at END`
		args = append(args, timestamp, timestamp)
	case "read":
		assignment += `,read_at=CASE WHEN read_at=0 OR ?<read_at THEN ? ELSE read_at END,delivered_at=CASE WHEN delivered_at=0 THEN ? ELSE delivered_at END`
		args = append(args, timestamp, timestamp, timestamp)
	case "played":
		assignment += `,played_at=CASE WHEN played_at=0 OR ?<played_at THEN ? ELSE played_at END,read_at=CASE WHEN read_at=0 THEN ? ELSE read_at END,delivered_at=CASE WHEN delivered_at=0 THEN ? ELSE delivered_at END`
		args = append(args, timestamp, timestamp, timestamp, timestamp)
	}
	args = append(args, chatJID)
	for _, id := range ids {
		args = append(args, id)
	}
	// A later milestone implies the earlier ones. When WhatsApp omitted an
	// intermediate receipt, use the known upper-bound rather than hiding it.
	_, err := s.db.ExecContext(ctx, `UPDATE messages SET `+assignment+` WHERE chat_jid=? AND id IN (`+placeholders+`)`, args...)
	return err
}

// RecordParticipantReceipt notes that one group member's phone reported a
// message as delivered, read or played. A later step implies the earlier ones,
// because WhatsApp does not always send each. The earliest time of each step is
// kept, as receipts can arrive more than once and out of order.
func (s *Store) RecordParticipantReceipt(ctx context.Context, chatJID string, ids []string, participantJID, status string, timestamp int64) error {
	chatJID = s.canonicalChatJID(ctx, strings.TrimSpace(chatJID))
	participantJID = strings.TrimSpace(participantJID)
	if chatJID == "" || participantJID == "" || len(ids) == 0 {
		return nil
	}
	if timestamp <= 0 {
		timestamp = time.Now().UnixMilli()
	}
	var delivered, read, played int64
	switch status {
	case "played":
		played, read, delivered = timestamp, timestamp, timestamp
	case "read":
		read, delivered = timestamp, timestamp
	case "delivered":
		delivered = timestamp
	default:
		return fmt.Errorf("invalid receipt status %q", status)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		if id == "" {
			continue
		}
		// A receipt for a conversation this profile does not have is dropped
		// rather than failing on the missing chat row.
		if _, err := tx.ExecContext(ctx, `INSERT INTO message_receipts
		 (chat_jid,message_id,participant_jid,delivered_at,read_at,played_at)
		 SELECT ?,?,?,?,?,? WHERE EXISTS(SELECT 1 FROM chats WHERE jid=?)
		 ON CONFLICT(chat_jid,message_id,participant_jid) DO UPDATE SET
		 delivered_at=CASE WHEN excluded.delivered_at>0 AND (delivered_at=0 OR excluded.delivered_at<delivered_at) THEN excluded.delivered_at ELSE delivered_at END,
		 read_at=CASE WHEN excluded.read_at>0 AND (read_at=0 OR excluded.read_at<read_at) THEN excluded.read_at ELSE read_at END,
		 played_at=CASE WHEN excluded.played_at>0 AND (played_at=0 OR excluded.played_at<played_at) THEN excluded.played_at ELSE played_at END`,
			chatJID, id, participantJID, delivered, read, played, chatJID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// MessageReceipts lists how far each group member got with one message.
// Members with no receipt yet are not listed.
func (s *Store) MessageReceipts(ctx context.Context, chatJID, messageID string) ([]model.ParticipantReceipt, error) {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	rows, err := s.db.QueryContext(ctx, `SELECT participant_jid,delivered_at,read_at,played_at
	 FROM message_receipts WHERE chat_jid=? AND message_id=? ORDER BY participant_jid`, chatJID, messageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	receipts := []model.ParticipantReceipt{}
	for rows.Next() {
		var receipt model.ParticipantReceipt
		if err := rows.Scan(&receipt.JID, &receipt.DeliveredAt, &receipt.ReadAt, &receipt.PlayedAt); err != nil {
			return nil, err
		}
		receipts = append(receipts, receipt)
	}
	return receipts, rows.Err()
}

func (s *Store) UpsertCallLog(ctx context.Context, call model.CallLog) error {
	if call.ID == "" {
		return errors.New("call id is required")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO call_logs(id,peer_jid,timestamp,duration,incoming,video,result)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET
 peer_jid=excluded.peer_jid,timestamp=excluded.timestamp,duration=excluded.duration,
 incoming=excluded.incoming,video=excluded.video,result=excluded.result`,
		call.ID, call.PeerJID, call.Timestamp, call.Duration, call.Incoming, call.Video, call.Result)
	return err
}

func (s *Store) ListCallLogs(ctx context.Context, limit int) ([]model.CallLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT l.id,l.peer_jid,COALESCE(NULLIF(c.local_title,''),c.title,''),COALESCE(c.avatar_path,''),
 l.timestamp,l.duration,l.incoming,l.video,l.result
 FROM call_logs l LEFT JOIN chats c ON c.jid=l.peer_jid
 ORDER BY l.timestamp DESC,l.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]model.CallLog, 0)
	for rows.Next() {
		var call model.CallLog
		if err := rows.Scan(&call.ID, &call.PeerJID, &call.PeerName, &call.PeerAvatarPath, &call.Timestamp, &call.Duration, &call.Incoming, &call.Video, &call.Result); err != nil {
			return nil, err
		}
		result = append(result, call)
	}
	return result, rows.Err()
}

func (s *Store) Metadata(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM metadata WHERE key=?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return value, err == nil, err
}

func (s *Store) SetMetadata(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO metadata(key,value) VALUES(?,?)
 ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// UpsertReaction records what one person left on one message.
//
// History synchronisation replays reactions that have since been changed or
// taken back, and it arrives long after the live event did. An older reaction
// therefore never replaces a newer one, in either direction: a stale emoji does
// not overwrite the current one, and a stale removal does not clear it. A
// reaction with no timestamp is treated as current, because that is what a live
// event without one means.
func (s *Store) UpsertReaction(ctx context.Context, r model.Reaction) error {
	_, err := s.UpsertReactionChanged(ctx, r)
	return err
}

// UpsertReactionChanged distinguishes fresh reactions from replayed events.
func (s *Store) UpsertReactionChanged(ctx context.Context, r model.Reaction) (bool, error) {
	r.ChatJID = s.canonicalChatJID(ctx, r.ChatJID)
	if r.Emoji == "" {
		result, err := s.db.ExecContext(ctx, `DELETE FROM reactions
 WHERE chat_jid=? AND message_id=? AND sender_jid=? AND (?=0 OR timestamp<=?)`,
			r.ChatJID, r.MessageID, r.SenderJID, r.Timestamp, r.Timestamp)
		if err != nil {
			return false, err
		}
		changed, err := result.RowsAffected()
		return changed > 0, err
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO reactions(chat_jid,message_id,sender_jid,emoji,timestamp) VALUES(?,?,?,?,?)
 ON CONFLICT(chat_jid,message_id,sender_jid) DO UPDATE SET emoji=excluded.emoji,timestamp=excluded.timestamp
 WHERE (excluded.timestamp=0 OR excluded.timestamp>=reactions.timestamp)
 AND (excluded.emoji<>reactions.emoji OR excluded.timestamp<>reactions.timestamp)`,
		r.ChatJID, r.MessageID, r.SenderJID, r.Emoji, r.Timestamp)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed > 0, err
}

// recordRevision keeps what a message says before something replaces it.
//
// The caller passes the reason the text is about to stop being current, so the
// history reads as a sequence of replacements: "edited" for a correction and
// "deleted" for a revocation. Recording is skipped when the message holds
// nothing worth keeping, and a body identical to the newest recorded version is
// not stored twice, because history synchronisation can deliver the same
// correction more than once.
//
// chatJID must already be canonical.
func (s *Store) recordRevision(ctx context.Context, tx *sql.Tx, chatJID, messageID, reason string, at int64) error {
	var body, kind string
	err := tx.QueryRowContext(ctx,
		`SELECT body,kind FROM messages WHERE chat_jid=? AND id=?`, chatJID, messageID).Scan(&body, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(body) == "" {
		return nil
	}
	var latest sql.NullString
	var next int
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(revision),-1)+1,
                (SELECT body FROM message_revisions WHERE chat_jid=? AND message_id=? ORDER BY revision DESC LIMIT 1)
         FROM message_revisions WHERE chat_jid=? AND message_id=?`,
		chatJID, messageID, chatJID, messageID).Scan(&next, &latest); err != nil {
		return err
	}
	if latest.Valid && latest.String == body {
		return nil
	}
	if at <= 0 {
		at = time.Now().UnixMilli()
	}
	_, err = tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO message_revisions (chat_jid,message_id,revision,body,kind,recorded_at,reason)
         VALUES (?,?,?,?,?,?,?)`, chatJID, messageID, next, body, kind, at, reason)
	return err
}

// ListMessageRevisions returns every version a message has had, oldest first.
// The message's current body is not included: it is already on screen.
func (s *Store) ListMessageRevisions(ctx context.Context, chatJID, messageID string) ([]model.MessageRevision, error) {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	rows, err := s.db.QueryContext(ctx,
		`SELECT revision,body,kind,recorded_at,reason FROM message_revisions
         WHERE chat_jid=? AND message_id=? ORDER BY revision ASC`, chatJID, messageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	revisions := []model.MessageRevision{}
	for rows.Next() {
		revision := model.MessageRevision{ChatJID: chatJID, MessageID: messageID}
		if err := rows.Scan(&revision.Revision, &revision.Body, &revision.Kind,
			&revision.RecordedAt, &revision.Reason); err != nil {
			return nil, err
		}
		revisions = append(revisions, revision)
	}
	return revisions, rows.Err()
}

// MarkRevoked records what the message said before deleting it for everyone.
// The row keeps only the tombstone afterwards, so the recorded version is the
// one way back to the text.
// replyCopyDeleted stands for a reply's copy of a quote deleted for
// everyone; the SQL above spells it out too.
const replyCopyDeleted = "This message was deleted"

func (s *Store) MarkRevoked(ctx context.Context, chatJID, messageID string) error {
	return s.markRevoked(ctx, chatJID, messageID, true, nil, true)
}

// MarkRevokedBy is MarkRevoked for a deletion from someone who may take down
// only what they wrote: the message itself only when row is set, and only
// the replies' copies of it that name one of writers.
func (s *Store) MarkRevokedBy(ctx context.Context, chatJID, messageID string, row bool, writers []string) error {
	return s.markRevoked(ctx, chatJID, messageID, row, writers, false)
}

func (s *Store) markRevoked(ctx context.Context, chatJID, messageID string, row bool, writers []string, allCopies bool) error {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if row {
		if err := s.recordRevision(ctx, tx, chatJID, messageID, "deleted", 0); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE messages SET revoked=1,body='',mentions='',kind=CASE WHEN kind='view_once' THEN kind ELSE 'revoked' END WHERE chat_jid=? AND id=?`, chatJID, messageID); err != nil {
			return err
		}
	}
	// Replies that carry a copy of it, here or in another chat (a private
	// reply to a group's message), stop showing its words. Only copies of a
	// message of this chat: an ID is not unique across chats.
	// A copy that does not say its chat is taken to be of this one.
	query := `UPDATE messages SET reply_copy=?
 WHERE reply_to=? AND reply_copy<>'' AND reply_copy_chat IN (?,'')`
	args := []any{replyCopyDeleted, messageID, chatJID}
	if !allCopies {
		if len(writers) == 0 {
			return tx.Commit()
		}
		query += ` AND reply_copy_sender IN (?` + strings.Repeat(`,?`, len(writers)-1) + `)`
		for _, writer := range writers {
			args = append(args, writer)
		}
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return err
	}
	return tx.Commit()
}

// QuoteCopyWriters names who wrote a message of this chat, as the replies'
// copies of it record: every distinct writer they name, none when no reply
// carries one. It reads the copies MarkRevoked would change.
func (s *Store) QuoteCopyWriters(ctx context.Context, chatJID, messageID string) ([]string, error) {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT reply_copy_sender FROM messages
 WHERE reply_to=? AND reply_copy<>'' AND reply_copy_chat IN (?,'')`, messageID, chatJID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var writers []string
	for rows.Next() {
		var writer string
		if err := rows.Scan(&writer); err != nil {
			return nil, err
		}
		writers = append(writers, writer)
	}
	return writers, rows.Err()
}

// EditMessage replaces the body, keeping the version it replaces.
func (s *Store) EditMessage(ctx context.Context, chatJID, messageID, body string) error {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.recordRevision(ctx, tx, chatJID, messageID, "edited", 0); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE messages SET body=?,edited=1,
 link_url='',link_title='',link_description='',link_thumbnail=''
 WHERE chat_jid=? AND id=? AND revoked=0`, body, chatJID, messageID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return errors.New("message not found or already revoked")
	}
	return tx.Commit()
}

// RecordMessageRevision keeps the stored version of a message before an
// incoming correction replaces it. The message handler upserts rather than
// updating in place, so it records the old version itself.
func (s *Store) RecordMessageRevision(ctx context.Context, chatJID, messageID string, at int64) error {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.recordRevision(ctx, tx, chatJID, messageID, "edited", at); err != nil {
		return err
	}
	return tx.Commit()
}

// attachReactions loads the reactions for one page of messages with a single
// query. chatJID must already be canonical, as it is inside ListMessages.
func (s *Store) attachReactions(ctx context.Context, chatJID string, messages []model.Message) error {
	if len(messages) == 0 {
		return nil
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(messages)), ",")
	args := make([]any, 0, len(messages)+1)
	args = append(args, chatJID)
	index := make(map[string]int, len(messages))
	for i, message := range messages {
		args = append(args, message.ID)
		index[message.ID] = i
	}
	// Who reacted is shown by name in the panel that lists them. A saved
	// contact has a conversation of their own that names them; somebody known
	// only from inside a group is named by the messages they sent there.
	rows, err := s.db.QueryContext(ctx, `SELECT r.chat_jid,r.message_id,r.sender_jid,r.emoji,r.timestamp,
 COALESCE(CASE WHEN TRIM(c.local_title)<>'' THEN TRIM(c.local_title)
               WHEN TRIM(c.title)<>'' AND c.title<>substr(c.jid,1,instr(c.jid,'@')-1) THEN TRIM(c.title) END,
          (SELECT TRIM(s.sender_name) FROM messages s
            WHERE s.sender_jid=r.sender_jid AND TRIM(COALESCE(s.sender_name,''))<>''
            ORDER BY s.timestamp DESC LIMIT 1),
          ''),
 COALESCE(c.avatar_path,'')
 FROM reactions r LEFT JOIN chats c ON c.jid=r.sender_jid
 WHERE r.chat_jid=? AND r.message_id IN (`+placeholders+`) ORDER BY r.timestamp,r.sender_jid`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r model.Reaction
		if err := rows.Scan(&r.ChatJID, &r.MessageID, &r.SenderJID, &r.Emoji, &r.Timestamp,
			&r.SenderName, &r.SenderAvatarPath); err != nil {
			return err
		}
		if i, ok := index[r.MessageID]; ok {
			messages[i].Reactions = append(messages[i].Reactions, r)
		}
	}
	return rows.Err()
}

// SearchMessages answers both the sidebar's Messages group and the panel that
// searches one conversation. An empty chatJID spans every chat.
func (s *Store) SearchMessages(ctx context.Context, chatJID, query string, limit int) ([]model.Message, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return []model.Message{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	// A hit is only useful with the conversation it came from: the sidebar
	// labels every message result with the chat, as WhatsApp Web does.
	like := "%" + escapeLike(query) + "%"
	// A document is found by its filename, which is the only text a
	// file-only message carries.
	args := []any{like, like}
	scope := ""
	if chatJID = strings.TrimSpace(chatJID); chatJID != "" {
		scope = " AND m.chat_jid=?"
		args = append(args, s.canonicalChatJID(ctx, chatJID))
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, `SELECT m.id,m.chat_jid,m.sender_jid,m.sender_name,m.timestamp,m.kind,m.body,m.from_me,m.status,
 m.reply_to,m.edited,m.revoked,m.media_mime,m.media_name,m.media_path,m.media_thumbnail,m.media_size,
 COALESCE(`+chatTitleExpr+`,''),m.gif_playback
 FROM messages m LEFT JOIN chats c ON c.jid=m.chat_jid
 WHERE m.revoked=0
   AND m.chat_jid NOT LIKE '%@broadcast'
   AND m.chat_jid NOT LIKE '%@newsletter'
   AND (m.body LIKE ? ESCAPE '\' OR m.media_name LIKE ? ESCAPE '\')`+scope+`
 ORDER BY m.timestamp DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]model.Message, 0)
	for rows.Next() {
		var m model.Message
		if err := rows.Scan(&m.ID, &m.ChatJID, &m.SenderJID, &m.SenderName, &m.Timestamp, &m.Kind, &m.Body, &m.FromMe, &m.Status, &m.ReplyTo, &m.Edited, &m.Revoked, &m.MediaMIME, &m.MediaName, &m.MediaPath, &m.MediaThumbnail, &m.MediaSize, &m.ChatTitle, &m.GIFPlayback); err != nil {
			return nil, err
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

// SearchContacts answers the sidebar's Contacts group: people the address book
// knows who have no conversation in the list yet. Chats that already appear
// under Chats are excluded, so a person is never offered twice.
func (s *Store) SearchContacts(ctx context.Context, query string, limit int) ([]model.Contact, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return []model.Contact{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	like := "%" + escapeLike(query) + "%"
	rows, err := s.db.QueryContext(ctx, `SELECT c.jid, `+chatTitleExpr+`, c.avatar_path
 FROM chats c
 WHERE c.archived=0
   AND c.jid NOT LIKE '%@broadcast'
   AND c.jid NOT LIKE '%@newsletter'
   AND c.jid NOT LIKE '%@g.us'
   AND c.pinned=0 AND c.favorite=0
   AND NOT EXISTS (SELECT 1 FROM messages m WHERE m.chat_jid=c.jid)
   AND NOT EXISTS (SELECT 1 FROM chat_aliases a WHERE a.alias_jid=c.jid)
   AND (c.local_title LIKE ? ESCAPE '\' OR c.title LIKE ? ESCAPE '\')
 ORDER BY 2 COLLATE NOCASE LIMIT ?`, like, like, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]model.Contact, 0)
	for rows.Next() {
		var contact model.Contact
		if err := rows.Scan(&contact.JID, &contact.Name, &contact.AvatarPath); err != nil {
			return nil, err
		}
		if strings.TrimSpace(contact.Name) == "" {
			continue
		}
		// Only the legacy address carries a real number; a LID is an opaque
		// identity that would read as a phone number if it were shown.
		if at := strings.IndexByte(contact.JID, '@'); at > 0 && contact.JID[at+1:] == "s.whatsapp.net" {
			contact.Phone = contact.JID[:at]
		}
		items = append(items, contact)
	}
	return items, rows.Err()
}

func preview(m model.Message) string {
	// As WhatsApp's apps word it, and as the conversation shows it.
	if m.Revoked {
		if m.FromMe {
			return "You deleted this message"
		}
		return "This message was deleted"
	}
	if m.Kind == "view_once" {
		return "View once message"
	}
	if m.Kind == "scheduled" {
		return "Scheduled message"
	}
	if m.Kind == "timer" {
		// As the notice itself says it; the window names the other person.
		// ListChats says the same in SQL.
		switch {
		case m.FromMe && m.TimerSeconds > 0:
			return "You turned on disappearing messages"
		case m.FromMe:
			return "You turned off disappearing messages"
		case m.TimerSeconds > 0:
			return "Disappearing messages were turned on"
		default:
			return "Disappearing messages were turned off"
		}
	}
	if strings.TrimSpace(m.Body) != "" {
		return strings.TrimSpace(model.MentionDisplayText(m.Body, m.Mentions))
	}
	switch m.Kind {
	case "image":
		return "Image"
	case "video":
		return "Video"
	case "audio":
		return "Audio"
	case "document":
		return "Document"
	case "sticker":
		return "Sticker"
	}
	return "Message"
}

func displayJID(jid string) string {
	if at := strings.IndexByte(jid, '@'); at > 0 {
		return jid[:at]
	}
	return jid
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "%", "\\%")
	return strings.ReplaceAll(s, "_", "\\_")
}

// MediaCursor marks how far a media scan has progressed.
type MediaCursor struct {
	ChatJID   string
	MessageID string
}

// PendingThumbnail is a stored media message whose inline preview has not been
// extracted yet, together with the original message payload it came in.
type PendingThumbnail struct {
	ChatJID   string
	MessageID string
	Payload   []byte
}

// PendingLinkPreview is a stored text message whose YouTube card may need the
// thumbnail and metadata that were unavailable in the original history sync.
type PendingLinkPreview struct {
	ChatJID   string
	MessageID string
	Body      string
	LinkURL   string
}

// MessagesMissingThumbnails returns stored media messages that have no cached
// preview, ordered so that the returned cursor can continue the scan.
func (s *Store) MessagesMissingThumbnails(ctx context.Context, after MediaCursor, limit int) ([]PendingThumbnail, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `SELECT m.chat_jid,m.id,p.payload
 FROM messages m JOIN media_payloads p ON p.chat_jid=m.chat_jid AND p.message_id=m.id
 WHERE m.media_thumbnail='' AND m.kind IN ('image','video','sticker','document')
  AND (m.chat_jid,m.id) > (?,?)
 ORDER BY m.chat_jid,m.id LIMIT ?`, after.ChatJID, after.MessageID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]PendingThumbnail, 0, limit)
	for rows.Next() {
		var item PendingThumbnail
		if err := rows.Scan(&item.ChatJID, &item.MessageID, &item.Payload); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// MessagesForLinkPreviewBackfill returns link-bearing text messages. The
// caller restricts the scan to YouTube and may replace an older low-resolution
// cached card as well as fill a missing one.
func (s *Store) MessagesForLinkPreviewBackfill(ctx context.Context, after MediaCursor, limit int) ([]PendingLinkPreview, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `SELECT chat_jid,id,body,link_url FROM messages
 WHERE kind='text' AND (link_url<>'' OR body LIKE '%http://%' OR body LIKE '%https://%')
  AND (chat_jid,id) > (?,?)
 ORDER BY chat_jid,id LIMIT ?`, after.ChatJID, after.MessageID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]PendingLinkPreview, 0, limit)
	for rows.Next() {
		var item PendingLinkPreview
		if err := rows.Scan(&item.ChatJID, &item.MessageID, &item.Body, &item.LinkURL); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// UpdateLinkPreview replaces a message's cached card without changing its
// body, timestamp, delivery state, or conversation ordering.
func (s *Store) UpdateLinkPreview(ctx context.Context, chatJID, messageID, rawURL, title, description, thumbnail string) error {
	_, err := s.updateLinkPreview(ctx, chatJID, messageID, rawURL, title, description, thumbnail, nil)
	return err
}

// UpdateLinkPreviewForBody commits a resolved card only while the text that
// requested it is still current. A network response may arrive after an edit.
func (s *Store) UpdateLinkPreviewForBody(ctx context.Context, chatJID, messageID, body, rawURL, title, description, thumbnail string) (bool, error) {
	return s.updateLinkPreview(ctx, chatJID, messageID, rawURL, title, description, thumbnail, &body)
}

func (s *Store) updateLinkPreview(ctx context.Context, chatJID, messageID, rawURL, title, description, thumbnail string, expectedBody *string) (bool, error) {
	chatJID = s.canonicalChatJID(ctx, chatJID)
	body := ""
	if expectedBody != nil {
		body = *expectedBody
	}
	result, err := s.db.ExecContext(ctx, `UPDATE messages SET
 link_url=CASE WHEN ?<>'' THEN ? ELSE link_url END,
 link_title=CASE WHEN ?<>'' THEN ? ELSE link_title END,
 link_description=CASE WHEN ?<>'' THEN ? ELSE link_description END,
 link_thumbnail=CASE WHEN ?<>'' THEN ? ELSE link_thumbnail END
 WHERE chat_jid=? AND id=? AND revoked=0 AND (? OR body=?)`, rawURL, rawURL, title, title, description, description,
		thumbnail, thumbnail, chatJID, messageID, expectedBody == nil, body)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}

// MessageCursor marks how far a newest-first scan has progressed.
type MessageCursor struct {
	Timestamp int64
	MessageID string
}

// PendingMedia is an attachment that has not been downloaded yet.
type PendingMedia struct {
	ChatJID   string
	MessageID string
	Timestamp int64
	Kind      string
	Size      int64
}

// MessagesMissingMedia returns attachments with no local file, newest first,
// so the most useful ones are collected before the oldest.
func (s *Store) MessagesMissingMedia(ctx context.Context, after MessageCursor, limit int) ([]PendingMedia, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if after.Timestamp <= 0 {
		after.Timestamp = 1 << 62
	}
	rows, err := s.db.QueryContext(ctx, `SELECT chat_jid,id,timestamp,kind,media_size FROM messages
 WHERE media_path='' AND kind IN ('image','video','audio','document','sticker')
  AND (timestamp,id) < (?,?)
 ORDER BY timestamp DESC,id DESC LIMIT ?`, after.Timestamp, after.MessageID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]PendingMedia, 0, limit)
	for rows.Next() {
		var item PendingMedia
		if err := rows.Scan(&item.ChatJID, &item.MessageID, &item.Timestamp, &item.Kind, &item.Size); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// UpdateMediaThumbnail records the cached preview picture for one message.
func (s *Store) UpdateMediaThumbnail(ctx context.Context, chatJID, messageID, path string) error {
	if chatJID == "" || messageID == "" {
		return errors.New("chat_jid and message_id are required")
	}
	chatJID = s.canonicalChatJID(ctx, chatJID)
	_, err := s.db.ExecContext(ctx, `UPDATE messages SET media_thumbnail=? WHERE chat_jid=? AND id=?`, path, chatJID, messageID)
	return err
}

// UpdateMediaPath records a renderer-compatible cache file without changing
// the attachment payload kept in the media database.
func (s *Store) UpdateMediaPath(ctx context.Context, chatJID, messageID, path string) error {
	if chatJID == "" || messageID == "" {
		return errors.New("chat_jid and message_id are required")
	}
	chatJID = s.canonicalChatJID(ctx, chatJID)
	_, err := s.db.ExecContext(ctx, `UPDATE messages SET media_path=? WHERE chat_jid=? AND id=?`, path, chatJID, messageID)
	return err
}

// RecordPromptChoices remembers which answers a question offered. An answer
// can then be checked against the question it claims to answer, rather than
// only against the fact that this account sent something with that id: without
// this, any message of ours could be quoted and answered with any identifier.
func (s *Store) RecordPromptChoices(ctx context.Context, chatJID, messageID string, choiceIDs []string) error {
	if chatJID == "" || messageID == "" || len(choiceIDs) == 0 {
		return nil
	}
	chatJID = s.canonicalChatJID(ctx, chatJID)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, choice := range choiceIDs {
		if choice == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO prompt_choices (chat_jid,message_id,choice_id) VALUES (?,?,?)`,
			chatJID, messageID, choice); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PromptOffersChoice reports whether a question asked in this conversation
// offered this answer. A question whose choices were never recorded - one sent
// before they were kept, or by another client - answers false, so an answer to
// it is treated as unproven rather than as proven.
func (s *Store) PromptOffersChoice(ctx context.Context, chatJID, messageID, choiceID string) (bool, error) {
	if chatJID == "" || messageID == "" || choiceID == "" {
		return false, nil
	}
	chatJID = s.canonicalChatJID(ctx, chatJID)
	var found int
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM prompt_choices WHERE chat_jid=? AND message_id=? AND choice_id=?`,
		chatJID, messageID, choiceID).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
