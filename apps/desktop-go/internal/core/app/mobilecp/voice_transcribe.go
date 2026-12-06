package mobilecp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

const (
	maxVoiceUploadBytes    = 4 << 20
	maxVoiceChunkRawBytes  = 140 << 10
	maxVoiceUploadsPerConn = 2
	maxVoiceTotalChunks    = 64
	voiceUploadTTL         = 2 * time.Minute
)

// VoiceTranscriber：可选扩展接口，由宿主适配桌面端语音识别服务。
type VoiceTranscriber interface {
	TranscribeVoice(ctx context.Context, wav []byte) (string, error)
}

type voiceUploadEntry struct {
	conn        *conn
	totalChunks int
	chunks      map[int][]byte
	totalBytes  int
	updatedAt   time.Time
}

type voiceUploadStore struct {
	mu    sync.Mutex
	items map[string]*voiceUploadEntry
}

func newVoiceUploadStore() *voiceUploadStore {
	return &voiceUploadStore{items: map[string]*voiceUploadEntry{}}
}

func (st *voiceUploadStore) abortConn(c *conn) {
	if st == nil || c == nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for id, entry := range st.items {
		if entry.conn == c {
			delete(st.items, id)
		}
	}
}

func (st *voiceUploadStore) addChunk(c *conn, uploadID string, chunkIndex, totalChunks int, data []byte) ([]byte, bool, error) {
	if len(data) == 0 {
		return nil, false, errCode(CodeBadInput, "audio chunk is empty")
	}
	if len(data) > maxVoiceChunkRawBytes {
		return nil, false, errCode(CodeBadInput, "audio chunk exceeds size limit")
	}
	if totalChunks <= 1 {
		return data, true, nil
	}
	if uploadID == "" || len(uploadID) > 128 {
		return nil, false, errCode(CodeBadInput, "uploadId is required for chunked audio")
	}
	if totalChunks > maxVoiceTotalChunks || chunkIndex < 0 || chunkIndex >= totalChunks {
		return nil, false, errCode(CodeBadInput, "invalid audio chunk index")
	}

	now := time.Now()
	st.mu.Lock()
	defer st.mu.Unlock()

	for id, e := range st.items {
		if now.Sub(e.updatedAt) > voiceUploadTTL {
			delete(st.items, id)
		}
	}

	entry, exists := st.items[uploadID]
	if !exists {
		active := 0
		for _, e := range st.items {
			if e.conn == c {
				active++
			}
		}
		if active >= maxVoiceUploadsPerConn {
			return nil, false, errCode(CodeBadInput, "too many pending voice uploads")
		}
		entry = &voiceUploadEntry{
			conn:        c,
			totalChunks: totalChunks,
			chunks:      map[int][]byte{},
			updatedAt:   now,
		}
		st.items[uploadID] = entry
	} else if entry.conn != c || entry.totalChunks != totalChunks {
		return nil, false, errCode(CodeBadInput, "uploadId conflict")
	}

	if prev, dup := entry.chunks[chunkIndex]; dup {
		entry.totalBytes -= len(prev)
	}
	if entry.totalBytes+len(data) > maxVoiceUploadBytes {
		delete(st.items, uploadID)
		return nil, false, errCode(CodeBadInput, "voice audio is too large")
	}
	entry.chunks[chunkIndex] = data
	entry.totalBytes += len(data)
	entry.updatedAt = now

	if len(entry.chunks) < entry.totalChunks {
		return nil, false, nil
	}

	delete(st.items, uploadID)
	wav := make([]byte, 0, entry.totalBytes)
	for i := 0; i < entry.totalChunks; i++ {
		part := entry.chunks[i]
		if len(part) == 0 {
			return nil, false, errCode(CodeBadInput, "missing audio chunk")
		}
		wav = append(wav, part...)
	}
	return wav, true, nil
}

func (s *Service) doVoiceTranscribe(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if s.sessions == nil || s.sessions.src == nil {
		return nil, errCode(CodeUnavailable, "voice transcription is unavailable")
	}
	src, ok := s.sessions.src.(VoiceTranscriber)
	if !ok {
		return nil, errCode(CodeUnavailable, "voice transcription is unavailable")
	}

	var in struct {
		UploadID    string `json:"uploadId"`
		ChunkIndex  int    `json:"chunkIndex"`
		TotalChunks int    `json:"totalChunks"`
		AudioBase64 string `json:"audioBase64"`
	}
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}

	b64 := strings.TrimSpace(in.AudioBase64)
	if b64 == "" {
		return nil, errCode(CodeBadInput, "audioBase64 is required")
	}
	chunkBytes, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, errCode(CodeBadInput, "invalid base64 audio")
	}

	totalChunks := in.TotalChunks
	if totalChunks <= 0 {
		totalChunks = 1
	}
	if s.voiceUploads == nil {
		s.voiceUploads = newVoiceUploadStore()
	}
	wav, done, err := s.voiceUploads.addChunk(c, strings.TrimSpace(in.UploadID), in.ChunkIndex, totalChunks, chunkBytes)
	if err != nil {
		return nil, err
	}
	if !done {
		return map[string]any{
			"pending":    true,
			"chunkIndex": in.ChunkIndex,
		}, nil
	}

	if len(wav) < 44 || string(wav[:4]) != "RIFF" {
		return nil, errCode(CodeBadInput, "invalid WAV audio")
	}
	text, err := src.TranscribeVoice(ctx, wav)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"text": text}, nil
}
