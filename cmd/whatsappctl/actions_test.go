package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shukiv/whatsappgo/internal/rpc"
)

const discovery = `{"methods":[
	{"name":"chats.list","mutating":false},
	{"name":"message.get","mutating":false},
	{"name":"link.preview","mutating":false},
	{"name":"message.send","mutating":true},
	{"name":"chat.clear"}
]}`

func TestReadOnlyPassesOnlyMethodsTheDaemonCallsSafe(t *testing.T) {
	fake := &fakeCaller{results: map[string]json.RawMessage{"rpc.discover": json.RawMessage(discovery)}}
	guard, err := newReadOnlyCaller(context.Background(), fake)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guard.Call(context.Background(), "chats.list", map[string]any{}); err != nil {
		t.Fatalf("chats.list refused: %v", err)
	}
	// Mutating, unmarked and unknown methods must all stay out.
	for _, method := range []string{"message.send", "chat.clear", "chat.unheard_of", "link.preview"} {
		_, err := guard.Call(context.Background(), method, map[string]any{})
		var remote *rpc.RemoteError
		if !errors.As(err, &remote) || remote.Code != "read_only" {
			t.Fatalf("%s: err = %v, want a read_only refusal", method, err)
		}
	}
	if got := strings.Join(fake.methods, ","); got != "rpc.discover,chats.list" {
		t.Fatalf("calls reaching the daemon = %s", got)
	}
}

func TestReadOnlyFailsClosedWithoutTheMethodList(t *testing.T) {
	fake := &fakeCaller{errs: map[string]error{"rpc.discover": errors.New("boom")}}
	if _, err := newReadOnlyCaller(context.Background(), fake); err == nil {
		t.Fatal("expected read-only mode to refuse to start without rpc.discover")
	}
}

func TestReadOnlyEnvironmentRefusesSendBeforeConnecting(t *testing.T) {
	t.Setenv(readOnlyEnv, "1")
	socket := filepath.Join(t.TempDir(), "missing.sock")
	err := run(context.Background(), []string{"--socket", socket, "--read-only=false", "send", "--to", "a@lid", "hi"}, strings.NewReader(""), io.Discard, io.Discard)
	var remote *rpc.RemoteError
	if !errors.As(err, &remote) || remote.Code != "read_only" {
		t.Fatalf("err = %v, want a read_only refusal even with --read-only=false", err)
	}
	err = run(context.Background(), []string{"--socket", socket, "events", "--webhook", "https://example.com/hook"}, strings.NewReader(""), io.Discard, io.Discard)
	if !errors.As(err, &remote) || remote.Code != "read_only" {
		t.Fatalf("events --webhook: err = %v, want a read_only refusal", err)
	}
}

func TestMessageActionsReadTheSenderFromTheStoredMessage(t *testing.T) {
	fake := &fakeCaller{results: map[string]json.RawMessage{
		"message.get": json.RawMessage(`{"id":"M1","chat_jid":"g@g.us","sender_jid":"alice@lid","from_me":false}`),
	}}
	if _, err := messageAction(context.Background(), fake, "react", []string{"--chat", "g@g.us", "--message", "M1", "👍"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	params := fake.params[1].(map[string]any)
	if fake.methods[1] != "message.react" || params["sender_jid"] != "alice@lid" || params["emoji"] != "👍" {
		t.Fatalf("react = %s %#v", fake.methods[1], params)
	}

	own := &fakeCaller{results: map[string]json.RawMessage{
		"message.get": json.RawMessage(`{"id":"M2","sender_jid":"me@s.whatsapp.net","from_me":true}`),
	}}
	if _, err := messageAction(context.Background(), own, "pin", []string{"--chat", "g@g.us", "--message", "M2", "--for", "30d"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	params = own.params[1].(map[string]any)
	if own.methods[1] != "message.pin" || params["sender_jid"] != "" || params["duration_seconds"] != 2592000 {
		t.Fatalf("pin = %s %#v", own.methods[1], params)
	}

	explicit := &fakeCaller{}
	if _, err := messageAction(context.Background(), explicit, "revoke", []string{"--chat", "g@g.us", "--message", "M3", "--sender", "bob@lid"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if strings.Join(explicit.methods, ",") != "message.delete" || explicit.params[0].(map[string]any)["sender_jid"] != "bob@lid" {
		t.Fatalf("revoke = %v %#v", explicit.methods, explicit.params)
	}
}

func TestMessageActionsRefuseToGuessAnUnknownSender(t *testing.T) {
	fake := &fakeCaller{errs: map[string]error{"message.get": &rpc.RemoteError{Code: "request_failed", Message: "sql: no rows in result set"}}}
	_, err := messageAction(context.Background(), fake, "react", []string{"--chat", "g@g.us", "--message", "M1", "--remove"}, io.Discard)
	var printed strings.Builder
	if err != nil {
		writeError(&printed, err)
	}
	if !strings.Contains(printed.String(), "--sender") {
		t.Fatalf("printed error %q, want advice to pass --sender", printed.String())
	}
	if strings.Join(fake.methods, ",") != "message.get" {
		t.Fatalf("a reaction went out without a sender: %v", fake.methods)
	}
	bad := &fakeCaller{}
	if _, err := messageAction(context.Background(), bad, "pin", []string{"--chat", "g@g.us", "--message", "M1", "--for", "2d"}, io.Discard); err == nil || len(bad.methods) != 0 {
		t.Fatalf("pin --for 2d: err = %v, calls = %v", err, bad.methods)
	}
}

func TestChatAndGroupCommands(t *testing.T) {
	fake := &fakeCaller{results: map[string]json.RawMessage{
		"contact.resolve": json.RawMessage(`{"jid":"15551234567@s.whatsapp.net"}`),
	}}
	if _, err := dispatch(context.Background(), fake, "chats", []string{"mark-read", "--chat", "a@lid", "--unread"}, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if fake.methods[0] != "chat.set_read" || fake.params[0].(map[string]any)["value"] != false {
		t.Fatalf("mark-read --unread = %s %#v", fake.methods[0], fake.params[0])
	}
	if _, err := dispatch(context.Background(), fake, "groups", []string{"create", "--name", " Team ", "--member", "+1 555 123 4567", "--member", "15559876543@s.whatsapp.net"}, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	params := fake.params[len(fake.params)-1].(map[string]any)
	members := params["participants"].([]string)
	if params["name"] != "Team" || len(members) != 2 || members[0] != "15551234567@s.whatsapp.net" || members[1] != "15559876543@s.whatsapp.net" {
		t.Fatalf("group.create params = %#v", params)
	}
}

func TestDoctorReportsAMissingDaemonOnce(t *testing.T) {
	var stdout strings.Builder
	socket := filepath.Join(t.TempDir(), "missing.sock")
	err := run(context.Background(), []string{"--socket", socket, "--timeout", "2s", "doctor"}, strings.NewReader(""), &stdout, io.Discard)
	if !errors.Is(err, errReported) {
		t.Fatalf("err = %v, want errReported so main prints nothing more", err)
	}
	var report doctorReport
	if err := json.Unmarshal([]byte(stdout.String()), &report); err != nil {
		t.Fatalf("doctor output %q: %v", stdout.String(), err)
	}
	if report.OK || report.Daemon || len(report.Problems) != 1 || report.Socket != socket {
		t.Fatalf("report = %+v", report)
	}
}

func TestDoctorChecksLinkAndConnection(t *testing.T) {
	fake := &fakeCaller{results: map[string]json.RawMessage{
		"status.get":   json.RawMessage(`{"state":"disconnected","logged_in":true,"connected":false}`),
		"rpc.discover": json.RawMessage(discovery),
	}}
	report := doctorReport{Problems: []string{}}
	doctorChecks(context.Background(), fake, &report)
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "not connected") || report.Methods != 5 {
		t.Fatalf("report = %+v", report)
	}
}

func TestWebhookPostsSignedEvents(t *testing.T) {
	secret := "s3cret"
	got := make(chan *http.Request, 1)
	bodies := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- r
		bodies <- body
	}))
	defer server.Close()
	var log strings.Builder
	hook, err := newWebhook(server.URL+"/hook", "", secret, &log)
	if err != nil {
		t.Fatal(err)
	}
	go hook.run(context.Background())
	if err := hook.enqueue(rpc.Event{Version: 1, Event: "message.upsert", Data: map[string]string{"id": "M1"}}); err != nil {
		t.Fatal(err)
	}
	hook.stop()
	select {
	case req := <-got:
		body := <-bodies
		// Computed here, not with signBody, so a wrong signer cannot agree with itself.
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		if want := "sha256=" + hex.EncodeToString(mac.Sum(nil)); req.Header.Get(webhookSignature) != want {
			t.Fatalf("signature %q does not match the body it came with (%q)", req.Header.Get(webhookSignature), want)
		}
		if req.Header.Get("X-WhatsAppGo-Event") != "message.upsert" || !strings.Contains(string(body), `"id":"M1"`) {
			t.Fatalf("headers %v body %s", req.Header, body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("webhook never posted")
	}
	if log.Len() != 0 {
		t.Fatalf("unexpected log: %s", log.String())
	}
}

func TestWebhookRefusesUnsafeSetups(t *testing.T) {
	for _, target := range []string{"ftp://example.com/x", "example.com/x", "https://user:pass@example.com/x"} {
		if _, err := newWebhook(target, "", "", io.Discard); err == nil {
			t.Fatalf("%s accepted", target)
		}
	}
	dir := t.TempDir()
	write := func(name, content string, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	secret, err := webhookSecret(write("good", "s3cret\r\n", 0o600), "")
	if err != nil || string(secret) != "s3cret" {
		t.Fatalf("webhookSecret() = %q, %v", secret, err)
	}
	if _, err := webhookSecret(write("empty", "\n", 0o600), ""); err == nil {
		t.Fatal("an empty secret file was accepted")
	}
	if _, err := webhookSecret(write("both", "x", 0o600), "y"); err == nil {
		t.Fatal("a secret file and the environment variable together were accepted")
	}
	if runtime.GOOS != "windows" {
		if _, err := webhookSecret(write("shared", "s3cret", 0o644), ""); err == nil {
			t.Fatal("a world-readable secret file was accepted")
		}
	}
}
