package syllafmt

// audio.go — multi-format audio encoder for CLI and OpenAI-compatible TTS API.
//   - Built-in pure Go (zero CGO, zero external binary): wav, flac, pcm, mp3 (shine-mp3 fallback)
//   - Optional system ffmpeg on PATH (or platform encoder such as Android MediaCodec): mp3 (preferred LAME), opus, ogg, aac

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/braheezy/shine-mp3/pkg/mp3"
)

// AudioEncoderFunc encodes mono 16-bit little-endian PCM into a normalized
// audio format (e.g. "aac", "opus", "ogg", "mp3").
type AudioEncoderFunc func(pcmS16LE []byte, sampleRate int, format string) ([]byte, error)

var (
	customEncMu sync.RWMutex
	customEncs  = map[string]AudioEncoderFunc{}
)

// RegisterAudioEncoder installs a platform-native encoder callback (such as
// Android MediaCodec) for the given format names when ffmpeg is absent.
func RegisterAudioEncoder(formats []string, fn AudioEncoderFunc) {
	customEncMu.Lock()
	defer customEncMu.Unlock()
	for _, raw := range formats {
		norm, err := NormalizeAudioFormat(raw)
		if err != nil {
			continue
		}
		if fn == nil {
			delete(customEncs, norm)
		} else {
			customEncs[norm] = fn
		}
	}
}

func lookupCustomAudioEncoder(norm string) AudioEncoderFunc {
	customEncMu.RLock()
	defer customEncMu.RUnlock()
	return customEncs[norm]
}

// HasCustomAudioEncoder reports whether a platform-native encoder callback is
// registered for format.
func HasCustomAudioEncoder(format string) bool {
	norm, err := NormalizeAudioFormat(format)
	if err != nil {
		return false
	}
	return lookupCustomAudioEncoder(norm) != nil
}

// CanEncodeFormat reports whether format can be encoded right now via built-in
// pure Go, a registered platform encoder, or ffmpeg on PATH.
func CanEncodeFormat(format string) bool {
	norm, err := NormalizeAudioFormat(format)
	if err != nil {
		return false
	}
	switch norm {
	case "wav", "flac", "pcm", "mp3":
		return true
	default:
		return lookupCustomAudioEncoder(norm) != nil || HasFFmpeg()
	}
}

// SupportedAudioFormats lists every accepted output audio format identifier.
var SupportedAudioFormats = []string{"wav", "flac", "pcm", "mp3", "opus", "ogg", "aac"}

// HasFFmpeg reports whether ffmpeg is available on PATH for lossy formats.
func HasFFmpeg() bool {
	_, err := exec.LookPath("ffmpeg")
	return err == nil
}

// NormalizeAudioFormat validates and normalizes a format name or MIME alias.
func NormalizeAudioFormat(format string) (string, error) {
	f := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(format, ".")))
	switch f {
	case "", "wav", "wave", "audio/wav", "audio/x-wav":
		return "wav", nil
	case "flac", "audio/flac":
		return "flac", nil
	case "pcm", "raw", "s16le", "audio/pcm":
		return "pcm", nil
	case "mp3", "mpeg", "audio/mpeg", "audio/mp3":
		return "mp3", nil
	case "opus", "audio/opus":
		return "opus", nil
	case "ogg", "oga", "audio/ogg":
		return "ogg", nil
	case "aac", "m4a", "adts", "audio/aac":
		return "aac", nil
	default:
		return "", fmt.Errorf("unsupported audio format %q (supported: %s)", format, strings.Join(SupportedAudioFormats, ", "))
	}
}

// FormatFromPath infers an output format from a file extension (default "wav").
func FormatFromPath(path string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(strings.TrimSpace(path)), "."))
	switch ext {
	case "flac", "pcm", "raw", "mp3", "opus", "ogg", "aac", "wav":
		if ext == "raw" {
			return "pcm"
		}
		return ext
	default:
		return "wav"
	}
}

// AudioContentType returns the HTTP Content-Type for a normalized format.
func AudioContentType(format string) string {
	switch format {
	case "wav":
		return "audio/wav"
	case "flac":
		return "audio/flac"
	case "pcm":
		return "audio/pcm"
	case "mp3":
		return "audio/mpeg"
	case "opus", "ogg":
		return "audio/ogg"
	case "aac":
		return "audio/aac"
	default:
		return "application/octet-stream"
	}
}

// EncodeAudio encodes mono float32 PCM (in [-1, 1]) at sampleRate Hz into the
// requested format, returning encoded bytes and HTTP Content-Type.
func EncodeAudio(samples []float32, sampleRate int, format string) ([]byte, string, error) {
	norm, err := NormalizeAudioFormat(format)
	if err != nil {
		return nil, "", err
	}
	switch norm {
	case "wav":
		return WriteWavMono16(samples, sampleRate), AudioContentType(norm), nil
	case "pcm":
		return writeRawPCMMono16LE(samples), AudioContentType(norm), nil
	case "flac":
		return writeFLACMono16(samples, sampleRate), AudioContentType(norm), nil
	case "mp3":
		if HasFFmpeg() {
			data, err := encodeViaFFmpeg(samples, sampleRate, norm)
			if err == nil {
				return data, AudioContentType(norm), nil
			}
		}
		if fn := lookupCustomAudioEncoder(norm); fn != nil {
			data, err := fn(writeRawPCMMono16LE(samples), sampleRate, norm)
			if err != nil {
				return nil, "", err
			}
			return data, AudioContentType(norm), nil
		}
		data, err := writeMP3Mono16(samples, sampleRate)
		if err != nil {
			return nil, "", err
		}
		return data, AudioContentType(norm), nil
	case "opus", "ogg", "aac":
		if fn := lookupCustomAudioEncoder(norm); fn != nil && !HasFFmpeg() {
			data, err := fn(writeRawPCMMono16LE(samples), sampleRate, norm)
			if err != nil {
				return nil, "", err
			}
			return data, AudioContentType(norm), nil
		}
		data, err := encodeViaFFmpeg(samples, sampleRate, norm)
		if err != nil {
			return nil, "", err
		}
		return data, AudioContentType(norm), nil
	default:
		return nil, "", fmt.Errorf("unsupported audio format %q", format)
	}
}

func floatToInt16(s float32) int16 {
	v := float64(s)
	if math.IsNaN(v) {
		return 0
	}
	if v > 1.0 {
		v = 1.0
	} else if v < -1.0 {
		v = -1.0
	}
	q := int(math.Round(v * 32767.0))
	if q > 32767 {
		q = 32767
	} else if q < -32768 {
		q = -32768
	}
	return int16(q)
}

func writeRawPCMMono16LE(samples []float32) []byte {
	buf := make([]byte, len(samples)*2)
	for i, s := range samples {
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(floatToInt16(s)))
	}
	return buf
}

// writeMP3Mono16 encodes mono float32 PCM into a 128 kbps CBR MPEG Layer-III
// bitstream in pure Go using shine-mp3.
//
// Two upstream quirks in shine-mp3 v0.2.0 require working around:
//  1. NewEncoder(sr, 1) sets MPEG-1 mono sideInfoLen to 4+9 instead of 4+17,
//     producing frames 8 bytes too long; duplicating mono to stereo (L==R)
//     uses the correct 4+32 MPEG-1 stereo sideInfoLen.
//  2. Encoder.Write slices data[i:i+samplesPerPass] instead of multiplying by
//     channels; calling EncodeBufferInterleaved frame-by-frame avoids clipping.
func writeMP3Mono16(samples []float32, sampleRate int) ([]byte, error) {
	if _, err := mp3.CheckConfig(sampleRate, 128); err != nil {
		return nil, fmt.Errorf("mp3 encoder: %w", err)
	}
	const frame = mp3.SHINE_MAX_SAMPLES
	paddedLen := ((len(samples) + frame - 1) / frame) * frame
	if paddedLen == 0 {
		paddedLen = frame
	}
	// One extra silent frame flushes encoder delay samples cleanly.
	totalFrames := paddedLen + frame
	stereo := make([]int16, totalFrames*2)
	for i, s := range samples {
		v := floatToInt16(s)
		stereo[i*2] = v
		stereo[i*2+1] = v
	}
	enc := mp3.NewEncoder(sampleRate, 2)
	var out bytes.Buffer
	out.Grow(totalFrames / 3)
	step := frame * 2
	for i := 0; i < len(stereo); i += step {
		chunk, written := enc.EncodeBufferInterleaved(stereo[i : i+step])
		out.Write(chunk[:written])
	}
	return out.Bytes(), nil
}

func encodeViaFFmpeg(samples []float32, sampleRate int, format string) ([]byte, error) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, fmt.Errorf("format %q requires ffmpeg on PATH (built-in pure-Go formats: wav, flac, pcm)", format)
	}
	var codecArgs []string
	switch format {
	case "mp3":
		codecArgs = []string{"-c:a", "libmp3lame", "-b:a", "192k", "-f", "mp3"}
	case "opus", "ogg":
		codecArgs = []string{"-c:a", "libopus", "-b:a", "96k", "-f", "ogg"}
	case "aac":
		codecArgs = []string{"-c:a", "aac", "-b:a", "192k", "-f", "adts"}
	}
	args := append([]string{"-hide_banner", "-loglevel", "error", "-f", "wav", "-i", "pipe:0"}, codecArgs...)
	args = append(args, "pipe:1")

	cmd := exec.Command(ff, args...)
	cmd.Stdin = bytes.NewReader(WriteWavMono16(samples, sampleRate))
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("ffmpeg (%s): %s (%w)", format, msg, err)
		}
		return nil, fmt.Errorf("ffmpeg (%s): %w", format, err)
	}
	return stdout.Bytes(), nil
}

// --- Pure-Go RFC 9639 lossless 16-bit mono FLAC encoder ---

var (
	flacCRC8Table  [256]byte
	flacCRC16Table [256]uint16
)

func init() {
	for i := 0; i < 256; i++ {
		c8 := byte(i)
		for b := 0; b < 8; b++ {
			if c8&0x80 != 0 {
				c8 = (c8 << 1) ^ 0x07
			} else {
				c8 <<= 1
			}
		}
		flacCRC8Table[i] = c8

		c16 := uint16(i) << 8
		for b := 0; b < 8; b++ {
			if c16&0x8000 != 0 {
				c16 = (c16 << 1) ^ 0x8005
			} else {
				c16 <<= 1
			}
		}
		flacCRC16Table[i] = c16
	}
}

func flacCRC8(data []byte) byte {
	var c byte
	for _, b := range data {
		c = flacCRC8Table[c^b]
	}
	return c
}

func flacCRC16(data []byte) uint16 {
	var c uint16
	for _, b := range data {
		c = (c << 8) ^ flacCRC16Table[byte(c>>8)^b]
	}
	return c
}

type bitWriter struct {
	buf  []byte
	acc  uint64
	nbits int
}

func (bw *bitWriter) writeBits(val uint64, n int) {
	if n <= 0 {
		return
	}
	if n < 64 {
		val &= (uint64(1) << n) - 1
	}
	bw.acc = (bw.acc << n) | val
	bw.nbits += n
	for bw.nbits >= 8 {
		bw.nbits -= 8
		bw.buf = append(bw.buf, byte(bw.acc>>bw.nbits))
	}
}

func (bw *bitWriter) writeUnary(zeros int) {
	for zeros >= 32 {
		bw.writeBits(0, 32)
		zeros -= 32
	}
	if zeros > 0 {
		bw.writeBits(0, zeros)
	}
	bw.writeBits(1, 1)
}

func (bw *bitWriter) flushByte() {
	if bw.nbits > 0 {
		bw.buf = append(bw.buf, byte(bw.acc<<(8-bw.nbits)))
		bw.acc = 0
		bw.nbits = 0
	}
}

func appendFLACUTF8(dst []byte, v uint32) []byte {
	switch {
	case v < 0x80:
		return append(dst, byte(v))
	case v < 0x800:
		return append(dst, byte(0xC0|(v>>6)), byte(0x80|(v&0x3F)))
	case v < 0x10000:
		return append(dst, byte(0xE0|(v>>12)), byte(0x80|((v>>6)&0x3F)), byte(0x80|(v&0x3F)))
	case v < 0x200000:
		return append(dst,
			byte(0xF0|(v>>18)),
			byte(0x80|((v>>12)&0x3F)),
			byte(0x80|((v>>6)&0x3F)),
			byte(0x80|(v&0x3F)),
		)
	default:
		return append(dst,
			byte(0xF8|(v>>24)),
			byte(0x80|((v>>18)&0x3F)),
			byte(0x80|((v>>12)&0x3F)),
			byte(0x80|((v>>6)&0x3F)),
			byte(0x80|(v&0x3F)),
		)
	}
}

func writeFLACMono16(samples []float32, sampleRate int) []byte {
	const maxBlock = 4096
	n := len(samples)
	pcm := make([]int16, n)
	hasher := md5.New()
	var tmp [4096 * 2]byte
	for off := 0; off < n; off += maxBlock {
		end := off + maxBlock
		if end > n {
			end = n
		}
		k := 0
		for i := off; i < end; i++ {
			q := floatToInt16(samples[i])
			pcm[i] = q
			binary.LittleEndian.PutUint16(tmp[k:], uint16(q))
			k += 2
		}
		hasher.Write(tmp[:k])
	}
	md5Sum := hasher.Sum(nil)

	out := make([]byte, 0, 42+n)
	out = append(out, 'f', 'L', 'a', 'C')
	// STREAMINFO metadata block (last=1, type=0, length=34).
	out = append(out, 0x80, 0x00, 0x00, 34)
	blkSize := uint16(maxBlock)
	if n > 0 && n < maxBlock {
		if n < 16 {
			blkSize = 16
		} else {
			blkSize = uint16(n)
		}
	}
	var si [34]byte
	binary.BigEndian.PutUint16(si[0:2], blkSize)
	binary.BigEndian.PutUint16(si[2:4], blkSize)
	// minFrameSize / maxFrameSize = 0 (unknown)
	packed := (uint64(sampleRate&0xFFFFF) << 44) |
		(uint64(0) << 41) | // mono (channels - 1 = 0)
		(uint64(15) << 36) | // 16-bit (bps - 1 = 15)
		(uint64(n) & ((1 << 36) - 1))
	binary.BigEndian.PutUint64(si[10:18], packed)
	copy(si[18:34], md5Sum)
	out = append(out, si[:]...)

	srCode := byte(0x00) // get from STREAMINFO
	switch sampleRate {
	case 48000:
		srCode = 0x0A
	case 44100:
		srCode = 0x09
	case 24000:
		srCode = 0x06
	case 22050:
		srCode = 0x05
	case 16000:
		srCode = 0x04
	}

	var resBuf [maxBlock]int64
	var zigBuf [maxBlock]uint64
	var bestSub []byte
	for frameIdx, off := uint32(0), 0; off < n; frameIdx, off = frameIdx+1, off+maxBlock {
		end := off + maxBlock
		if end > n {
			end = n
		}
		block := pcm[off:end]
		bs := len(block)

		frameStart := len(out)
		var bsCode byte
		if bs == 4096 {
			bsCode = 0x0C
		} else if bs <= 256 {
			bsCode = 0x06
		} else {
			bsCode = 0x07
		}
		out = append(out, 0xFF, 0xF8, (bsCode<<4)|srCode, 0x08) // mono, 16-bit
		out = appendFLACUTF8(out, frameIdx)
		if bsCode == 0x06 {
			out = append(out, byte(bs-1))
		} else if bsCode == 0x07 {
			out = append(out, byte((bs-1)>>8), byte(bs-1))
		}
		out = append(out, flacCRC8(out[frameStart:]))

		bestSub = encodeFLACSubframe16(block, resBuf[:bs], zigBuf[:bs], bestSub[:0])
		out = append(out, bestSub...)

		crc := flacCRC16(out[frameStart:])
		out = append(out, byte(crc>>8), byte(crc))
	}
	return out
}

func encodeFLACSubframe16(block []int16, res []int64, zig []uint64, dst []byte) []byte {
	bs := len(block)
	// Check CONSTANT subframe (common in silence).
	allEq := true
	first := block[0]
	for i := 1; i < bs; i++ {
		if block[i] != first {
			allEq = false
			break
		}
	}
	if allEq {
		return append(dst, 0x00, byte(uint16(first)>>8), byte(first))
	}

	// Choose best FIXED predictor order 0..3 by L1 residual sum.
	bestOrder := 0
	var bestSum uint64 = math.MaxUint64
	maxOrder := 3
	if bs <= 4 {
		maxOrder = 0
	}
	for order := 0; order <= maxOrder; order++ {
		var sum uint64
		for i := order; i < bs; i++ {
			var r int64
			x0 := int64(block[i])
			switch order {
			case 0:
				r = x0
			case 1:
				r = x0 - int64(block[i-1])
			case 2:
				r = x0 - 2*int64(block[i-1]) + int64(block[i-2])
			case 3:
				r = x0 - 3*int64(block[i-1]) + 3*int64(block[i-2]) - int64(block[i-3])
			}
			if r < 0 {
				sum += uint64(-r)
			} else {
				sum += uint64(r)
			}
		}
		if sum < bestSum {
			bestSum = sum
			bestOrder = order
		}
	}

	// Recompute residuals for bestOrder and zigzag-encode to unsigned.
	for i := bestOrder; i < bs; i++ {
		var r int64
		x0 := int64(block[i])
		switch bestOrder {
		case 0:
			r = x0
		case 1:
			r = x0 - int64(block[i-1])
		case 2:
			r = x0 - 2*int64(block[i-1]) + int64(block[i-2])
		case 3:
			r = x0 - 3*int64(block[i-1]) + 3*int64(block[i-2]) - int64(block[i-3])
		}
		res[i] = r
		if r >= 0 {
			zig[i] = uint64(r) << 1
		} else {
			zig[i] = (uint64(-r) << 1) - 1
		}
	}

	// Pick Rice partition order (4 => 16 partitions for 4096-sample frames).
	partOrder := 0
	if bs >= 256 && bs%16 == 0 && bs/16 > bestOrder {
		partOrder = 4
	}
	nParts := 1 << partOrder
	partSize := bs >> partOrder
	var params [16]int
	totalBits := 8 + bestOrder*16 + 2 + 4
	canRice := true
	for p := 0; p < nParts; p++ {
		start := p * partSize
		if p == 0 {
			start = bestOrder
		}
		end := (p + 1) * partSize
		cnt := end - start
		var sum uint64
		var maxU uint64
		for i := start; i < end; i++ {
			u := zig[i]
			sum += u
			if u > maxU {
				maxU = u
			}
		}
		// Pick optimal 4-bit Rice param k in [0..14] (method 00 = standard RICE).
		bestK := 0
		bestPBits := math.MaxInt
		mean := sum / uint64(cnt)
		guess := bits.Len64(mean)
		lo := guess - 2
		if lo < 0 {
			lo = 0
		}
		hi := guess + 2
		if hi > 14 {
			hi = 14
		}
		for k := lo; k <= hi; k++ {
			if (maxU >> k) > 4096 {
				continue
			}
			pb := 4 + cnt*(k+1)
			for i := start; i < end; i++ {
				pb += int(zig[i] >> k)
			}
			if pb < bestPBits {
				bestPBits = pb
				bestK = k
			}
		}
		if bestPBits == math.MaxInt {
			canRice = false
			break
		}
		params[p] = bestK
		totalBits += bestPBits
	}

	verbatimBytes := 1 + bs*2
	if canRice && (totalBits+7)/8 < verbatimBytes {
		bw := bitWriter{buf: dst}
		// Subframe header: 0 | (001000 | order) | 0
		bw.writeBits(uint64((8+bestOrder)<<1), 8)
		for i := 0; i < bestOrder; i++ {
			bw.writeBits(uint64(uint16(block[i])), 16)
		}
		bw.writeBits(0, 2) // coding method 00 = RICE (4-bit param)
		bw.writeBits(uint64(partOrder), 4)
		for p := 0; p < nParts; p++ {
			k := params[p]
			bw.writeBits(uint64(k), 4)
			start := p * partSize
			if p == 0 {
				start = bestOrder
			}
			end := (p + 1) * partSize
			for i := start; i < end; i++ {
				u := zig[i]
				bw.writeUnary(int(u >> k))
				if k > 0 {
					bw.writeBits(u, k)
				}
			}
		}
		bw.flushByte()
		return bw.buf
	}

	// Fallback: VERBATIM subframe (0b0_000001_0 = 0x02).
	dst = append(dst, 0x02)
	for _, q := range block {
		dst = append(dst, byte(uint16(q)>>8), byte(q))
	}
	return dst
}
