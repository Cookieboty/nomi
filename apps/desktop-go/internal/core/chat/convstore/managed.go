package convstore

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
)

const managedVersion = 2
const maxManagedBytes = 256 << 20

var ErrManagedCorrupt = errors.New("managed authority corrupt or unsupported; refusing legacy fallback")
var ErrManagedConflict = errors.New("managed authority version conflict; reopen required")

type LegacyArchive struct {
	Index, Meta, Messages, Staging []byte
	SourceDigest                   string
}
type ManagedDocument struct {
	Deleted  bool `json:"Deleted,omitempty"`
	Version  int
	Sequence uint64
	Meta     []byte
	State    cr.Checkpoint
	Legacy   LegacyArchive
	Mappings []IDMapping
	Checksum string
}

func (s *Store) managedPath(id string) string { return filepath.Join(s.dir, "managed-v2", id+".json") }

type rawManagedEnvelope struct {
	Deleted  bool            `json:"Deleted,omitempty"`
	Version  int             `json:"Version"`
	Sequence uint64          `json:"Sequence"`
	Meta     json.RawMessage `json:"Meta"`
	State    json.RawMessage `json:"State"`
	Legacy   json.RawMessage `json:"Legacy"`
	Mappings json.RawMessage `json:"Mappings"`
	Checksum string          `json:"Checksum"`
}

func marshalManagedWithChecksum(d ManagedDocument) ([]byte, error) {
	d.Checksum = ""
	b, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	hexSum := hex.EncodeToString(sum[:])
	// Replace trailing empty `"Checksum":""}` (or splice before closing `}`) without re-marshaling.
	const emptyField = `,"Checksum":""}`
	if bytes.HasSuffix(b, []byte(emptyField)) {
		out := make([]byte, 0, len(b)+len(hexSum))
		out = append(out, b[:len(b)-len(emptyField)]...)
		out = append(out, `,"Checksum":"`...)
		out = append(out, hexSum...)
		out = append(out, `"}`...)
		return out, nil
	}
	if len(b) > 0 && b[len(b)-1] == '}' {
		out := make([]byte, 0, len(b)+14+len(hexSum)+2)
		out = append(out, b[:len(b)-1]...)
		out = append(out, `,"Checksum":"`...)
		out = append(out, hexSum...)
		out = append(out, `"}`...)
		return out, nil
	}
	d.Checksum = hexSum
	return json.Marshal(d)
}

func documentSum(d ManagedDocument) string {
	d.Checksum = ""
	b, _ := json.Marshal(d)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func rawEnvelopeSum(b []byte) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var env rawManagedEnvelope
	if err := dec.Decode(&env); err != nil || dec.More() {
		return "", false
	}
	if len(env.Meta) == 0 {
		env.Meta = json.RawMessage("null")
	}
	if len(env.State) == 0 {
		env.State = json.RawMessage("null")
	}
	if len(env.Legacy) == 0 {
		env.Legacy = json.RawMessage("null")
	}
	if len(env.Mappings) == 0 {
		env.Mappings = json.RawMessage("null")
	}
	env.Checksum = ""
	clean, err := json.Marshal(env)
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(clean)
	return hex.EncodeToString(sum[:]), true
}

func verifyDocumentSum(b []byte, d ManagedDocument) bool {
	if d.Checksum == "" {
		return false
	}
	if fastSum, ok := fastTrailingEnvelopeSum(b, d.Checksum); ok {
		return fastSum
	}
	if rawSum, ok := rawEnvelopeSum(b); ok && d.Checksum == rawSum {
		return true
	}
	return d.Checksum == documentSum(d)
}

// fastTrailingEnvelopeSum 命中 marshalManagedWithChecksum 写出的固定尾部 `,"Checksum":"<64hex>"}`，
// 直接在原始字节上做一次流式 SHA-256 校验，跳过二次反序列化与重序列化。
func fastTrailingEnvelopeSum(b []byte, checksum string) (bool, bool) {
	const prefix = `,"Checksum":"`
	const hexLen = 64
	const suffix = `"}`
	trimmed := bytes.TrimRight(b, " \t\r\n")
	need := len(prefix) + hexLen + len(suffix)
	if len(trimmed) < need || !bytes.HasSuffix(trimmed, []byte(suffix)) {
		return false, false
	}
	tail := trimmed[len(trimmed)-need:]
	if !bytes.HasPrefix(tail, []byte(prefix)) {
		return false, false
	}
	if string(tail[len(prefix):len(prefix)+hexLen]) != checksum {
		return false, false
	}
	h := sha256.New()
	_, _ = h.Write(trimmed[:len(trimmed)-need])
	_, _ = h.Write([]byte(`,"Checksum":""}`))
	return hex.EncodeToString(h.Sum(nil)) == checksum, true
}

func readManaged(path string) (ManagedDocument, error) {
	base := filepath.Base(path)
	b, err := readRegularBounded(path, maxManagedBytes)
	if errors.Is(err, ErrMigrationBlocked) {
		return ManagedDocument{}, fmt.Errorf("%s: %w: %v", base, ErrManagedCorrupt, err)
	}
	if err != nil {
		return ManagedDocument{}, err
	}
	var d ManagedDocument
	if err := json.Unmarshal(b, &d); err != nil || d.Version != managedVersion || d.Sequence == 0 || !verifyDocumentSum(b, d) {
		return d, fmt.Errorf("%s: %w", base, ErrManagedCorrupt)
	}
	if _, id, err := normMeta(d.Meta, d.State.ConversationID); err != nil || id != d.State.ConversationID {
		return d, fmt.Errorf("%s: %w", base, ErrManagedCorrupt)
	}
	if err = cr.ValidateCheckpoint(d.State); err != nil {
		return d, fmt.Errorf("%s: %w: %v", base, ErrManagedCorrupt, err)
	}
	if base != d.State.ConversationID+".json" {
		return d, fmt.Errorf("%s: %w", base, ErrManagedCorrupt)
	}
	return d, nil
}

// ManagedLease is the only writer for one v2 conversation. Closing it revokes
// writes from the old in-memory Session; another process may then recover.
type ManagedLease struct {
	mu           sync.Mutex
	store        *Store
	id           string
	sequence     uint64
	unlock       func()
	closed       bool
	sessionBound bool
	ops          managedIO
	lastDoc      *ManagedDocument
	lastFP       fileFingerprint
}

func (s *Store) OpenManaged(id string) (*ManagedLease, error) {
	if !ValidID(id) {
		return nil, ErrBadID
	}
	unlock, err := lockPath(filepath.Join(s.dir, "managed-v2", id+".lock"))
	if err != nil {
		return nil, err
	}
	done, err := s.lockStore()
	if err != nil {
		unlock()
		return nil, err
	}
	defer done()
	if err := s.notDeleted(id); err != nil {
		unlock()
		return nil, err
	}
	path := s.managedPath(id)
	d, err := readManaged(path)
	if err != nil {
		unlock()
		return nil, err
	}
	if d.Deleted {
		unlock()
		return nil, ErrNotFound
	}
	l := &ManagedLease{store: s, id: id, sequence: d.Sequence, unlock: unlock, ops: defaultManagedIO()}
	if fp, ok := statFingerprint(path); ok {
		docCopy := d
		l.lastDoc = &docCopy
		l.lastFP = fp
	}
	return l, nil
}
func (l *ManagedLease) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.closed {
		l.closed = true
		l.lastDoc = nil
		l.unlock()
	}
	return nil
}
func (l *ManagedLease) Commit(state cr.Checkpoint) error { return l.commit(state, false) }
func (l *ManagedLease) Retire(state cr.Checkpoint) error { return l.commit(state, true) }
func (l *ManagedLease) commit(state cr.Checkpoint, deleted bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return ErrManagedConflict
	}
	if state.ConversationID != l.id {
		return ErrBadID
	}
	if err := cr.ValidateCheckpoint(state); err != nil {
		return err
	}
	done, err := l.store.lockStore()
	if err != nil {
		return err
	}
	defer done()
	if !deleted {
		if err := l.store.notDeleted(l.id); err != nil {
			return err
		}
	}
	path := l.store.managedPath(l.id)
	var old ManagedDocument
	if fp, ok := statFingerprint(path); ok && l.lastDoc != nil && fp == l.lastFP && l.lastDoc.Sequence == l.sequence {
		old = *l.lastDoc
	} else {
		old, err = readManaged(path)
		if err != nil {
			l.lastDoc = nil
			if l.store.managedCache != nil {
				delete(l.store.managedCache, path)
			}
			return err
		}
	}
	if old.Deleted {
		return ErrNotFound
	}
	if old.Sequence != l.sequence || old.Sequence == ^uint64(0) {
		return ErrManagedConflict
	}
	if !compatibleSuccessor(old.State, state) {
		return ErrManagedConflict
	}
	if state.Generation < old.State.Generation {
		return ErrManagedConflict
	}
	old.Sequence++
	old.State = state
	old.Deleted = deleted
	b, err := marshalManagedWithChecksum(old)
	if err != nil {
		return err
	}
	if err = atomicManaged(path, b, l.ops); err != nil {
		l.lastDoc = nil
		l.store.invalidateManagedSummaryCacheLocked(path)
		return err
	}
	l.store.invalidateManagedSummaryCacheLocked(path)
	l.sequence = old.Sequence
	if fp, ok := statFingerprint(path); ok {
		docCopy := old
		l.lastDoc = &docCopy
		l.lastFP = fp
	} else {
		l.lastDoc = nil
	}
	return nil
}

// UpdateMeta atomically updates controlled sidebar metadata fields on a leased managed document
// while keeping identity fields (id, createdAt, backend, projectId) and runtime state immutable.
func (l *ManagedLease) UpdateMeta(fn func(meta map[string]any) bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return ErrManagedConflict
	}
	if fn == nil {
		return nil
	}
	done, err := l.store.lockStore()
	if err != nil {
		return err
	}
	defer done()
	if err = l.store.notDeleted(l.id); err != nil {
		return err
	}
	path := l.store.managedPath(l.id)
	var old ManagedDocument
	if fp, ok := statFingerprint(path); ok && l.lastDoc != nil && fp == l.lastFP && l.lastDoc.Sequence == l.sequence {
		old = *l.lastDoc
	} else {
		old, err = readManaged(path)
		if err != nil {
			l.lastDoc = nil
			if l.store.managedCache != nil {
				delete(l.store.managedCache, path)
			}
			return err
		}
	}
	if old.Deleted {
		return ErrNotFound
	}
	if old.Sequence != l.sequence || old.Sequence == ^uint64(0) {
		return ErrManagedConflict
	}
	var meta map[string]any
	dec := json.NewDecoder(bytes.NewReader(old.Meta))
	dec.UseNumber()
	if err = dec.Decode(&meta); err != nil || meta == nil {
		return ErrManagedCorrupt
	}
	origCreatedAt, hasCreatedAt := meta["createdAt"]
	origBackend, hasBackend := meta["backend"]
	origProjectID, hasProjectID := meta["projectId"]
	if !fn(meta) {
		return nil
	}
	meta["id"] = l.id
	if hasCreatedAt {
		meta["createdAt"] = origCreatedAt
	} else {
		delete(meta, "createdAt")
	}
	if hasBackend {
		meta["backend"] = origBackend
	} else {
		delete(meta, "backend")
	}
	if hasProjectID {
		meta["projectId"] = origProjectID
	} else {
		delete(meta, "projectId")
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	norm, normID, err := normMeta(b, l.id)
	if err != nil {
		return err
	}
	if normID != l.id {
		return ErrBadID
	}
	old.Sequence++
	old.Meta = norm
	old.Checksum = ""
	docBytes, err := marshalManagedWithChecksum(old)
	if err != nil {
		return err
	}
	if err = atomicManaged(path, docBytes, l.ops); err != nil {
		l.lastDoc = nil
		l.store.invalidateManagedSummaryCacheLocked(path)
		return err
	}
	l.store.invalidateManagedSummaryCacheLocked(path)
	l.sequence = old.Sequence
	if fp, ok := statFingerprint(path); ok {
		docCopy := old
		l.lastDoc = &docCopy
		l.lastFP = fp
	} else {
		l.lastDoc = nil
	}
	return nil
}

// BindProjectIfUnset 仅在托管会话尚未绑定 projectId 时允许一次性写入，不改变已有绑定或其它身份字段。
func (l *ManagedLease) BindProjectIfUnset(projectID string) error {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return errors.New("projectId is required")
	}
	return l.writeProjectID(projectID, true)
}

// SetProjectID 更新托管会话的 projectId（空串表示解除项目绑定），保留 createdAt/backend 等受保护字段。
func (l *ManagedLease) SetProjectID(projectID string) error {
	return l.writeProjectID(strings.TrimSpace(projectID), false)
}

func (l *ManagedLease) writeProjectID(projectID string, requireUnset bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return ErrManagedConflict
	}
	done, err := l.store.lockStore()
	if err != nil {
		return err
	}
	defer done()
	path := l.store.managedPath(l.id)
	var old ManagedDocument
	if fp, ok := statFingerprint(path); ok && l.lastDoc != nil && fp == l.lastFP && l.lastDoc.Sequence == l.sequence {
		old = *l.lastDoc
	} else {
		old, err = readManaged(path)
		if err != nil {
			l.lastDoc = nil
			if l.store.managedCache != nil {
				delete(l.store.managedCache, path)
			}
			return err
		}
	}
	if old.Deleted {
		return ErrNotFound
	}
	if old.Sequence != l.sequence || old.Sequence == ^uint64(0) {
		return ErrManagedConflict
	}
	var meta map[string]any
	dec := json.NewDecoder(bytes.NewReader(old.Meta))
	dec.UseNumber()
	if err = dec.Decode(&meta); err != nil || meta == nil {
		return ErrManagedCorrupt
	}
	cur, _ := meta["projectId"].(string)
	cur = strings.TrimSpace(cur)
	if requireUnset && cur != "" {
		if cur == projectID {
			return nil
		}
		return errors.New("projectId is already bound")
	}
	if !requireUnset && cur == projectID {
		return nil
	}
	origCreatedAt, hasCreatedAt := meta["createdAt"]
	origBackend, hasBackend := meta["backend"]
	meta["id"] = l.id
	if projectID == "" {
		delete(meta, "projectId")
	} else {
		meta["projectId"] = projectID
	}
	if !requireUnset {
		meta["updatedAt"] = time.Now().UnixMilli()
	}
	if hasCreatedAt {
		meta["createdAt"] = origCreatedAt
	} else {
		delete(meta, "createdAt")
	}
	if hasBackend {
		meta["backend"] = origBackend
	} else {
		delete(meta, "backend")
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	norm, normID, err := normMeta(b, l.id)
	if err != nil {
		return err
	}
	if normID != l.id {
		return ErrBadID
	}
	old.Sequence++
	old.Meta = norm
	old.Checksum = ""
	docBytes, err := marshalManagedWithChecksum(old)
	if err != nil {
		return err
	}
	if err = atomicManaged(path, docBytes, l.ops); err != nil {
		l.lastDoc = nil
		l.store.invalidateManagedSummaryCacheLocked(path)
		return err
	}
	l.store.invalidateManagedSummaryCacheLocked(path)
	l.sequence = old.Sequence
	if fp, ok := statFingerprint(path); ok {
		docCopy := old
		l.lastDoc = &docCopy
		l.lastFP = fp
	} else {
		l.lastDoc = nil
	}
	return nil
}
func (l *ManagedLease) Session() (*cr.Session, error) {
	l.mu.Lock()
	if l.closed || l.sessionBound {
		l.mu.Unlock()
		return nil, ErrManagedConflict
	}
	l.sessionBound = true
	path := l.store.managedPath(l.id)
	var d ManagedDocument
	var err error
	if fp, ok := statFingerprint(path); ok && l.lastDoc != nil && fp == l.lastFP && l.lastDoc.Sequence == l.sequence {
		d = *l.lastDoc
	} else {
		d, err = readManaged(path)
		if err == nil {
			if fp2, ok2 := statFingerprint(path); ok2 {
				docCopy := d
				l.lastDoc = &docCopy
				l.lastFP = fp2
			}
		}
	}
	l.mu.Unlock()
	if err != nil {
		return nil, err
	}
	c, err := cr.RestoreCheckpoint(d.State)
	if err != nil {
		return nil, err
	}
	if err = c.AttachCommitter(l); err != nil {
		return nil, err
	}
	return c, nil
}
func (s *Store) ReadManaged(id string) (ManagedDocument, error) {
	if !ValidID(id) {
		return ManagedDocument{}, ErrBadID
	}
	done, err := s.lockStore()
	if err != nil {
		return ManagedDocument{}, err
	}
	defer done()
	return readManaged(s.managedPath(id))
}

// This is a trusted actor sink, never a UI/IPC state replacement endpoint.
// Preserve immutable audit revisions and binding identities even on a bad
// coordinator call. Event/receipt authentication is Session's responsibility.
func compatibleSuccessor(old, next cr.Checkpoint) bool {
	revisions := map[string]map[int]cr.Entry{}
	for _, e := range next.History {
		if revisions[e.ID] == nil {
			revisions[e.ID] = map[int]cr.Entry{}
		}
		revisions[e.ID][e.Revision] = e
	}
	for _, e := range old.History {
		n, ok := revisions[e.ID][e.Revision]
		if !ok || !reflect.DeepEqual(e, n) {
			return false
		}
	}
	bindings := map[string]cr.Binding{}
	for _, b := range next.Bindings {
		bindings[b.ID] = b
	}
	for _, b := range old.Bindings {
		n, ok := bindings[b.ID]
		if !ok || n.CompatKey != b.CompatKey || (b.NativeSessionID != "" && b.NativeSessionID != n.NativeSessionID) {
			return false
		}
	}
	for id, rev := range old.Completed {
		if next.Completed[id] < rev {
			return false
		}
	}
	for id, receipt := range old.Receipts {
		if next.Receipts[id] != receipt {
			return false
		}
	}
	for id, yes := range old.Attempted {
		if yes && !next.Attempted[id] {
			return false
		}
	}
	return true
}

func (s *Store) IsManaged(id string) bool {
	if !ValidID(id) {
		return false
	}
	return s.legacyWritable(id) != nil
}
