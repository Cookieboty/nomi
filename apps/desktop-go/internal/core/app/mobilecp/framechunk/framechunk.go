// Package framechunk provides a thin binary framing and reassembly layer carried
// inside relaycrypto E2EE frames (or binary WebSocket frames) so large contract
// results and asset payloads can cross the 1 MiB mobilecp-relay limit cleanly.
//
// Wire header (10 bytes):
//
//	ver(1) | kind(1) | msgID(4, BE) | idx(2, BE) | total(2, BE) | payload(<= MaxPayload)
package framechunk

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

const (
	Version    byte = 0x01
	HeaderSize      = 10
	// MaxPayload is the maximum payload size accepted by Assembler (256 KiB).
	MaxPayload = 256 << 10
	// SplitMaxPayload leaves generous headroom beneath maxRelayFrameBytes after header + GCM tag.
	SplitMaxPayload = 240 << 10
	// MaxTotalChunks matches uint16 capacity.
	MaxTotalChunks = 65535
	// DefaultMaxMessageBytes caps a single reassembled message (64 MiB matches contract WS).
	DefaultMaxMessageBytes = 64 << 20
	// DefaultMaxBufferBytes caps total in-flight partial message bytes per connection.
	DefaultMaxBufferBytes = 64 << 20
	// DefaultMessageTimeout evicts incomplete messages after 30s.
	DefaultMessageTimeout = 30 * time.Second
)

const (
	KindControl  byte = 0x01
	KindContract byte = 0x02
	KindAssetReq byte = 0x03
	KindAssetRes byte = 0x04
)

var (
	ErrBadChunk  = errors.New("framechunk: bad chunk")
	ErrTooLarge  = errors.New("framechunk: message exceeds size limit")
	ErrBufferCap = errors.New("framechunk: reassembly buffer limit reached")
)

var globalSeq atomic.Uint32

// NextMsgID returns a monotonically increasing message ID for this connection.
func NextMsgID() uint32 {
	return globalSeq.Add(1)
}

// IsChunkFrame reports whether raw looks like a versioned framechunk binary frame
// (as opposed to JSON text or a relaycrypto handshake frame).
func IsChunkFrame(raw []byte) bool {
	if len(raw) < HeaderSize || raw[0] != Version {
		return false
	}
	switch raw[1] {
	case KindControl, KindContract, KindAssetReq, KindAssetRes:
		return true
	default:
		return false
	}
}

// Split breaks payload into one or more framed chunks with payload <= MaxPayload.
func Split(kind byte, msgID uint32, payload []byte) ([][]byte, error) {
	if kind != KindControl && kind != KindContract && kind != KindAssetReq && kind != KindAssetRes {
		return nil, fmt.Errorf("%w: unknown kind %#x", ErrBadChunk, kind)
	}
	if len(payload) > DefaultMaxMessageBytes {
		return nil, ErrTooLarge
	}
	total := 1
	if len(payload) > 0 {
		total = (len(payload) + SplitMaxPayload - 1) / SplitMaxPayload
	}
	if total > MaxTotalChunks {
		return nil, ErrTooLarge
	}
	out := make([][]byte, total)
	for i := 0; i < total; i++ {
		start := i * SplitMaxPayload
		end := start + SplitMaxPayload
		if end > len(payload) {
			end = len(payload)
		}
		seg := payload[start:end]
		buf := make([]byte, HeaderSize+len(seg))
		buf[0] = Version
		buf[1] = kind
		binary.BigEndian.PutUint32(buf[2:6], msgID)
		binary.BigEndian.PutUint16(buf[6:8], uint16(i))
		binary.BigEndian.PutUint16(buf[8:10], uint16(total))
		copy(buf[HeaderSize:], seg)
		out[i] = buf
	}
	return out, nil
}

// AssemblerOptions configures memory and timeout limits for reassembly.
type AssemblerOptions struct {
	MaxMessageBytes int
	MaxBufferBytes  int
	Timeout         time.Duration
	Now             func() time.Time
}

type partialMsg struct {
	kind      byte
	total     int
	parts     [][]byte
	received  int
	byteCount int
	createdAt time.Time
}

// Assembler reassembles chunk frames per connection safely across goroutines.
type Assembler struct {
	maxMsg int
	maxBuf int
	ttl    time.Duration
	now    func() time.Time

	mu       sync.Mutex
	pending  map[uint32]*partialMsg
	buffered int
}

// NewAssembler creates an Assembler with safe defaults.
func NewAssembler(opts AssemblerOptions) *Assembler {
	maxMsg := opts.MaxMessageBytes
	if maxMsg <= 0 {
		maxMsg = DefaultMaxMessageBytes
	}
	maxBuf := opts.MaxBufferBytes
	if maxBuf <= 0 {
		maxBuf = DefaultMaxBufferBytes
	}
	ttl := opts.Timeout
	if ttl <= 0 {
		ttl = DefaultMessageTimeout
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Assembler{
		maxMsg:  maxMsg,
		maxBuf:  maxBuf,
		ttl:     ttl,
		now:     now,
		pending: map[uint32]*partialMsg{},
	}
}

// Push feeds one raw chunk frame. When all chunks of a message have arrived,
// done is true and kind/payload hold the full reassembled message.
func (a *Assembler) Push(raw []byte) (kind byte, payload []byte, done bool, err error) {
	if !IsChunkFrame(raw) {
		return 0, nil, false, ErrBadChunk
	}
	kind = raw[1]
	msgID := binary.BigEndian.Uint32(raw[2:6])
	idx := int(binary.BigEndian.Uint16(raw[6:8]))
	total := int(binary.BigEndian.Uint16(raw[8:10]))
	seg := raw[HeaderSize:]
	if total <= 0 || idx >= total || len(seg) > MaxPayload {
		return 0, nil, false, ErrBadChunk
	}
	// Single-chunk fast path bypasses map allocation completely.
	if total == 1 {
		if len(seg) > a.maxMsg {
			return 0, nil, false, ErrTooLarge
		}
		cp := make([]byte, len(seg))
		copy(cp, seg)
		return kind, cp, true, nil
	}

	now := a.now()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.evictExpiredLocked(now)

	p := a.pending[msgID]
	if p == nil {
		p = &partialMsg{
			kind:      kind,
			total:     total,
			parts:     make([][]byte, total),
			createdAt: now,
		}
		a.pending[msgID] = p
	} else if p.kind != kind || p.total != total {
		a.dropLocked(msgID)
		return 0, nil, false, ErrBadChunk
	}
	if p.parts[idx] != nil {
		return 0, nil, false, nil // duplicate chunk ignored safely
	}
	if p.byteCount+len(seg) > a.maxMsg {
		a.dropLocked(msgID)
		return 0, nil, false, ErrTooLarge
	}
	if a.buffered+len(seg) > a.maxBuf {
		return 0, nil, false, ErrBufferCap
	}
	cp := make([]byte, len(seg))
	copy(cp, seg)
	p.parts[idx] = cp
	p.received++
	p.byteCount += len(seg)
	a.buffered += len(seg)

	if p.received < p.total {
		return 0, nil, false, nil
	}
	full := make([]byte, 0, p.byteCount)
	for _, part := range p.parts {
		full = append(full, part...)
	}
	a.dropLocked(msgID)
	return kind, full, true, nil
}

func (a *Assembler) dropLocked(msgID uint32) {
	if p := a.pending[msgID]; p != nil {
		a.buffered -= p.byteCount
		if a.buffered < 0 {
			a.buffered = 0
		}
		delete(a.pending, msgID)
	}
}

func (a *Assembler) evictExpiredLocked(now time.Time) {
	for id, p := range a.pending {
		if now.Sub(p.createdAt) > a.ttl {
			a.dropLocked(id)
		}
	}
}

// Reset clears all buffered partial messages.
func (a *Assembler) Reset() {
	a.mu.Lock()
	a.pending = map[uint32]*partialMsg{}
	a.buffered = 0
	a.mu.Unlock()
}
