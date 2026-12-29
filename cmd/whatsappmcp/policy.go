package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// kind sorts the daemon's methods by what offering one to an assistant hands
// over. The assistant reads messages that anyone can write, so what it is
// allowed to do is decided here by the account's owner, not by what a
// message asks for.
type kind int

const (
	// kindRead reads the account: chats, messages, contacts, settings.
	kindRead kind = iota
	// kindMessaging sends and receives messages, and what goes with them:
	// replies, reactions, edits, read receipts, media, polls.
	kindMessaging
	// kindChange changes the account, its chats, groups, channels, profile,
	// privacy and settings.
	kindChange
	// kindAccount concerns the linked device itself: exporting it with its
	// keys, unlinking it, linking it.
	kindAccount
)

// methodKinds names every method an assistant may be offered. A method not
// listed here - one added to the daemon later - is offered only with
// --allow-all, so nothing new reaches an assistant until it has been sorted
// into one of these.
var methodKinds = map[string]kind{
	// Reading.
	"bugreport.environment": kindRead, "calls.list": kindRead, "channel.messages": kindRead,
	"channels.list": kindRead, "chat.export": kindRead, "chat.info": kindRead,
	"chat.labels": kindRead, "chat.shared": kindRead, "chats.archived_count": kindRead,
	"chats.list": kindRead, "chats.unread_count": kindRead, "communities.list": kindRead,
	"community.info": kindRead, "contacts.blocked": kindRead, "contacts.shareable": kindRead,
	"event.info": kindRead, "group.info": kindRead, "group.invite_preview": kindRead,
	"group.invite_qr": kindRead, "group.requests.list": kindRead, "labels.list": kindRead,
	"media.shared": kindRead, "message.get": kindRead, "message.receipts": kindRead,
	"message.revisions": kindRead, "messages.list": kindRead, "messages.on_date": kindRead,
	"messages.scheduled": kindRead, "messages.search": kindRead, "messages.starred": kindRead,
	"notifications.get": kindRead, "poll.info": kindRead, "preferences.get": kindRead,
	"privacy.get": kindRead, "profile.get": kindRead, "rpc.discover": kindRead,
	"status.audience": kindRead, "status.audience_contacts": kindRead, "status.get": kindRead,
	"statuses.list": kindRead, "update.check": kindRead, "update.status": kindRead,

	// Sending and receiving messages.
	"chat.avatar": kindMessaging, "chat.read": kindMessaging, "chat.set_read": kindMessaging,
	"chat.typing": kindMessaging, "chats.mark_all_read": kindMessaging,
	"contact.presence.subscribe": kindMessaging, "contact.resolve": kindMessaging,
	"history.refresh": kindMessaging, "history.request": kindMessaging,
	"link.preview.refresh": kindMessaging, "message.answer_prompt": kindMessaging,
	"message.delete": kindMessaging, "message.download": kindMessaging, "message.edit": kindMessaging,
	"message.forward": kindMessaging, "message.pin": kindMessaging, "message.played": kindMessaging,
	"message.react": kindMessaging, "message.schedule": kindMessaging, "message.send": kindMessaging,
	"message.send_buttons": kindMessaging, "message.send_contact": kindMessaging,
	"message.send_list": kindMessaging, "message.send_media": kindMessaging, "message.star": kindMessaging,
	"message.unpin": kindMessaging, "message.unschedule": kindMessaging, "poll.create": kindMessaging,
	"poll.vote": kindMessaging, "sticker.send": kindMessaging,

	// Changing the account. link.preview is here because it fetches any
	// address it is given, from this computer.
	"bugreport.submit": kindChange, "channel.create": kindChange, "channel.follow": kindChange,
	"channel.follow_link": kindChange, "channel.mute": kindChange, "channel.post": kindChange,
	"chat.archive": kindChange, "chat.clear": kindChange, "chat.delete": kindChange,
	"chat.disappearing": kindChange, "chat.favorite": kindChange, "chat.label": kindChange,
	"chat.mute": kindChange, "chat.pin": kindChange, "community.create": kindChange,
	"community.description": kindChange, "community.link": kindChange,
	"connection.connect": kindChange, "connection.disconnect": kindChange,
	"contact.block": kindChange, "contact.save": kindChange, "group.create": kindChange,
	"group.invite_link": kindChange, "group.join_link": kindChange, "group.join_previewed": kindChange,
	"group.leave": kindChange, "group.members": kindChange, "group.requests.review": kindChange,
	"group.set_info": kindChange, "group.set_permission": kindChange, "group.set_photo": kindChange,
	"label.create": kindChange, "link.preview": kindChange, "notifications.present": kindChange,
	"notifications.set": kindChange, "notifications.test_sound": kindChange,
	"preferences.set": kindChange, "privacy.default_timer.set": kindChange, "privacy.set": kindChange,
	"profile.set_about": kindChange, "profile.set_name": kindChange, "profile.set_photo": kindChange,
	"status.post": kindChange, "update.download": kindChange,

	// The linked device itself.
	"account.logout": kindAccount, "pairing.phone": kindAccount, "pairing.start": kindAccount,
	"profile.export": kindAccount,
}

// builtinKinds are this server's own tools, which stand for no single method.
var builtinKinds = map[string]kind{"pairing_qr": kindAccount, "pairing_wait": kindAccount}

// policy is what the owner allowed when they configured the assistant to
// start this server. By default an assistant reads the account and sends and
// receives messages; everything else is switched on by a flag.
type policy struct {
	// changes offers kindChange: --allow-changes.
	changes bool
	// account offers kindAccount: --allow-account-tools.
	account bool
	// filesDir is the one folder a path argument may name: --files-dir. ""
	// means none, so a tool that takes a file is refused one.
	filesDir string
	// anyPath lets a path argument name any file: --allow-any-path.
	anyPath bool
	// all offers every method, listed here or not, with any path:
	// --allow-all, what this server did before it had a policy.
	all bool
}

// allowAll is the policy of --allow-all.
var allowAll = policy{changes: true, account: true, anyPath: true, all: true}

// offers reports whether a method, or a built-in tool when builtin is set,
// is offered, and when it is not, which flag would offer it.
func (p policy) offers(name string, builtin bool) (bool, string) {
	if p.all {
		return true, ""
	}
	k, listed := methodKinds[name]
	if builtin {
		k, listed = builtinKinds[name]
	}
	if !listed {
		return false, "--allow-all"
	}
	switch k {
	case kindRead, kindMessaging:
		return true, ""
	case kindChange:
		return p.changes, "--allow-changes"
	default:
		return p.account, "--allow-account-tools"
	}
}

// checkPaths refuses a file argument outside the folder the owner chose.
// Every method names its file "path"; Go reads JSON field names without
// regard to case, so "Path" is the same argument and is checked too.
func (p policy) checkPaths(arguments map[string]any) error {
	if p.anyPath || p.all {
		return nil
	}
	for key, value := range arguments {
		if !strings.EqualFold(key, "path") {
			continue
		}
		name, isString := value.(string)
		if !isString {
			return fmt.Errorf("%s must be a file path", key)
		}
		if name == "" {
			continue
		}
		if p.filesDir == "" {
			return errors.New("this assistant may not use files: start whatsappmcp with --files-dir FOLDER " +
				"to allow the files in one folder, or --allow-any-path to allow any file")
		}
		if err := insideFolder(p.filesDir, name); err != nil {
			return err
		}
	}
	return nil
}

// insideFolder reports whether name, once its links are followed, is in
// folder. A file that does not exist yet - an export to write - is judged by
// the folder it would be written to.
//
// shortcut: the file is checked here and opened by the daemon a moment later,
// so a local program that swaps it for a link in between gets past this. The
// owner's own account can do that much anyway; the check is against what an
// assistant can be talked into, which cannot.
func insideFolder(folder, name string) error {
	if !filepath.IsAbs(name) {
		return fmt.Errorf("%q is not an absolute path", name)
	}
	resolved, err := filepath.EvalSymlinks(name)
	if errors.Is(err, os.ErrNotExist) {
		var dir string
		dir, err = filepath.EvalSymlinks(filepath.Dir(name))
		resolved = filepath.Join(dir, filepath.Base(name))
	}
	if err != nil {
		return fmt.Errorf("%q cannot be used: %v", name, err)
	}
	if rel, err := filepath.Rel(folder, resolved); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("%q is outside %s, the one folder this assistant may use files from", name, folder)
	}
	return nil
}

// newPolicy builds the policy from the flags, with the folder resolved once
// so that links inside it cannot point the check elsewhere.
func newPolicy(changes, account, anyPath, all bool, filesDir string) (policy, error) {
	if all {
		return allowAll, nil
	}
	p := policy{changes: changes, account: account, anyPath: anyPath}
	if filesDir != "" {
		absolute, err := filepath.Abs(filesDir)
		if err != nil {
			return policy{}, err
		}
		resolved, err := filepath.EvalSymlinks(absolute)
		if err != nil {
			return policy{}, fmt.Errorf("--files-dir %s: %w", filesDir, err)
		}
		info, err := os.Stat(resolved)
		if err != nil {
			return policy{}, fmt.Errorf("--files-dir %s: %w", filesDir, err)
		}
		if !info.IsDir() {
			return policy{}, fmt.Errorf("--files-dir %s is not a folder", filesDir)
		}
		p.filesDir = resolved
	}
	return p, nil
}
