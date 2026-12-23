package studio

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/imgassets"
)

const (
	maxPayloadBytes = 4 << 20 // 4 MiB per item payload
	maxAssetBytes   = imgassets.CanvasMaxBytes
)

type indexRecord struct {
	DocID      string `json:"docId"`
	StudioType string `json:"studioType"`
	Title      string `json:"title"`
	ProjectID  string `json:"projectId,omitempty"`
	SessionID  string `json:"sessionId,omitempty"`
	StorageDir string `json:"storageDir"`
	UpdatedAt  int64  `json:"updatedAt"`
}

type indexFile struct {
	Docs map[string]indexRecord `json:"docs"`
}

// Store handles dual-track disk persistence for Studio documents:
// project-bound docs live under `<projectRoot>/.nomi/studios/<docId>/`;
// standalone drafts live under `<userData>/studios/<docId>/`.
type Store struct {
	userData           string
	resolveProjectRoot func(projectID string) string
}

func newStore(userData string, resolveProjectRoot func(string) string) *Store {
	return &Store{
		userData:           userData,
		resolveProjectRoot: resolveProjectRoot,
	}
}

func (s *Store) globalBaseDir() string {
	return filepath.Join(s.userData, "studios")
}

func (s *Store) indexPath() string {
	return filepath.Join(s.globalBaseDir(), "index.json")
}

func (s *Store) readIndex() indexFile {
	out := indexFile{Docs: map[string]indexRecord{}}
	raw, err := os.ReadFile(s.indexPath())
	if err != nil {
		return out
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Docs == nil {
		out.Docs = map[string]indexRecord{}
	}
	return out
}

func (s *Store) writeIndex(idx indexFile) error {
	if idx.Docs == nil {
		idx.Docs = map[string]indexRecord{}
	}
	return writeJSONAtomic(s.indexPath(), idx)
}

func (s *Store) allowedBaseDir(projectID string) (string, error) {
	if projectID != "" {
		if s.resolveProjectRoot == nil {
			return "", fmt.Errorf("%w: unresolved project %q", ErrEscape, projectID)
		}
		root := strings.TrimSpace(s.resolveProjectRoot(projectID))
		if root == "" {
			return "", fmt.Errorf("%w: unresolved project %q", ErrEscape, projectID)
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			return "", err
		}
		return filepath.Join(abs, ".nomi", "studios"), nil
	}
	return s.globalBaseDir(), nil
}

func (s *Store) docDirForNew(docID, projectID string) (string, error) {
	if !IsValidID(docID) {
		return "", fmt.Errorf("%w: invalid docId", ErrBadInput)
	}
	base, err := s.allowedBaseDir(projectID)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, docID), nil
}

func (s *Store) verifyDocDir(rec indexRecord) (string, bool) {
	if !IsValidID(rec.DocID) || rec.StorageDir == "" {
		return "", false
	}
	expectedBase := s.globalBaseDir()
	if rec.ProjectID != "" && s.resolveProjectRoot != nil {
		if root := strings.TrimSpace(s.resolveProjectRoot(rec.ProjectID)); root != "" {
			if absRoot, err := filepath.Abs(root); err == nil {
				expectedBase = filepath.Join(absRoot, ".nomi", "studios")
			}
		}
	}
	// Accept either resolved project base or global base (in case project was later unbound).
	globalAbs, _ := filepath.Abs(s.globalBaseDir())
	expAbs, _ := filepath.Abs(expectedBase)
	dirAbs, err := filepath.Abs(rec.StorageDir)
	if err != nil {
		return "", false
	}
	sep := string(filepath.Separator)
	inExpected := strings.HasPrefix(dirAbs, expAbs+sep)
	inGlobal := strings.HasPrefix(dirAbs, globalAbs+sep)
	if !inExpected && !inGlobal {
		return "", false
	}
	if _, err := os.Stat(dirAbs); err != nil {
		return "", false
	}
	realDir, err := filepath.EvalSymlinks(dirAbs)
	if err != nil {
		return "", false
	}
	allowedBase := globalAbs
	if inExpected {
		allowedBase = expAbs
	}
	if realBase, err := filepath.EvalSymlinks(allowedBase); err == nil {
		if !strings.HasPrefix(realDir, realBase+sep) {
			return "", false
		}
	}
	return realDir, true
}

// ResolveDocRoot resolves and verifies the canonical on-disk directory for docID.
func (s *Store) ResolveDocRoot(docID string) (string, bool) {
	if !IsValidID(docID) {
		return "", false
	}
	idx := s.readIndex()
	rec, ok := idx.Docs[docID]
	if !ok {
		return "", false
	}
	return s.verifyDocDir(rec)
}

func (s *Store) loadManifest(docDir string) (StudioDocument, error) {
	raw, err := os.ReadFile(filepath.Join(docDir, "manifest.json"))
	if err != nil {
		return StudioDocument{}, ErrNotFound
	}
	var doc StudioDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return StudioDocument{}, err
	}
	if doc.Items == nil {
		doc.Items = map[string]StudioItem{}
	}
	if doc.Pages == nil {
		doc.Pages = []StudioPage{}
	}
	if doc.Edges == nil {
		doc.Edges = []StudioEdge{}
	}
	if doc.Annotations == nil {
		doc.Annotations = []StudioAnnotation{}
	}
	return doc, nil
}

func (s *Store) saveManifest(docDir string, doc StudioDocument) error {
	return writeJSONAtomic(filepath.Join(docDir, "manifest.json"), doc)
}

func extForContentType(contentType string) string {
	switch strings.ToLower(strings.TrimSpace(contentType)) {
	case "html":
		return ".html"
	case "svg":
		return ".svg"
	case "markdown", "md":
		return ".md"
	case "image":
		return ".txt"
	case "slide-json", "custom-json", "json":
		return ".json"
	default:
		return ".txt"
	}
}

func normalizeSafeRel(raw string) (string, error) {
	clean := strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/")
	if clean == "" || strings.HasPrefix(clean, "/") || strings.ContainsRune(clean, '\x00') {
		return "", fmt.Errorf("%w: invalid relative path", ErrEscape)
	}
	cleaned := path.Clean(clean)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("%w: path traversal rejected", ErrEscape)
	}
	return cleaned, nil
}

func resolveInsideDocDir(docDir, rel string) (string, error) {
	clean, err := normalizeSafeRel(rel)
	if err != nil {
		return "", err
	}
	absBase, err := filepath.Abs(docDir)
	if err != nil {
		return "", err
	}
	target := filepath.Join(absBase, filepath.FromSlash(clean))
	if !strings.HasPrefix(target, absBase+string(filepath.Separator)) {
		return "", ErrEscape
	}
	if _, err := os.Stat(target); err == nil {
		realBase, err1 := filepath.EvalSymlinks(absBase)
		realTarget, err2 := filepath.EvalSymlinks(target)
		if err1 != nil || err2 != nil || !strings.HasPrefix(realTarget, realBase+string(filepath.Separator)) {
			return "", ErrEscape
		}
		return realTarget, nil
	}
	return target, nil
}

func (s *Store) writeItemPayload(docDir, itemID, contentType, payload string) (string, error) {
	if len(payload) > maxPayloadBytes {
		return "", fmt.Errorf("%w: payload exceeds %d bytes", ErrBadInput, maxPayloadBytes)
	}
	contentHash := hashContent(payload)
	if len(contentHash) > 32 {
		contentHash = contentHash[:32]
	}
	rel := "items/" + strings.ToLower(itemID) + "." + contentHash + extForContentType(contentType)
	target, err := resolveInsideDocDir(docDir, rel)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(target); err == nil && !st.IsDir() {
		return rel, nil
	}
	if err := writeBytesAtomic(target, []byte(payload)); err != nil {
		return "", err
	}
	return rel, nil
}

func (s *Store) readItemPayload(docDir, payloadRef string) string {
	if payloadRef == "" {
		return ""
	}
	target, err := resolveInsideDocDir(docDir, payloadRef)
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(target)
	if err != nil || !utf8.Valid(b) {
		return ""
	}
	return string(b)
}

func (s *Store) saveRevision(docDir string, rev StudioRevision) error {
	rel := fmt.Sprintf("revisions/%06d.json", rev.Revision)
	target, err := resolveInsideDocDir(docDir, rel)
	if err != nil {
		return err
	}
	return writeJSONAtomic(target, rev)
}

func (s *Store) loadRevisions(docDir string, headRevision int) []StudioRevision {
	revDir := filepath.Join(docDir, "revisions")
	entries, err := os.ReadDir(revDir)
	if err != nil {
		return []StudioRevision{}
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	out := make([]StudioRevision, 0, len(names))
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(revDir, name))
		if err != nil {
			continue
		}
		var rev StudioRevision
		if json.Unmarshal(raw, &rev) == nil && rev.Revision <= headRevision {
			out = append(out, rev)
		}
	}
	return out
}

const maxRetainedRevisions = 20

// Keep the newest revisions plus recent content snapshots (comments do not evict them). Remove
// item payloads no longer referenced by either the head document or retained revisions.
func (s *Store) pruneRevisionsAndPayloads(docDir string, head StudioDocument, keep int) {
	if keep <= 0 {
		keep = maxRetainedRevisions
	}
	revDir := filepath.Join(docDir, "revisions")
	if entries, err := os.ReadDir(revDir); err == nil {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		if len(names) > keep {
			protected := make(map[string]bool)
			for _, r := range s.loadRevisions(docDir, head.HeadRevision) {
				if r.ContentVersion > 0 && r.ContentVersion > head.ContentVersion-keep {
					protected[fmt.Sprintf("%06d.json", r.Revision)] = true
				}
			}
			for _, old := range names[:len(names)-keep] {
				if !protected[old] {
					_ = os.Remove(filepath.Join(revDir, old))
				}
			}
		}
	}

	referenced := make(map[string]bool, len(head.Items))
	for _, it := range head.Items {
		if it.PayloadRef != "" {
			referenced[filepath.ToSlash(it.PayloadRef)] = true
		}
	}
	for _, rev := range s.loadRevisions(docDir, head.HeadRevision) {
		for _, it := range rev.ItemSnapshots {
			if it.PayloadRef != "" {
				referenced[filepath.ToSlash(it.PayloadRef)] = true
			}
		}
	}
	itemsDir := filepath.Join(docDir, "items")
	if entries, err := os.ReadDir(itemsDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			rel := "items/" + e.Name()
			if !referenced[rel] {
				_ = os.Remove(filepath.Join(itemsDir, e.Name()))
			}
		}
	}
}

func writeJSONAtomic(filePath string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeBytesAtomic(filePath, b)
}

func writeBytesAtomic(filePath string, data []byte) error {
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, filePath); err != nil {
		return err
	}
	cleanup = false
	return nil
}
