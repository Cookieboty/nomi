package convassets

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
)

var legacyImage = regexp.MustCompile(`^chat-asset://images/([a-z][a-z0-9]*-[A-Za-z0-9._-]+\.(?:png|jpg|jpeg|gif|webp))$`)

// ResolveReference accepts only an owned id or the old internal image scheme.
// It never follows arbitrary local paths or network URLs from historical text.
func (s *Store) ResolveReference(conversation, ref string) (Attachment, []byte, error) {
	if match := attachmentURL.FindStringSubmatch(ref); match != nil {
		if match[1] != conversation {
			return Attachment{}, nil, ErrNotFound
		}
		return s.Read(conversation, match[2])
	}
	if validID.MatchString(ref) {
		return s.Read(conversation, ref)
	}
	refs, err := s.List(conversation)
	if err != nil {
		return Attachment{}, nil, err
	}
	for _, a := range refs {
		if a.Source == ref {
			return s.Read(conversation, a.ID)
		}
	}
	match := legacyImage.FindStringSubmatch(ref)
	if match == nil {
		return Attachment{}, nil, ErrNotFound
	}
	p := filepath.Join(filepath.Dir(s.root), "chat", "images", match[1])
	st, err := os.Lstat(p)
	if err != nil {
		return Attachment{}, nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > MaxBytes {
		return Attachment{}, nil, ErrIntegrity
	}
	// Reject a symlink in every directory component as well as the leaf.
	real, err := filepath.EvalSymlinks(p)
	if err != nil || real != p {
		return Attachment{}, nil, errors.New("unsafe legacy image path")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return Attachment{}, nil, err
	}
	a, err := s.Import(conversation, "", match[1], ref, b)
	return a, b, err
}

func (s *Store) removeLegacyImage(a Attachment) error {
	match := legacyImage.FindStringSubmatch(a.Source)
	// Generated and uploaded aliases are conversation-owned unless another owner retains them.
	if match == nil {
		return nil
	}
	p := filepath.Join(filepath.Dir(s.root), "chat", "images", match[1])
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Materialize creates a narrow read-only delivery copy for a local CLI. This is
// not a grant to the original source directory or to the private data root.
func (s *Store) Materialize(conversation, id string) (string, error) {
	unlock, err := s.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	if err = s.check(conversation); err != nil {
		return "", err
	}
	var found *Attachment
	for _, a := range s.state.References[conversation] {
		if a.ID == id {
			cp := a
			found = &cp
			break
		}
	}
	if found == nil {
		return "", ErrNotFound
	}
	b, err := s.readLocked(*found)
	if err != nil {
		return "", err
	}
	p := filepath.Join(s.root, "delivery", conversation, id, found.Name)
	// atomicWrite replaces a malicious leaf rather than following it.
	dir := filepath.Dir(p)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || real != dir {
		return "", ErrIntegrity
	}
	if err = atomicWrite(p, b); err != nil {
		return "", err
	}
	if err = os.Chmod(p, 0400); err != nil {
		return "", err
	}
	return p, nil
}
