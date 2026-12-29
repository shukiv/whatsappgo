package main

// The named message, chat and group commands, --read-only and doctor follow
// the shape of wacli (https://github.com/openclaw/wacli, MIT): short commands
// for what agents and scripts do most, and a switch that keeps them from
// changing anything.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/shukiv/whatsappgo/internal/model"
	"github.com/shukiv/whatsappgo/internal/rpc"
)

// readOnlyEnv turns read-only mode on for every command when it is set to
// anything but "" or "0". It wins over the flag, so an agent that was given
// the variable cannot turn it off with --read-only=false.
const readOnlyEnv = "WHATSAPPCTL_READONLY"

func readOnlyFromEnv() bool {
	value := strings.TrimSpace(os.Getenv(readOnlyEnv))
	return value != "" && value != "0"
}

func readOnlyRefusal(what string) error {
	return &rpc.RemoteError{Code: "read_only", Message: fmt.Sprintf("read-only mode refuses %s, which can change WhatsApp or local data", what)}
}

// readOnlyCaller passes on only the methods the daemon itself describes as
// not mutating. A method it does not list, or lists without saying, is refused.
type readOnlyCaller struct {
	next caller
	safe map[string]bool
}

func newReadOnlyCaller(ctx context.Context, next caller) (readOnlyCaller, error) {
	raw, err := next.Call(ctx, "rpc.discover", map[string]any{})
	if err != nil {
		return readOnlyCaller{}, fmt.Errorf("read-only mode needs the daemon's method list: %v", err)
	}
	var discovery struct {
		Methods []struct {
			Name     string `json:"name"`
			Mutating *bool  `json:"mutating"`
		} `json:"methods"`
	}
	if err := json.Unmarshal(raw, &discovery); err != nil {
		return readOnlyCaller{}, fmt.Errorf("read-only mode could not read the daemon's method list: %w", err)
	}
	safe := make(map[string]bool, len(discovery.Methods))
	for _, method := range discovery.Methods {
		if method.Mutating != nil && !*method.Mutating {
			safe[method.Name] = true
		}
	}
	// link.preview changes nothing but fetches whatever URL it is given, which
	// would let a read-only caller send data out.
	delete(safe, "link.preview")
	return readOnlyCaller{next: next, safe: safe}, nil
}

func (r readOnlyCaller) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if !r.safe[method] {
		return nil, readOnlyRefusal(method)
	}
	return r.next.Call(ctx, method, params)
}

var pinDurations = map[string]int{"24h": 86400, "7d": 604800, "30d": 2592000}

// messageAction runs messages react|revoke|pin|unpin.
func messageAction(ctx context.Context, client caller, action string, args []string, stderr io.Writer) (json.RawMessage, error) {
	name := "messages " + action
	fs := commandFlags(name, stderr)
	chat := fs.String("chat", "", "chat JID")
	message := fs.String("message", "", "message ID")
	sender := fs.String("sender", "", "sender JID; read from the stored message when omitted")
	remove := false
	pinFor := "7d"
	switch action {
	case "react":
		fs.BoolVar(&remove, "remove", false, "remove your reaction")
	case "pin":
		fs.StringVar(&pinFor, "for", pinFor, "how long: 24h, 7d or 30d")
	}
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(*chat) == "" || strings.TrimSpace(*message) == "" {
		return nil, fmt.Errorf("%s: --chat and --message are required", name)
	}
	emoji := ""
	switch {
	case action == "react" && !remove:
		if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
			return nil, errors.New("messages react: give one emoji, or --remove")
		}
		emoji = strings.TrimSpace(fs.Arg(0))
	case fs.NArg() != 0:
		return nil, fmt.Errorf("%s: unexpected argument %q", name, fs.Arg(0))
	}
	seconds, ok := pinDurations[pinFor]
	if action == "pin" && !ok {
		return nil, errors.New("messages pin: --for must be 24h, 7d or 30d")
	}
	senderJID, err := messageSender(ctx, client, *chat, *message, *sender)
	if err != nil {
		return nil, err
	}
	params := map[string]any{"chat_jid": *chat, "message_id": *message, "sender_jid": senderJID}
	switch action {
	case "react":
		params["emoji"] = emoji
		return client.Call(ctx, "message.react", params)
	case "revoke":
		return client.Call(ctx, "message.delete", params)
	case "pin":
		params["duration_seconds"] = seconds
		return client.Call(ctx, "message.pin", params)
	default:
		return client.Call(ctx, "message.unpin", params)
	}
}

// messageSender returns the sender WhatsApp needs to name someone else's
// message. An empty sender means "my own message", so guessing would quietly
// act on a message that does not exist; the stored copy says who wrote it.
func messageSender(ctx context.Context, client caller, chat, id, explicit string) (string, error) {
	if explicit = strings.TrimSpace(explicit); explicit != "" {
		return explicit, nil
	}
	raw, err := client.Call(ctx, "message.get", map[string]any{"chat_jid": chat, "message_id": id})
	if err != nil {
		// %v, not %w: writeError would print only the daemon's error and drop the advice.
		return "", fmt.Errorf("message %s is not stored here (%v); pass --sender JID", id, err)
	}
	var stored model.Message
	if err := json.Unmarshal(raw, &stored); err != nil {
		return "", fmt.Errorf("decode message %s: %w", id, err)
	}
	if stored.FromMe {
		return "", nil
	}
	if stored.SenderJID == "" {
		return "", fmt.Errorf("message %s has no stored sender; pass --sender JID", id)
	}
	return stored.SenderJID, nil
}

func markReadCommand(ctx context.Context, client caller, args []string, stderr io.Writer) (json.RawMessage, error) {
	fs := commandFlags("chats mark-read", stderr)
	chat := fs.String("chat", "", "chat JID")
	unread := fs.Bool("unread", false, "mark the chat unread instead")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(*chat) == "" {
		return nil, errors.New("chats mark-read: --chat is required")
	}
	if fs.NArg() != 0 {
		return nil, fmt.Errorf("chats mark-read: unexpected argument %q", fs.Arg(0))
	}
	return client.Call(ctx, "chat.set_read", map[string]any{"chat_jid": *chat, "value": !*unread})
}

func groupsCommand(ctx context.Context, client caller, args []string, stderr io.Writer) (json.RawMessage, error) {
	if len(args) == 0 {
		return nil, errors.New("usage: whatsappctl groups info --chat JID | groups create --name NAME --member N|JID ...")
	}
	switch args[0] {
	case "info":
		fs := commandFlags("groups info", stderr)
		chat := fs.String("chat", "", "group JID")
		if err := fs.Parse(args[1:]); err != nil {
			return nil, err
		}
		if strings.TrimSpace(*chat) == "" {
			return nil, errors.New("groups info: --chat is required")
		}
		if fs.NArg() != 0 {
			return nil, fmt.Errorf("groups info: unexpected argument %q", fs.Arg(0))
		}
		return client.Call(ctx, "group.info", map[string]any{"chat_jid": *chat})
	case "create":
		fs := commandFlags("groups create", stderr)
		name := fs.String("name", "", "group name")
		var members stringList
		fs.Var(&members, "member", "phone number or JID of a member; repeat for several")
		if err := fs.Parse(args[1:]); err != nil {
			return nil, err
		}
		if strings.TrimSpace(*name) == "" || len(members) == 0 {
			return nil, errors.New("groups create: --name and at least one --member are required")
		}
		if fs.NArg() != 0 {
			return nil, fmt.Errorf("groups create: unexpected argument %q", fs.Arg(0))
		}
		participants := make([]string, 0, len(members))
		for _, member := range members {
			jid, err := resolveTarget(ctx, client, member)
			if err != nil {
				return nil, err
			}
			participants = append(participants, jid)
		}
		return client.Call(ctx, "group.create", map[string]any{"name": strings.TrimSpace(*name), "participants": participants})
	default:
		return nil, fmt.Errorf("groups: unknown subcommand %q", args[0])
	}
}

// errReported ends the program with a failure whose details are already on
// stdout, so main must not print a second error.
var errReported = errors.New("already reported")

type doctorReport struct {
	OK       bool                    `json:"ok"`
	Version  string                  `json:"version"`
	Profile  string                  `json:"profile"`
	Socket   string                  `json:"socket"`
	ReadOnly bool                    `json:"read_only"`
	Daemon   bool                    `json:"daemon_reachable"`
	Methods  int                     `json:"methods"`
	WhatsApp *model.ConnectionStatus `json:"whatsapp,omitempty"`
	Problems []string                `json:"problems"`
}

// runDoctor dials on its own, because "the daemon is not running" is one of
// the answers it exists to give.
func runDoctor(ctx context.Context, opts options, args []string, stdout io.Writer) error {
	if len(args) != 0 {
		return fmt.Errorf("doctor: unexpected argument %q", args[0])
	}
	report := doctorReport{Version: version, Profile: opts.profile, Socket: opts.socket, ReadOnly: opts.readOnly, Problems: []string{}}
	callCtx, cancel := context.WithTimeout(ctx, opts.timeout)
	defer cancel()
	if client, err := rpc.Dial(callCtx, opts.socket); err != nil {
		report.Problems = append(report.Problems, fmt.Sprintf("cannot reach the daemon: %v (start WhatsAppGo with profile %q)", err, opts.profile))
	} else {
		defer client.Close()
		report.Daemon = true
		doctorChecks(callCtx, client, &report)
	}
	report.OK = len(report.Problems) == 0
	raw, err := json.Marshal(report)
	if err != nil {
		return err
	}
	if err := writeJSON(stdout, raw, opts.pretty); err != nil {
		return err
	}
	if !report.OK {
		return errReported
	}
	return nil
}

func doctorChecks(ctx context.Context, client caller, report *doctorReport) {
	if raw, err := client.Call(ctx, "status.get", map[string]any{}); err != nil {
		report.Problems = append(report.Problems, fmt.Sprintf("status.get failed: %v", err))
	} else {
		var status model.ConnectionStatus
		if err := json.Unmarshal(raw, &status); err != nil {
			report.Problems = append(report.Problems, fmt.Sprintf("status.get answer unreadable: %v", err))
		} else {
			report.WhatsApp = &status
			switch {
			case !status.LoggedIn:
				report.Problems = append(report.Problems, "this profile is not linked to a phone; open WhatsAppGo and scan the QR code")
			case !status.Connected:
				report.Problems = append(report.Problems, fmt.Sprintf("not connected to WhatsApp (state %q)", status.State))
			}
		}
	}
	raw, err := client.Call(ctx, "rpc.discover", map[string]any{})
	if err != nil {
		report.Problems = append(report.Problems, fmt.Sprintf("rpc.discover failed: %v", err))
		return
	}
	var discovery struct {
		Methods []json.RawMessage `json:"methods"`
	}
	if json.Unmarshal(raw, &discovery) != nil || len(discovery.Methods) == 0 {
		report.Problems = append(report.Problems, "rpc.discover listed no methods")
	}
	report.Methods = len(discovery.Methods)
}
