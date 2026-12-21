// Package convassets owns immutable conversation attachments. References, not
// paths supplied in messages, are the authority for reading and exporting data.
package convassets

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/chatassets"
)

const MaxBytes = 50 << 20

var (
	ErrNotFound  = errors.New("attachment_not_found")
	ErrDeleted   = errors.New("conversation_deleted")
	ErrIntegrity = errors.New("attachment_integrity_error")
	validID      = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)
	validHash    = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type Attachment struct {
	ID        string `json:"id"`
	AssetID   string `json:"assetId"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	MIME      string `json:"mime"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	MessageID string `json:"messageId,omitempty"`
	Source    string `json:"source"`
	CreatedAt int64  `json:"createdAt"`
}
type index struct {
	Version    int                     `json:"version"`
	References map[string][]Attachment `json:"references"`
	Deleted    map[string]bool         `json:"deleted"`
}
type Store struct {
	mu      sync.Mutex
	root    string
	state   index
	idxMtim int64
	idxSize int64
	idxOK   bool
}

func New(userData string) *Store {
	if real, err := filepath.EvalSymlinks(userData); err == nil {
		userData = real
	}
	if abs, err := filepath.Abs(userData); err == nil {
		userData = abs
	}
	s := &Store{root: filepath.Join(userData, "conversation-assets"), state: index{Version: 1, References: map[string][]Attachment{}, Deleted: map[string]bool{}}}
	return s
}

func (s *Store) check(id string) error {
	if !validID.MatchString(id) {
		return errors.New("invalid conversation id")
	}
	if s.state.Deleted[id] {
		return ErrDeleted
	}
	return nil
}
func digest(b []byte) string { v := sha256.Sum256(b); return hex.EncodeToString(v[:]) }
func (s *Store) file(hash string) (string, error) {
	if !validHash.MatchString(hash) {
		return "", ErrIntegrity
	}
	return filepath.Join(s.root, "objects", hash), nil
}
func atomicWrite(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return publish(f.Name(), path)
}
func (s *Store) save() error {
	b, e := json.Marshal(s.state)
	if e != nil {
		return e
	}
	p := filepath.Join(s.root, "index.json")
	if e = atomicWrite(p, b); e != nil {
		s.idxOK = false
		return e
	}
	if st, err := os.Stat(p); err == nil {
		s.idxMtim = st.ModTime().UnixNano()
		s.idxSize = st.Size()
		s.idxOK = true
	} else {
		s.idxOK = false
	}
	return nil
}
func cleanName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return '-'
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		return "attachment"
	}
	if len([]rune(name)) > 200 {
		name = string([]rune(name)[:200])
	}
	return name
}

// Import persists bytes before making the reference visible. Import retries for
// the same message, filename and content are idempotent. Object names are hashes.
func (s *Store) Import(conversation, message, name, source string, b []byte) (Attachment, error) {
	unlock, e := s.lock()
	if e != nil {
		return Attachment{}, e
	}
	defer unlock()
	return s.importLocked(conversation, message, name, source, b)
}
func (s *Store) importLocked(conversation, message, name, source string, b []byte) (Attachment, error) {
	if e := s.check(conversation); e != nil {
		return Attachment{}, e
	}
	if len(b) > MaxBytes {
		return Attachment{}, errors.New("attachment_too_large")
	}
	name = cleanName(name)
	hash := digest(b)
	id := digest([]byte(conversation + "\x00" + message + "\x00" + name + "\x00" + hash))[:24]
	refs := s.state.References[conversation]
	for _, a := range refs {
		if a.ID == id {
			if _, e := s.readLocked(a); e != nil {
				return Attachment{}, e
			}
			return a, nil
		}
	}
	mt := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	if mt == "" {
		mt = "application/octet-stream"
	}
	kind := "file"
	detected := http.DetectContentType(b)
	if strings.HasPrefix(detected, "image/") {
		w, h, ok := chatassets.ImageDimensions(b)
		if !ok || int64(w)*int64(h) > 80_000_000 {
			return Attachment{}, errors.New("invalid_image")
		}
		kind, mt = "image", detected
	} else if strings.HasPrefix(mt, "image/") {
		return Attachment{}, errors.New("invalid_image")
	}
	// A stable opaque identifier scoped to a conversation; no filesystem path is exposed.
	a := Attachment{ID: id, AssetID: hash, Kind: kind, Name: name, MIME: mt, Size: int64(len(b)), SHA256: hash, MessageID: message, Source: source, CreatedAt: time.Now().UnixMilli()}
	path, _ := s.file(hash)
	if old, e := readObject(path); e == nil {
		if digest(old) != hash {
			return Attachment{}, ErrIntegrity
		}
	} else if os.IsNotExist(e) {
		if e = atomicWrite(path, b); e != nil {
			return Attachment{}, e
		}
	} else {
		return Attachment{}, e
	}
	s.state.References[conversation] = append(append([]Attachment{}, refs...), a)
	if e := s.save(); e != nil {
		s.state.References[conversation] = refs
		return Attachment{}, e
	}
	return a, nil
}
func readObject(path string) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return nil, e
	}
	// Objects are created only by this service. Reject replacement symlinks as well.
	ls, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() || ls.Mode()&os.ModeSymlink != 0 || !os.SameFile(st, ls) || st.Size() > MaxBytes {
		return nil, ErrIntegrity
	}
	b, e := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if len(b) > MaxBytes {
		return nil, ErrIntegrity
	}
	return b, e
}
func (s *Store) List(conversation string) ([]Attachment, error) {
	unlock, e := s.lock()
	if e != nil {
		return nil, e
	}
	defer unlock()
	if e := s.check(conversation); e != nil {
		return nil, e
	}
	return append([]Attachment{}, s.state.References[conversation]...), nil
}
func (s *Store) lookup(conversation, id string) (Attachment, error) {
	unlock, e := s.lock()
	if e != nil {
		return Attachment{}, e
	}
	defer unlock()
	if e := s.check(conversation); e != nil {
		return Attachment{}, e
	}
	for _, a := range s.state.References[conversation] {
		if a.ID == id {
			return a, nil
		}
	}
	return Attachment{}, ErrNotFound
}

func (s *Store) Read(conversation, id string) (Attachment, []byte, error) {
	unlock, e := s.lock()
	if e != nil {
		return Attachment{}, nil, e
	}
	defer unlock()
	if e := s.check(conversation); e != nil {
		return Attachment{}, nil, e
	}
	for _, a := range s.state.References[conversation] {
		if a.ID == id {
			b, e := s.readLocked(a)
			return a, b, e
		}
	}
	return Attachment{}, nil, ErrNotFound
}
func (s *Store) readLocked(a Attachment) ([]byte, error) {
	p, e := s.file(a.SHA256)
	if e != nil {
		return nil, e
	}
	b, e := readObject(p)
	if e != nil {
		return nil, e
	}
	if e := validatePayload(a, b); e != nil {
		return nil, e
	}
	return b, nil
}

// Fork copies references, never bytes. Deleting either conversation must not
// remove objects still referenced by the other.
func (s *Store) Fork(from, to string) error {
	unlock, e := s.lock()
	if e != nil {
		return e
	}
	defer unlock()
	if e := s.check(from); e != nil {
		return e
	}
	if e := s.check(to); e != nil {
		return e
	}
	if len(s.state.References[to]) > 0 {
		return errors.New("target already has attachments")
	}
	s.state.References[to] = append([]Attachment{}, s.state.References[from]...)
	if e := s.save(); e != nil {
		delete(s.state.References, to)
		return e
	}
	return nil
}

// validateIndex fails closed on malformed ownership records instead of losing
// references and later treating live objects as garbage.
func validateIndex(v index) error {
	if v.Version != 1 || v.References == nil || v.Deleted == nil {
		return ErrIntegrity
	}
	for id, refs := range v.References {
		if !validID.MatchString(id) {
			return ErrIntegrity
		}
		if e := validateAttachments(refs); e != nil {
			return e
		}
	}
	for id := range v.Deleted {
		if !validID.MatchString(id) {
			return ErrIntegrity
		}
	}
	return nil
}
func validateAttachments(refs []Attachment) error {
	ids := map[string]bool{}
	for _, a := range refs {
		if !validID.MatchString(a.ID) || !validHash.MatchString(a.SHA256) || a.SHA256 != a.AssetID || ids[a.ID] || a.Size < 0 || a.Size > MaxBytes || a.Name != cleanName(a.Name) || (a.Kind != "file" && a.Kind != "image") {
			return ErrIntegrity
		}
		if (a.Kind == "image") != strings.HasPrefix(a.MIME, "image/") {
			return ErrIntegrity
		}
		ids[a.ID] = true
	}
	return nil
}

func validatePayload(a Attachment, b []byte) error {
	if len(b) > MaxBytes || int64(len(b)) != a.Size || digest(b) != a.SHA256 {
		return ErrIntegrity
	}
	detected := http.DetectContentType(b)
	if a.Kind == "image" {
		w, h, ok := chatassets.ImageDimensions(b)
		if !ok || detected != a.MIME || int64(w)*int64(h) > 80_000_000 {
			return ErrIntegrity
		}
	} else if strings.HasPrefix(detected, "image/") {
		return ErrIntegrity
	}
	return nil
}

// Share unions owned references when reopening the same native history. It does
// not authorize any new source path; all bytes must already exist in the store.
func (s *Store) Share(from, to string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err = s.check(from); err != nil {
		return err
	}
	if err = s.check(to); err != nil {
		return err
	}
	refs := append([]Attachment{}, s.state.References[to]...)
	ids := map[string]bool{}
	for _, a := range refs {
		ids[a.ID] = true
	}
	for _, a := range s.state.References[from] {
		if !ids[a.ID] {
			refs = append(refs, a)
			ids[a.ID] = true
		}
	}
	s.state.References[to] = refs
	return s.save()
}
