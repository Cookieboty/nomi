package convassets

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

const UploadChunkBytes = 1 << 20

type uploadReceipt struct {
	Attachment Attachment `json:"attachment"`
	Offset     int64      `json:"offset"`
	ChunkHash  string     `json:"chunkHash"`
}

// UploadChunk is idempotent at a byte offset. No partial object becomes readable.
func (s *Store) UploadChunk(conversation, upload, name, source string, offset int64, final bool, b []byte) (*Attachment, error) {
	if !validID.MatchString(upload) || offset < 0 || offset > MaxBytes || len(b) > UploadChunkBytes || offset+int64(len(b)) > MaxBytes {
		return nil, errors.New("invalid_upload_chunk")
	}
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err = s.check(conversation); err != nil {
		return nil, err
	}
	dir := filepath.Join(s.root, "uploads", conversation, upload)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || real != dir {
		return nil, ErrIntegrity
	}
	if raw, e := readObject(filepath.Join(dir, "result.json")); e == nil {
		var receipt uploadReceipt
		if json.Unmarshal(raw, &receipt) != nil {
			return nil, ErrIntegrity
		}
		a := receipt.Attachment
		if !final || receipt.Offset != offset || receipt.ChunkHash != digest(b) {
			return nil, errors.New("upload_retry_conflict")
		}
		if a.Name != cleanName(name) || a.Source != source {
			return nil, ErrIntegrity
		}
		if _, err = s.readLocked(a); err != nil {
			return nil, err
		}
		return &a, nil
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	info := struct{ Name, Source string }{cleanName(name), source}
	meta, _ := json.Marshal(info)
	infoPath := filepath.Join(dir, "info.json")
	if old, e := readObject(infoPath); e == nil {
		if !bytes.Equal(old, meta) {
			return nil, errors.New("upload_identity_conflict")
		}
	} else if os.IsNotExist(e) {
		if offset != 0 {
			return nil, errors.New("upload_offset_mismatch")
		}
		if err = atomicWrite(infoPath, meta); err != nil {
			return nil, err
		}
	} else {
		return nil, e
	}
	p := filepath.Join(dir, "bytes")
	old, err := readObject(p)
	if os.IsNotExist(err) {
		old = nil
		err = nil
	}
	if err != nil {
		return nil, err
	}
	if int64(len(old)) < offset {
		return nil, errors.New("upload_offset_mismatch")
	}
	end := offset + int64(len(b))
	if int64(len(old)) > offset {
		if end > int64(len(old)) || !bytes.Equal(old[offset:end], b) {
			return nil, errors.New("upload_retry_conflict")
		}
	} else {
		old = append(old, b...)
		if err = atomicWrite(p, old); err != nil {
			return nil, err
		}
	}
	if !final {
		return nil, nil
	}
	if end != int64(len(old)) {
		return nil, errors.New("upload_final_offset_mismatch")
	}
	a, err := s.importLocked(conversation, "", info.Name, source, old)
	if err != nil {
		return nil, err
	}
	// Retain a tiny completed upload receipt for safe final-frame retries.
	if err = atomicWrite(filepath.Join(dir, "result.json"), mustJSON(uploadReceipt{Attachment: a, Offset: offset, ChunkHash: digest(b)})); err != nil {
		return nil, err
	}
	if err = os.Remove(p); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return &a, nil
}
func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
