package whatsapp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

// oggPage builds one Ogg page holding the given packets, each under 255
// bytes or spread over 255-byte segments.
func oggPage(granule int64, packets ...[]byte) []byte {
	var lacing, body []byte
	for _, packet := range packets {
		rest := len(packet)
		for rest >= 255 {
			lacing = append(lacing, 255)
			rest -= 255
		}
		lacing = append(lacing, byte(rest))
		body = append(body, packet...)
	}
	page := []byte("OggS")
	page = append(page, 0, 0)
	page = binary.LittleEndian.AppendUint64(page, uint64(granule))
	page = append(page, make([]byte, 12)...) // serial, sequence, checksum
	page = append(page, byte(len(lacing)))
	page = append(page, lacing...)
	return append(page, body...)
}

func opusHead(preSkip uint16) []byte {
	head := []byte("OpusHead")
	head = append(head, 1, 1)
	head = binary.LittleEndian.AppendUint16(head, preSkip)
	head = binary.LittleEndian.AppendUint32(head, 48000)
	return append(head, 0, 0, 0)
}

func TestAVoiceNoteCarriesItsLengthAndAWaveform(t *testing.T) {
	var file bytes.Buffer
	file.Write(oggPage(0, opusHead(312)))
	file.Write(oggPage(0, []byte("OpusTags")))
	// Quiet for the first half, loud for the second, with one packet over
	// a segment long.
	var quiet, loud [][]byte
	for range 64 {
		quiet = append(quiet, make([]byte, 3))
		loud = append(loud, make([]byte, 300))
	}
	file.Write(oggPage(48000, quiet...))
	file.Write(oggPage(312+5*48000/2, loud...))
	note, err := readVoiceNote(&file)
	if err != nil {
		t.Fatal(err)
	}
	if note.Seconds != 3 {
		t.Fatalf("2.5 seconds of sound is %d seconds", note.Seconds)
	}
	if len(note.Waveform) != 64 || note.Waveform[0] > 2 || note.Waveform[63] != 100 {
		t.Fatalf("the waveform does not follow the sound: %v", note.Waveform)
	}
	if voiceNoteMIME != "audio/ogg; codecs=opus" {
		t.Fatalf("voice messages say they are %q", voiceNoteMIME)
	}
}

func TestOnlyOpusIsAVoiceNote(t *testing.T) {
	flac := append([]byte{0x7f}, []byte("FLAC\x01\x00\x00\x01fLaC")...)
	for name, file := range map[string][]byte{
		"Ogg FLAC":  oggPage(0, flac),
		"not Ogg":   []byte("RIFF....WAVEfmt "),
		"empty":     nil,
		"cut short": oggPage(0, opusHead(0))[:30],
	} {
		if _, err := readVoiceNote(bytes.NewReader(file)); !errors.Is(err, errVoiceNotOpus) {
			t.Errorf("%s is taken for a voice note: %v", name, err)
		}
	}
}
