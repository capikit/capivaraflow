package align

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// ReadWAV decodes a 16-bit PCM WAV file (mono or stereo; more channels are
// mixed down too) into mono samples from -1 to 1. A streamed file whose
// data size is unknown (0 or 0xFFFFFFFF) is read to its end.
func ReadWAV(b []byte) (pcm []float32, sampleRate int, err error) {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, 0, errors.New("not a WAV file")
	}
	var channels, bits, format int
	haveFmt := false
	for off := 12; off+8 <= len(b); {
		id := string(b[off : off+4])
		size := int64(binary.LittleEndian.Uint32(b[off+4 : off+8]))
		body := off + 8
		switch id {
		case "fmt ":
			if body+16 > len(b) {
				return nil, 0, errors.New("short WAV header")
			}
			format = int(binary.LittleEndian.Uint16(b[body:]))
			channels = int(binary.LittleEndian.Uint16(b[body+2:]))
			sampleRate = int(binary.LittleEndian.Uint32(b[body+4:]))
			bits = int(binary.LittleEndian.Uint16(b[body+14:]))
			if format == 0xFFFE && size >= 40 && body+26 <= len(b) { // WAVE_FORMAT_EXTENSIBLE: the sub-format's first two bytes
				format = int(binary.LittleEndian.Uint16(b[body+24:]))
			}
			haveFmt = true
		case "data":
			if !haveFmt {
				return nil, 0, errors.New("the WAV data comes before its format")
			}
			if format != 1 || bits != 16 {
				return nil, 0, fmt.Errorf("only 16-bit PCM WAV is read (this one is format %d, %d bits)", format, bits)
			}
			if channels < 1 || sampleRate <= 0 {
				return nil, 0, errors.New("the WAV format has no channels or sample rate")
			}
			end := int64(len(b))
			if size != 0 && size != 0xFFFFFFFF && int64(body)+size < end {
				end = int64(body) + size
			}
			data := b[body:end]
			frame := 2 * channels
			n := len(data) / frame
			pcm = make([]float32, n)
			for i := range n {
				sum := 0
				for ch := range channels {
					sum += int(int16(binary.LittleEndian.Uint16(data[i*frame+ch*2:])))
				}
				pcm[i] = float32(sum) / float32(channels) / 32768
			}
			return pcm, sampleRate, nil
		}
		if size == 0xFFFFFFFF {
			break
		}
		off = body + int(size) + int(size&1) // chunks are padded to an even size
	}
	return nil, 0, errors.New("the WAV file has no audio data")
}
