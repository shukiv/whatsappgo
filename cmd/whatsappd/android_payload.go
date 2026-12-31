package main

import (
	"encoding/json"

	"github.com/shukiv/whatsappgo/internal/notify"
)

// androidNotification is what Notifications.post in the Android app reads
// (packaging/android/package/src/org/whatsappgo/app/Notifications.java). Its
// names are that file's; android_payload_test.go holds them.
type androidNotification struct {
	Chat      string `json:"chat"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Icon      string `json:"icon"`
	Silent    bool   `json:"silent"`
	Sender    string `json:"sender"`
	SenderJID string `json:"sender_jid"`
	Text      string `json:"text"`
	Group     bool   `json:"group"`
	// The posting daemon's socket, which the notification's actions answer.
	Socket string `json:"socket"`
}

// androidPayload is a notification as the Android app is handed it.
func androidPayload(message notify.Message, socket string) ([]byte, error) {
	return json.Marshal(androidNotification{
		Chat: message.ChatJID, Title: message.Title, Body: message.Body, Icon: message.IconPath,
		Silent: message.Silent, Sender: message.Sender, SenderJID: message.SenderJID, Text: message.Text,
		Group: message.Group, Socket: socket,
	})
}
