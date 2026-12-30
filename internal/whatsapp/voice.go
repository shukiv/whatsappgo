package whatsapp

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
)

// voiceNoteMIME is what WhatsApp's own apps put on a voice message. With
// plain "audio/ogg", no length and no waveform, they drop the message: it
// reaches the server and this client, and never shows on a phone or on Web.
const voiceNoteMIME = "audio/ogg; codecs=opus"

var errVoiceNotOpus = errors.New("a voice message must be Ogg Opus: WhatsApp's apps drop any other kind")

// voiceNote is what a phone shows of a voice message before playing it.
type voiceNote struct {
	Seconds  uint32
	Waveform []byte
}

// readVoiceNote reads an Ogg Opus file for its length and a waveform of 64
// bars from 0 to 100, as WhatsApp's apps send them. The bars follow the size
// of the Opus packets, which grows with loudness, so the file need not be
// decoded. It refuses anything that is not Opus.
func readVoiceNote(r io.Reader) (voiceNote, error) {
	in := bufio.NewReader(r)
	var (
		packets  []int
		current  int
		granule  int64
		preSkip  int64
		header   [27]byte
		sawOpus  bool
		inPacket bool
	)
	for {
		if _, err := io.ReadFull(in, header[:]); err != nil {
			if errors.Is(err, io.EOF) && sawOpus {
				break
			}
			return voiceNote{}, errVoiceNotOpus
		}
		if string(header[:4]) != "OggS" {
			return voiceNote{}, errVoiceNotOpus
		}
		if position := int64(binary.LittleEndian.Uint64(header[6:14])); position > 0 {
			granule = position
		}
		lacing := make([]byte, header[26])
		if _, err := io.ReadFull(in, lacing); err != nil {
			return voiceNote{}, errVoiceNotOpus
		}
		for _, size := range lacing {
			data := make([]byte, size)
			if _, err := io.ReadFull(in, data); err != nil {
				return voiceNote{}, errVoiceNotOpus
			}
			if !inPacket && !sawOpus {
				// The first packet names the codec.
				if len(data) < 19 || string(data[:8]) != "OpusHead" {
					return voiceNote{}, errVoiceNotOpus
				}
				sawOpus = true
				preSkip = int64(binary.LittleEndian.Uint16(data[10:12]))
			}
			current += int(size)
			inPacket = size == 255
			if !inPacket {
				packets = append(packets, current)
				current = 0
			}
		}
	}
	// OpusHead and OpusTags come before the sound.
	if len(packets) > 2 {
		packets = packets[2:]
	} else {
		packets = nil
	}
	note := voiceNote{Waveform: make([]byte, 64)}
	// Opus positions count 48 kHz samples, whatever the recording's rate.
	if samples := granule - preSkip; samples > 0 {
		note.Seconds = max(1, uint32((samples+24000)/48000))
	}
	if len(packets) == 0 {
		return note, nil
	}
	bars := make([]float64, 64)
	loudest := 0.0
	for bar := range bars {
		from, to := bar*len(packets)/64, (bar+1)*len(packets)/64
		if to <= from {
			to = from + 1
		}
		total := 0
		for _, size := range packets[from:to] {
			total += size
		}
		bars[bar] = float64(total) / float64(to-from)
		loudest = max(loudest, bars[bar])
	}
	for bar, size := range bars {
		note.Waveform[bar] = byte(size / loudest * 100)
	}
	return note, nil
}
