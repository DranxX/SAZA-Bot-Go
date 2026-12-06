package lib

// Waveform generation for sound stickers and voice notes. WhatsApp clients key
// the audio player off a 64-bucket amplitude waveform carried in the audio
// descriptor; without it playback may not be offered at all.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os/exec"
)

// AudioWaveform decodes audio to 8 kHz mono PCM and returns the 64-bucket
// waveform WhatsApp players render (mean absolute amplitude per bucket,
// scaled to one byte).
func AudioWaveform(audio []byte) ([]byte, error) {
	if len(audio) == 0 {
		return nil, fmt.Errorf("empty audio")
	}
	// Fixed argument vector; the audio travels on stdin, never in argv.
	cmd := exec.Command("ffmpeg",
		"-hide_banner", "-loglevel", "error",
		"-i", "pipe:0",
		"-vn", "-ac", "1", "-ar", "8000", "-f", "s16le", "pipe:1")
	cmd.Stdin = bytes.NewReader(audio)
	pcm, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("waveform decode: %w", err)
	}
	if len(pcm) < 2 {
		return nil, fmt.Errorf("waveform decode returned no samples")
	}
	return waveformFromPCM(pcm), nil
}

// waveformFromPCM computes the 64-bucket waveform from s16le mono PCM.
func waveformFromPCM(pcm []byte) []byte {
	samples := len(pcm) / 2
	const buckets = 64
	block := samples / buckets
	if block == 0 {
		block = 1
	}
	wave := make([]byte, buckets)
	for i := 0; i < buckets; i++ {
		start := i * block
		end := start + block
		if i == buckets-1 || end > samples {
			end = samples
		}
		if start >= end {
			break
		}
		var sum int64
		for s := start; s < end; s++ {
			v := int32(int16(binary.LittleEndian.Uint16(pcm[s*2:])))
			if v < 0 {
				v = -v
			}
			sum += int64(v)
		}
		avg := sum / int64(end-start) / 256
		if avg > 255 {
			avg = 255
		}
		wave[i] = byte(avg)
	}
	return wave
}
