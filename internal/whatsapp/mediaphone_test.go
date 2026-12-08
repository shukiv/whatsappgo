package whatsapp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"os"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/util/cbcutil"
	"go.mau.fi/whatsmeow/util/hkdfutil"
	"google.golang.org/protobuf/proto"

	"github.com/shukiv/whatsappgo/internal/model"
)

// sealLikeWhatsApp encrypts an attachment the way a phone does: the key
// expands into an IV, a cipher key and a MAC key, and ten bytes of MAC follow
// the ciphertext.
func sealLikeWhatsApp(t *testing.T, plain, mediaKey []byte, mediaType whatsmeow.MediaType) []byte {
	t.Helper()
	expanded := hkdfutil.SHA256(mediaKey, nil, []byte(mediaType), 112)
	iv, cipherKey, macKey := expanded[:16], expanded[16:48], expanded[48:80]
	ciphertext, err := cbcutil.Encrypt(cipherKey, iv, plain)
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, macKey)
	mac.Write(iv)
	mac.Write(ciphertext)
	return append(ciphertext, mac.Sum(nil)[:mediaMACLength]...)
}

// phoneReupload sets up a photo whose first upload has expired and whose
// phone answers a media retry with its own copy, sealed with sealedWith.
func phoneReupload(t *testing.T, sealedWith []byte) (*Client, context.Context, model.Message, *waE2E.Message, []byte) {
	t.Helper()
	key := bytes.Repeat([]byte{7}, 32)
	original := []byte("the picture as it was first sent")
	phoneCopy := []byte("the picture as the phone keeps it")
	sentCipher := sha256.Sum256(sealLikeWhatsApp(t, original, key, whatsmeow.MediaImage))
	sentPlain := sha256.Sum256(original)
	msg := model.Message{ID: "phone-copy", ChatJID: "marta@lid", SenderJID: "marta@lid", Timestamp: 1, Kind: "image", MediaMIME: "image/jpeg", Status: "received"}
	raw := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
		DirectPath:    proto.String("/expired"),
		MediaKey:      key,
		FileEncSHA256: sentCipher[:],
		FileSHA256:    sentPlain[:],
	}}
	st, ctx := storedMessage(t, msg, raw)
	host := &fakeMediaHost{t: t, cipher: sealLikeWhatsApp(t, phoneCopy, sealedWith, whatsmeow.MediaImage), plain: phoneCopy, key: sealedWith}
	c := &Client{
		store: st, mediaDir: t.TempDir(), downloadPathToFile: host.download,
		downloadToFile: func(context.Context, whatsmeow.DownloadableMessage, whatsmeow.File) error {
			return whatsmeow.ErrMediaDownloadFailedWith404
		},
		requestMediaRetryPath: func(context.Context, model.Message, whatsmeow.DownloadableMessage) (string, error) {
			return "/reuploaded", nil
		},
	}
	return c, ctx, msg, raw, phoneCopy
}

func TestThePhonesOwnCopyIsOpenedWithTheMessagesKey(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	c, ctx, msg, raw, phoneCopy := phoneReupload(t, key)

	result, err := c.downloadMedia(ctx, msg, raw.GetImageMessage(), raw, true)
	if err != nil {
		t.Fatalf("the phone's own copy was refused: %v", err)
	}
	if data, err := os.ReadFile(result.MediaPath); err != nil || !bytes.Equal(data, phoneCopy) {
		t.Fatalf("wrong file on disk: %q err=%v", data, err)
	}
	// The copy's path is not what the message's hashes describe, so it must
	// not replace the message's own address.
	payload, _, err := c.store.MediaPayload(ctx, msg.ChatJID, msg.ID)
	if err != nil {
		t.Fatal(err)
	}
	var stored waE2E.Message
	if err := proto.Unmarshal(payload, &stored); err != nil {
		t.Fatal(err)
	}
	if got := stored.GetImageMessage().GetDirectPath(); got != "/expired" {
		t.Fatalf("stored path = %q, want the message's own /expired kept", got)
	}
}

func TestACopyTheMessagesKeyDoesNotOpenIsRefused(t *testing.T) {
	c, ctx, msg, raw, _ := phoneReupload(t, bytes.Repeat([]byte{9}, 32))

	_, err := c.downloadMedia(ctx, msg, raw.GetImageMessage(), raw, true)
	if !errors.Is(err, errReuploadNotOurs) {
		t.Fatalf("err = %v, want the copy refused because the key does not open it", err)
	}
}

// The sweep used to ask the phone for everything on every pass: 7717
// requests in eight hours. It now asks only for photos and stickers, each
// once ever, whatever the phone answered.
func TestTheSweepAsksThePhoneOnceForAPhotoAndNeverForAVoiceNote(t *testing.T) {
	expired := sha256.Sum256([]byte("an upload that has expired"))
	photo := model.Message{ID: "old-photo", ChatJID: "marta@lid", SenderJID: "marta@lid", Timestamp: 2, Kind: "image", MediaMIME: "image/jpeg", Status: "received"}
	st, ctx := storedMessage(t, photo, &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
		DirectPath: proto.String("/expired-photo"), MediaKey: []byte("photo-key"), FileEncSHA256: expired[:],
	}})
	voice := model.Message{ID: "old-voice", ChatJID: "marta@lid", SenderJID: "marta@lid", Timestamp: 1, Kind: "audio", MediaMIME: "audio/ogg", Status: "received"}
	if err := st.UpsertMessage(ctx, voice, "Marta", false); err != nil {
		t.Fatal(err)
	}
	encoded, err := proto.Marshal(&waE2E.Message{AudioMessage: &waE2E.AudioMessage{
		DirectPath: proto.String("/expired-voice"), MediaKey: []byte("voice-key"), FileEncSHA256: expired[:],
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveMediaPayload(ctx, voice.ChatJID, voice.ID, encoded); err != nil {
		t.Fatal(err)
	}
	asked := map[string]int{}
	c := &Client{
		store: st, mediaDir: t.TempDir(),
		downloadToFile: func(context.Context, whatsmeow.DownloadableMessage, whatsmeow.File) error {
			return whatsmeow.ErrMediaDownloadFailedWith404
		},
		requestMediaRetryPath: func(_ context.Context, m model.Message, _ whatsmeow.DownloadableMessage) (string, error) {
			asked[m.ID]++
			return "", whatsmeow.ErrMediaNotAvailableOnPhone
		},
	}

	c.collectMedia(ctx)
	c.collectMedia(ctx)

	if asked["old-photo"] != 1 {
		t.Fatalf("the photo was asked for %d times over two passes, want 1", asked["old-photo"])
	}
	if asked["old-voice"] != 0 {
		t.Fatalf("the voice note was asked for %d times, want 0", asked["old-voice"])
	}
}
