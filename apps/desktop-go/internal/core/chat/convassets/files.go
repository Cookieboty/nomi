package convassets

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// FilePath resolves a conversation-owned reference for the existing filesystem
// tools. Physical object-store paths never confer authority; delivery paths must
// match both the current owner and the registered filename exactly.
func (s *Store) FilePath(conversation, ref string) (Attachment, string, bool, error) {
	id := ""
	switch {
	case strings.HasPrefix(ref, "attachment:"):
		id = strings.TrimPrefix(ref, "attachment:")
	case strings.HasPrefix(ref, "chat-asset://attachments/"):
		m := attachmentURL.FindStringSubmatch(ref)
		if m == nil || m[1] != conversation {
			return Attachment{}, "", true, ErrNotFound
		}
		id = m[2]
	case filepath.IsAbs(ref) && (filepath.Clean(ref) == s.root || strings.HasPrefix(filepath.Clean(ref), s.root+string(os.PathSeparator))):
		rel, err := filepath.Rel(filepath.Join(s.root, "delivery", conversation), ref)
		parts := strings.Split(rel, string(os.PathSeparator))
		if err != nil || len(parts) != 2 || !validID.MatchString(parts[0]) {
			return Attachment{}, "", true, ErrNotFound
		}
		id = parts[0]
	default:
		return Attachment{}, "", false, nil
	}
	if !validID.MatchString(id) {
		return Attachment{}, "", true, ErrNotFound
	}
	a, _, err := s.Read(conversation, id)
	if err != nil {
		return Attachment{}, "", true, err
	}
	if filepath.IsAbs(ref) && filepath.Clean(ref) != s.deliveryPath(conversation, a) {
		return Attachment{}, "", true, ErrNotFound
	}
	p, err := s.Materialize(conversation, id)
	return a, p, true, err
}

func (s *Store) deliveryPath(conversation string, a Attachment) string {
	return filepath.Join(s.root, "delivery", conversation, a.ID, a.Name)
}

// VerifyFile rechecks revocation, object integrity and delivery integrity after
// parsing or an asynchronous provider authorization. No stale snapshot is
// published when its conversation was deleted during the read.
func (s *Store) VerifyFile(conversation, id, path string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err = s.check(conversation); err != nil {
		return err
	}
	for _, a := range s.state.References[conversation] {
		if a.ID != id {
			continue
		}
		if path != s.deliveryPath(conversation, a) {
			return ErrNotFound
		}
		if _, err = s.readLocked(a); err != nil {
			return err
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil || real != path {
			return ErrIntegrity
		}
		b, err := readObject(path)
		if err != nil {
			return err
		}
		return validatePayload(a, b)
	}
	return ErrNotFound
}

// ReadRegularFile reads a verified non-symlink regular file up to MaxBytes.
func ReadRegularFile(path string) (string, []byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", nil, err
	}
	ls, err := os.Lstat(path)
	if err != nil {
		return "", nil, err
	}
	if !st.Mode().IsRegular() || ls.Mode()&os.ModeSymlink != 0 || !os.SameFile(st, ls) || st.Size() > MaxBytes {
		return "", nil, ErrIntegrity
	}
	b := make([]byte, st.Size())
	if _, err = io.ReadFull(f, b); err != nil {
		return "", nil, err
	}
	return filepath.Base(path), b, nil
}
