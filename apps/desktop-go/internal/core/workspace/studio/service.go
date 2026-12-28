package studio

import (
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

type Options struct {
	LibraryState       func() (enabled, automatic bool)
	SessionProject     func(string) (string, bool)
	UserData           string
	ResolveProjectRoot func(projectID string) string
	OnDocChanged       func(DocChangedEvent)
	OnSummaryChanged   func(StudioSummary)
	OnHandoff          func(HandoffEvent)
	Now                func() time.Time
}

type ListFilter struct {
	IncludeReferences bool   `json:"includeReferences,omitempty"`
	ProjectID         string `json:"projectId,omitempty"`
	SessionID         string `json:"sessionId,omitempty"`
	StudioType        string `json:"studioType,omitempty"`
}

type CreateDocInput struct {
	StudioType  string       `json:"studioType"`
	Title       string       `json:"title"`
	ProjectID   string       `json:"projectId,omitempty"`
	SessionID   string       `json:"sessionId,omitempty"`
	ThemePreset string       `json:"themePreset,omitempty"`
	Pages       []StudioPage `json:"pages,omitempty"`
}

type UpsertItemSpec struct {
	ID           string            `json:"id,omitempty"`
	PageID       string            `json:"pageId,omitempty"`
	Title        string            `json:"title"`
	Group        string            `json:"group,omitempty"`
	Variant      string            `json:"variant,omitempty"`
	Layout       *StudioLayout     `json:"layout,omitempty"`
	ContentType  string            `json:"contentType"`
	Payload      string            `json:"payload"`
	ThumbnailRef string            `json:"thumbnailRef,omitempty"`
	Provenance   *StudioProvenance `json:"provenance,omitempty"`
	Meta         map[string]any    `json:"meta,omitempty"`
	MarkBaseline bool              `json:"markBaseline,omitempty"`
}

type UpsertItemsInput struct {
	DocID            string           `json:"docId"`
	ExpectedRevision int              `json:"expectedRevision,omitempty"`
	Author           string           `json:"author,omitempty"`
	Summary          string           `json:"summary,omitempty"`
	Items            []UpsertItemSpec `json:"items"`
}

type PatchItemSpec struct {
	ID      string         `json:"id"`
	PageID  *string        `json:"pageId,omitempty"`
	Title   *string        `json:"title,omitempty"`
	Group   *string        `json:"group,omitempty"`
	Variant *string        `json:"variant,omitempty"`
	Layout  *StudioLayout  `json:"layout,omitempty"`
	Meta    map[string]any `json:"meta,omitempty"`
}

type PatchItemsInput struct {
	DocID            string          `json:"docId"`
	ExpectedRevision int             `json:"expectedRevision,omitempty"`
	Author           string          `json:"author,omitempty"`
	Summary          string          `json:"summary,omitempty"`
	Patches          []PatchItemSpec `json:"patches,omitempty"`
	DeleteItemIDs    []string        `json:"deleteItemIds,omitempty"`
}

type ArrangeLayoutInput struct {
	ExpectedRevision int     `json:"expectedRevision,omitempty"`
	DocID            string  `json:"docId"`
	PageID           string  `json:"pageId,omitempty"`
	Mode             string  `json:"mode"` // grid | row | matrix
	Columns          int     `json:"columns,omitempty"`
	GapX             float64 `json:"gapX,omitempty"`
	GapY             float64 `json:"gapY,omitempty"`
}

type AddCommentInput struct {
	DocID  string                  `json:"docId"`
	ItemID string                  `json:"itemId"`
	Author string                  `json:"author,omitempty"`
	Anchor *StudioAnnotationAnchor `json:"anchor,omitempty"`
	Body   string                  `json:"body"`
}

type HandoffInput struct {
	SourceDocID      string   `json:"sourceDocId"`
	TargetStudioType string   `json:"targetStudioType"`
	TargetDocID      string   `json:"targetDocId,omitempty"`
	TargetTitle      string   `json:"targetTitle,omitempty"`
	ProjectID        string   `json:"projectId,omitempty"`
	SessionID        string   `json:"sessionId,omitempty"`
	ItemIDs          []string `json:"itemIds"`
}

// Service manages Studio documents, revisions, comments, layout operations,
// dual-track persistence, and live change notifications.
type Service struct {
	mu            sync.RWMutex
	store         *Store
	opts          Options
	cacheLoaded   bool
	idxCache      indexFile
	entries       map[string]StudioDocIndexEntry
	docDirs         map[string]string
	pluginStudios   []pluginport.PluginStudioAsset
	pluginTemplates []StudioTemplate
}

func New(opts Options) *Service {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Service{
		store:   newStore(opts.UserData, opts.ResolveProjectRoot),
		opts:    opts,
		entries: make(map[string]StudioDocIndexEntry),
		docDirs: make(map[string]string),
	}
}

// SetPluginStudios records enabled plugin Studio surfaces (A1).
func (s *Service) SetPluginStudios(assets []pluginport.PluginStudioAsset) {
	s.mu.Lock()
	s.pluginStudios = append([]pluginport.PluginStudioAsset(nil), assets...)
	s.mu.Unlock()
}

// ListPluginStudios returns a snapshot of enabled plugin Studio surfaces.
func (s *Service) ListPluginStudios() []pluginport.PluginStudioAsset {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]pluginport.PluginStudioAsset(nil), s.pluginStudios...)
}

// UserData returns the configured userData root directory.
func (s *Service) UserData() string {
	if s == nil {
		return ""
	}
	return s.opts.UserData
}

// SetProjectRootResolver binds or updates the project root resolver after wireProjects completes.
func (s *Service) SetProjectRootResolver(fn func(projectID string) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.opts.ResolveProjectRoot = fn
	s.store.resolveProjectRoot = fn
	s.cacheLoaded = false
}

func (s *Service) nowMs() int64 {
	return s.opts.Now().UnixMilli()
}

func buildDocIndexEntry(dir string, doc StudioDocument) StudioDocIndexEntry {
	changed, openComments := docStats(doc)
	return StudioDocIndexEntry{
		ArtifactMeta: doc.ArtifactMeta,
		ID:           doc.ID,
		StudioType:   doc.StudioType,
		Title:        doc.Title,
		ProjectID:    doc.ProjectID,
		SessionID:    doc.SessionID,
		StorageDir:   dir,
		PageCount:    len(doc.Pages),
		ItemCount:    len(doc.Items),
		ChangedCount: changed,
		OpenComments: openComments,
		HeadRevision: doc.HeadRevision,
		UpdatedAt:    doc.UpdatedAt,
	}
}

func (s *Service) ensureCacheLocked() {
	if s.cacheLoaded {
		return
	}
	idx := s.store.readIndex()
	entries := make(map[string]StudioDocIndexEntry, len(idx.Docs))
	dirs := make(map[string]string, len(idx.Docs))
	for id, rec := range idx.Docs {
		dir, ok := s.store.verifyDocDir(rec)
		if !ok {
			continue
		}
		doc, err := s.store.loadManifest(dir)
		if err != nil {
			continue
		}
		entries[id] = buildDocIndexEntry(dir, doc)
		dirs[id] = dir
	}
	s.idxCache = idx
	s.entries = entries
	s.docDirs = dirs
	s.cacheLoaded = true
}

func (s *Service) ensureLoaded() {
	s.mu.RLock()
	loaded := s.cacheLoaded
	s.mu.RUnlock()
	if loaded {
		return
	}
	s.mu.Lock()
	s.ensureCacheLocked()
	s.mu.Unlock()
}

func (s *Service) upsertCacheLocked(dir string, doc StudioDocument) {
	s.ensureCacheLocked()
	if s.idxCache.Docs == nil {
		s.idxCache.Docs = make(map[string]indexRecord)
	}
	s.idxCache.Docs[doc.ID] = indexRecord{
		DocID:      doc.ID,
		StudioType: doc.StudioType,
		Title:      doc.Title,
		ProjectID:  doc.ProjectID,
		SessionID:  doc.SessionID,
		StorageDir: dir,
		UpdatedAt:  doc.UpdatedAt,
	}
	s.entries[doc.ID] = buildDocIndexEntry(dir, doc)
	s.docDirs[doc.ID] = dir
}

func (s *Service) deleteCacheLocked(docID string) {
	s.ensureCacheLocked()
	delete(s.idxCache.Docs, docID)
	delete(s.entries, docID)
	delete(s.docDirs, docID)
}

func (s *Service) ResolveDocRoot(docID string) (string, bool) {
	if !IsValidID(docID) {
		return "", false
	}
	s.ensureLoaded()
	s.mu.RLock()
	defer s.mu.RUnlock()
	dir, ok := s.docDirs[docID]
	return dir, ok
}

func (s *Service) loadDocLocked(docID string) (string, StudioDocument, error) {
	if !IsValidID(docID) {
		return "", StudioDocument{}, ErrBadInput
	}
	s.ensureCacheLocked()
	dir, ok := s.docDirs[docID]
	if !ok {
		return "", StudioDocument{}, ErrNotFound
	}
	doc, err := s.store.loadManifest(dir)
	if err != nil {
		return "", StudioDocument{}, err
	}
	return dir, doc, nil
}

// loadDocReadOnlyLocked loads a document under an existing s.mu.RLock() after ensureLoaded().
func (s *Service) loadDocReadOnlyLocked(docID string) (string, StudioDocument, error) {
	if !IsValidID(docID) {
		return "", StudioDocument{}, ErrBadInput
	}
	dir, ok := s.docDirs[docID]
	if !ok {
		return "", StudioDocument{}, ErrNotFound
	}
	doc, err := s.store.loadManifest(dir)
	if err != nil {
		return "", StudioDocument{}, err
	}
	return dir, doc, nil
}

// AuthorizeDocScope verifies the document exists and is permitted for the given project/session scope.
func (s *Service) AuthorizeDocScope(docID, projectID, sessionID string) (StudioDocument, error) {
	s.ensureLoaded()
	s.mu.RLock()
	_, doc, err := s.loadDocReadOnlyLocked(docID)
	s.mu.RUnlock()
	if err != nil {
		return StudioDocument{}, err
	}
	if doc.ProjectID != strings.TrimSpace(projectID) || !sameSession(sessionID, doc.SessionID) {
		return StudioDocument{}, ErrEscape
	}
	return doc, nil
}

func (s *Service) emitDocAndSummary(ev DocChangedEvent, summary StudioSummary) {
	if s.opts.OnDocChanged != nil {
		s.opts.OnDocChanged(ev)
	}
	if s.opts.OnSummaryChanged != nil {
		s.opts.OnSummaryChanged(summary)
	}
}

func (s *Service) ListDocs(filter ListFilter) []StudioDocIndexEntry {
	s.ensureLoaded()
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]StudioDocIndexEntry, 0, len(s.entries))
	for _, entry := range s.entries {
		if filter.ProjectID != "" && entry.ProjectID != filter.ProjectID {
			continue
		}
		if filter.SessionID != "" && !entry.participated(filter.SessionID, filter.IncludeReferences) {
			continue
		}
		if filter.StudioType != "" && entry.StudioType != filter.StudioType {
			continue
		}
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out
}

func (s *Service) CreateDoc(in CreateDocInput) (StudioDocument, error) {
	studioType := strings.TrimSpace(in.StudioType)
	if studioType == "" {
		return StudioDocument{}, ErrBadInput
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "Untitled Studio"
	}
	now := s.nowMs()
	docID := newID("doc")
	pages := in.Pages
	if len(pages) == 0 {
		pages = []StudioPage{{ID: "page_1", Title: "Page 1", Order: 0}}
	}

	s.mu.Lock()
	dir, err := s.store.docDirForNew(docID, strings.TrimSpace(in.ProjectID))
	if err != nil {
		s.mu.Unlock()
		return StudioDocument{}, err
	}
	doc := StudioDocument{
		ID:           docID,
		StudioType:   studioType,
		Title:        title,
		ProjectID:    strings.TrimSpace(in.ProjectID),
		SessionID:    strings.TrimSpace(in.SessionID),
		ThemePreset:  strings.TrimSpace(in.ThemePreset),
		Pages:        pages,
		Items:        map[string]StudioItem{},
		Edges:        []StudioEdge{},
		Annotations:  []StudioAnnotation{},
		HeadRevision: 1,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.store.saveRevision(dir, StudioRevision{
		Revision:        doc.HeadRevision,
		Author:          "user",
		Summary:         "created document",
		Timestamp:       doc.UpdatedAt,
		AffectedItemIDs: []string{},
		ItemSnapshots:   map[string]StudioItem{},
		PagesSnapshot:   append([]StudioPage(nil), doc.Pages...),
		EdgesSnapshot:   []StudioEdge{},
	}); err != nil {
		s.mu.Unlock()
		return StudioDocument{}, err
	}
	s.upsertCacheLocked(dir, doc)
	if err := s.store.writeIndex(s.idxCache); err != nil {
		s.deleteCacheLocked(doc.ID)
		s.mu.Unlock()
		return StudioDocument{}, err
	}
	// Persist the locator before publishing the first manifest. An index entry
	// without a committed manifest is skipped when the cache is loaded.
	if err := s.store.saveManifest(dir, doc); err != nil {
		s.deleteCacheLocked(doc.ID)
		s.mu.Unlock()
		return StudioDocument{}, err
	}
	summary := s.computeSummaryLocked()
	s.mu.Unlock()

	s.emitDocAndSummary(DocChangedEvent{
		DocID:      doc.ID,
		StudioType: doc.StudioType,
		ProjectID:  doc.ProjectID,
		SessionID:  doc.SessionID,
		Revision:   doc.HeadRevision,
		Reason:     "create",
	}, summary)
	return doc, nil
}

func (s *Service) GetDoc(docID string, includePayloads bool) (StudioDocView, error) {
	return s.GetVersion(docID, 0, includePayloads)
}

func (s *Service) GetVersion(docID string, version int, includePayloads bool) (StudioDocView, error) {
	s.ensureLoaded()
	s.mu.RLock()
	defer s.mu.RUnlock()
	dir, doc, err := s.loadDocReadOnlyLocked(docID)
	if err != nil {
		return StudioDocView{}, err
	}
	if version > 0 && version != doc.ContentVersion {
		found := false
		for _, rev := range s.store.loadRevisions(dir, doc.HeadRevision) {
			if rev.ContentVersion != version {
				continue
			}
			doc.ContentVersion, doc.HeadRevision, doc.UpdatedAt = version, rev.Revision, rev.Timestamp
			doc.Items = rev.ItemSnapshots
			if doc.Items == nil {
				doc.Items = map[string]StudioItem{}
			}
			doc.Pages = append([]StudioPage{}, rev.PagesSnapshot...)
			doc.Edges = append([]StudioEdge{}, rev.EdgesSnapshot...)
			doc.Annotations = []StudioAnnotation{}
			found = true
			break
		}
		if !found {
			return StudioDocView{}, ErrNotFound
		}
	}
	view := StudioDocView{Document: doc}
	if includePayloads {
		payloads := make(map[string]string, len(doc.Items))
		for id, item := range doc.Items {
			payloads[id] = s.store.readItemPayload(dir, item.PayloadRef)
		}
		view.Payloads = payloads
	}
	return view, nil
}

func (s *Service) DeleteDoc(docID string) error {
	s.mu.Lock()
	dir, _, err := s.loadDocLocked(docID)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		s.mu.Unlock()
		return err
	}
	s.deleteCacheLocked(docID)
	if err := s.store.writeIndex(s.idxCache); err != nil {
		s.cacheLoaded = false
		s.mu.Unlock()
		return err
	}
	summary := s.computeSummaryLocked()
	s.mu.Unlock()

	if s.opts.OnSummaryChanged != nil {
		s.opts.OnSummaryChanged(summary)
	}
	return nil
}

func (s *Service) GetOutline(docID string) (OutlineView, error) {
	s.ensureLoaded()
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, doc, err := s.loadDocReadOnlyLocked(docID)
	if err != nil {
		return OutlineView{}, err
	}
	openByItem := map[string]int{}
	totalOpen := 0
	for _, a := range doc.Annotations {
		if a.Status == "open" {
			openByItem[a.ItemID]++
			totalOpen++
		}
	}
	pagesCopy := append([]StudioPage(nil), doc.Pages...)
	sort.Slice(pagesCopy, func(i, j int) bool { return pagesCopy[i].Order < pagesCopy[j].Order })

	byPage := map[string][]OutlineItemEntry{}
	changedCount := 0
	for _, item := range doc.Items {
		if item.Changed {
			changedCount++
		}
		byPage[item.PageID] = append(byPage[item.PageID], OutlineItemEntry{
			ID:           item.ID,
			PageID:       item.PageID,
			Title:        item.Title,
			Group:        item.Group,
			Variant:      item.Variant,
			Layout:       item.Layout,
			ContentType:  item.ContentType,
			Changed:      item.Changed,
			OpenComments: openByItem[item.ID],
			ThumbnailRef: item.ThumbnailRef,
		})
	}
	pages := make([]OutlinePageEntry, 0, len(pagesCopy))
	for _, p := range pagesCopy {
		items := byPage[p.ID]
		if items == nil {
			items = []OutlineItemEntry{}
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].Layout.Order != items[j].Layout.Order {
				return items[i].Layout.Order < items[j].Layout.Order
			}
			return items[i].ID < items[j].ID
		})
		pages = append(pages, OutlinePageEntry{ID: p.ID, Title: p.Title, Order: p.Order, Items: items})
	}
	return OutlineView{
		DocID:        doc.ID,
		StudioType:   doc.StudioType,
		Title:        doc.Title,
		HeadRevision: doc.HeadRevision,
		TotalItems:   len(doc.Items),
		ChangedCount: changedCount,
		OpenComments: totalOpen,
		Pages:        pages,
	}, nil
}

func (s *Service) GetItems(docID string, itemIDs []string) ([]ItemWithPayload, error) {
	s.ensureLoaded()
	s.mu.RLock()
	defer s.mu.RUnlock()
	dir, doc, err := s.loadDocReadOnlyLocked(docID)
	if err != nil {
		return nil, err
	}
	if len(itemIDs) == 0 {
		itemIDs = make([]string, 0, len(doc.Items))
		for id := range doc.Items {
			itemIDs = append(itemIDs, id)
		}
		sort.Strings(itemIDs)
	}
	annByItem := map[string][]StudioAnnotation{}
	for _, a := range doc.Annotations {
		annByItem[a.ItemID] = append(annByItem[a.ItemID], a)
	}
	out := make([]ItemWithPayload, 0, len(itemIDs))
	for _, id := range itemIDs {
		item, ok := doc.Items[id]
		if !ok {
			continue
		}
		anns := annByItem[id]
		if anns == nil {
			anns = []StudioAnnotation{}
		}
		out = append(out, ItemWithPayload{
			Item:        item,
			Payload:     s.store.readItemPayload(dir, item.PayloadRef),
			Annotations: anns,
		})
	}
	return out, nil
}
