package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shukiv/whatsappgo/internal/service"
)

// A method the daemon gains is offered to no assistant until it is sorted
// here, and a method it drops leaves no stale entry behind.
func TestEveryMethodTheDaemonServesIsSorted(t *testing.T) {
	served := map[string]bool{}
	for _, described := range service.Methods() {
		served[described.Name] = true
		if _, sorted := methodKinds[described.Name]; !sorted {
			t.Errorf("%s is not in methodKinds: decide whether an assistant may use it", described.Name)
		}
	}
	for name := range methodKinds {
		if !served[name] {
			t.Errorf("methodKinds lists %s, which the daemon does not serve", name)
		}
	}
}

func TestByDefaultAnAssistantReadsAndSendsMessages(t *testing.T) {
	for _, name := range []string{"chats.list", "messages.list", "messages.search", "message.send",
		"message.send_media", "message.react", "chat.set_read", "status.get"} {
		if offered, _ := (policy{}).offers(name, false); !offered {
			t.Errorf("%s is not offered by default", name)
		}
	}
	for name, wantFlag := range map[string]string{
		"profile.export": "--allow-account-tools", "account.logout": "--allow-account-tools",
		"pairing.start": "--allow-account-tools", "pairing.phone": "--allow-account-tools",
		"chat.delete": "--allow-changes", "group.leave": "--allow-changes", "contact.block": "--allow-changes",
		"profile.set_photo": "--allow-changes", "link.preview": "--allow-changes",
		"link.preview.refresh": "--allow-changes", "group.invite_qr": "--allow-changes",
		"a.method.added.later": "--allow-all",
	} {
		offered, flagName := (policy{}).offers(name, false)
		if offered || flagName != wantFlag {
			t.Errorf("%s: offered %v, needs %q; want withheld behind %q", name, offered, flagName, wantFlag)
		}
	}
	if offered, flagName := (policy{}).offers("pairing_qr", true); offered || flagName != "--allow-account-tools" {
		t.Errorf("pairing_qr: offered %v, needs %q", offered, flagName)
	}
}

func TestEachFlagOffersItsOwnToolsOnly(t *testing.T) {
	changes := policy{changes: true}
	if offered, _ := changes.offers("chat.delete", false); !offered {
		t.Error("--allow-changes does not offer chat.delete")
	}
	if offered, _ := changes.offers("profile.export", false); offered {
		t.Error("--allow-changes offers profile.export")
	}
	account := policy{account: true}
	if offered, _ := account.offers("profile.export", false); !offered {
		t.Error("--allow-account-tools does not offer profile.export")
	}
	if offered, _ := account.offers("pairing_wait", true); !offered {
		t.Error("--allow-account-tools does not offer pairing_wait")
	}
	if offered, _ := account.offers("group.leave", false); offered {
		t.Error("--allow-account-tools offers group.leave")
	}
	if offered, _ := allowAll.offers("a.method.added.later", false); !offered {
		t.Error("--allow-all does not offer a method added later")
	}
}

func accountDiscovery() json.RawMessage {
	return json.RawMessage(`{"methods":[
		{"name":"messages.list","summary":"List messages","mutating":false,"params_example":{"chat_jid":"1@s.whatsapp.net"}},
		{"name":"message.send_media","summary":"Send media","mutating":true,"params_example":{"chat_jid":"1@s.whatsapp.net","path":"/absolute/file"}},
		{"name":"profile.export","summary":"Write this account to a portable archive","mutating":true,"params_example":{"path":"/tmp/a.wagprofile"}},
		{"name":"status.get","summary":"Get connection state","mutating":false,"params_example":{}}
	]}`)
}

func toolNames(t *testing.T, reply map[string]any) []string {
	t.Helper()
	var names []string
	for _, entry := range reply["result"].(map[string]any)["tools"].([]any) {
		names = append(names, entry.(map[string]any)["name"].(string))
	}
	return names
}

func policyServer(allowed policy, daemon *fakeDaemon) *server {
	return newServer(allowed, func(context.Context) (caller, error) { return daemon, nil })
}

// What the owner did not enable is neither listed nor callable, and a call to
// it says which flag would enable it, without reaching the daemon.
func TestAWithheldToolIsNotListedAndCannotBeCalled(t *testing.T) {
	daemon := &fakeDaemon{discovery: accountDiscovery()}
	s := policyServer(policy{}, daemon)

	names := toolNames(t, request(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	for _, withheld := range []string{"profile_export", "pairing_qr", "pairing_wait"} {
		if slices.Contains(names, withheld) {
			t.Errorf("%s is listed by default: %v", withheld, names)
		}
	}
	if !slices.Contains(names, "messages_list") || !slices.Contains(names, "message_send_media") {
		t.Fatalf("reading and sending are not listed: %v", names)
	}

	reply := request(t, s, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"profile_export","arguments":{"path":"/tmp/x.wagprofile"}}}`)
	result := reply["result"].(map[string]any)
	text := contentOf(t, result, "text")
	if result["isError"] != true || text == nil || !strings.Contains(text["text"].(string), "--allow-account-tools") {
		t.Fatalf("calling a withheld tool: %#v", result)
	}
	if slices.Contains(daemon.called(), "profile.export") {
		t.Fatal("a withheld tool reached the daemon")
	}
	if instructions := s.instructions(); strings.Contains(instructions, "pair it with pairing_qr") {
		t.Fatalf("the assistant is told to pair with a tool it does not have: %q", instructions)
	}
}

func TestFilesAreOnlyTakenFromTheChosenFolder(t *testing.T) {
	base := t.TempDir()
	folder := filepath.Join(base, "outbox")
	outside := filepath.Join(base, "private")
	for _, dir := range []string{folder, outside} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	inside := filepath.Join(folder, "photo.jpg")
	secret := filepath.Join(outside, "keys.txt")
	for _, name := range []string{inside, secret} {
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(folder, "innocent.jpg")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	// A link to nothing yet: an export written through it would land outside.
	dangling := filepath.Join(folder, "export.txt")
	if err := os.Symlink(filepath.Join(outside, "written.txt"), dangling); err != nil {
		t.Fatal(err)
	}
	// A link to a folder outside, climbed back out of with "..": read as
	// text it stays in the folder, read by the system it does not.
	if err := os.Symlink(filepath.Join(outside, "sub"), filepath.Join(folder, "away")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(outside, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(folder, "alias.jpg")
	if err := os.Symlink(inside, alias); err != nil {
		t.Fatal(err)
	}
	allowed, err := newPolicy(false, false, false, false, folder)
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{inside, filepath.Join(folder, "export-to-write.txt")} {
		if err := allowed.checkPaths(map[string]any{"path": name}); err != nil {
			t.Errorf("%s was refused: %v", name, err)
		}
	}
	for _, arguments := range []map[string]any{
		{"path": secret},
		{"path": link},
		{"path": folder + "/../private/keys.txt"},
		{"path": dangling},
		{"path": folder + "/away/../written.txt"},
		{"path": folder + "//photo.jpg"},
		{"path": folder + "/./photo.jpg"},
		{"Path": secret},
		{"path": "outbox/photo.jpg"},
		{"path": 42},
	} {
		if err := allowed.checkPaths(arguments); err == nil {
			t.Errorf("%v was let through", arguments)
		}
	}
	forwarded := map[string]any{"path": alias}
	if err := allowed.checkPaths(forwarded); err != nil || forwarded["path"] != inside {
		t.Errorf("a link inside the folder was forwarded as %v (%v), not as the file it names", forwarded["path"], err)
	}
	if err := (policy{}).checkPaths(map[string]any{"path": inside}); err == nil || !strings.Contains(err.Error(), "--files-dir") {
		t.Errorf("with no folder chosen a file was not refused with the flag to name: %v", err)
	}
	if err := (policy{anyPath: true}).checkPaths(map[string]any{"path": secret}); err != nil {
		t.Errorf("--allow-any-path refused a file: %v", err)
	}

	// Through the server: the refusal is the answer, and the daemon never
	// sees the file.
	daemon := &fakeDaemon{discovery: accountDiscovery()}
	s := policyServer(allowed, daemon)
	reply := request(t, s, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"message_send_media","arguments":{"chat_jid":"1@s.whatsapp.net","path":"`+secret+`"}}}`)
	if result := reply["result"].(map[string]any); result["isError"] != true {
		t.Fatalf("a file outside the folder was sent: %#v", result)
	}
	if slices.Contains(daemon.called(), "message.send_media") {
		t.Fatal("a file outside the folder reached the daemon")
	}
	reply = request(t, s, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"message_send_media","arguments":{"chat_jid":"1@s.whatsapp.net","path":"`+inside+`"}}}`)
	if result := reply["result"].(map[string]any); result["isError"] == true {
		t.Fatalf("a file inside the folder was refused: %#v", result)
	}
	if !slices.Contains(daemon.called(), "message.send_media") {
		t.Fatal("a file inside the folder did not reach the daemon")
	}
	request(t, s, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"message_send_media","arguments":{"chat_jid":"1@s.whatsapp.net","path":"`+alias+`"}}}`)
	if got := daemon.params["path"]; got != inside {
		t.Fatalf("the daemon was given %v, not the file that was checked", got)
	}
}

func TestTheChosenFolderMustExist(t *testing.T) {
	if _, err := newPolicy(false, false, false, false, filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("a folder that does not exist was accepted")
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := newPolicy(false, false, false, false, file); err == nil {
		t.Fatal("a file was accepted as the folder")
	}
}

func TestChannelPostsAndStatusesNeedChanges(t *testing.T) {
	for _, jid := range []string{"120363000000000000@newsletter", "status@broadcast", "1@NewsLetter", "1@newsletter@s.whatsapp.net"} {
		for _, method := range []string{"message.edit", "message.delete", "message.pin", "message.unpin"} {
			arguments := map[string]any{"chat_jid": jid, "message_id": "ABC"}
			if err := (policy{}).checkTargets(method, arguments); err == nil || !strings.Contains(err.Error(), "--allow-changes") {
				t.Errorf("%s on %s was let through by default: %v", method, jid, err)
			}
			if err := (policy{changes: true}).checkTargets(method, arguments); err != nil {
				t.Errorf("%s on %s was refused with --allow-changes: %v", method, jid, err)
			}
		}
	}
	for _, arguments := range []map[string]any{
		{"chat_jid": "15550000001@s.whatsapp.net"}, {"chat_jid": "1@g.us"}, {"chat_jid": "1@lid"},
	} {
		if err := (policy{}).checkTargets("message.delete", arguments); err != nil {
			t.Errorf("deleting in a chat %v was refused: %v", arguments, err)
		}
	}
	if err := (policy{}).checkTargets("message.react", map[string]any{"chat_jid": "1@newsletter"}); err != nil {
		t.Errorf("reacting to a channel post was refused: %v", err)
	}

	daemon := &fakeDaemon{discovery: json.RawMessage(`{"methods":[
		{"name":"message.delete","summary":"Delete a message","mutating":true,"params_example":{"chat_jid":"1@s.whatsapp.net","message_id":"ABC"}}
	]}`)}
	s := policyServer(policy{}, daemon)
	reply := request(t, s, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"message_delete","arguments":{"Chat_JID":"1@newsletter","message_id":"ABC"}}}`)
	if result := reply["result"].(map[string]any); result["isError"] != true {
		t.Fatalf("a channel post was deleted by default: %#v", result)
	}
	if slices.Contains(daemon.called(), "message.delete") {
		t.Fatal("deleting a channel post reached the daemon")
	}
}
