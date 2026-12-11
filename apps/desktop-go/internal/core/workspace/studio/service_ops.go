package studio

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func (s *Service) commitDocLocked(dir string, doc *StudioDocument, reason, author, summary string, affected []string) (StudioSummary, error) {
	doc.HeadRevision++
	doc.UpdatedAt = s.nowMs()
	if err := s.store.saveManifest(dir, *doc); err != nil {
		return StudioSummary{}, err
	}
	snaps := make(map[string]StudioItem, len(doc.Items))
	for id, it := range doc.Items {
		snaps[id] = it
	}
	if affected == nil {
		affected = []string{}
	}
	if err := s.store.saveRevision(dir, StudioRevision{
		Revision:        doc.HeadRevision,
		Author:          author,
		Summary:         summary,
		Timestamp:       doc.UpdatedAt,
		AffectedItemIDs: affected,
		ItemSnapshots:   snaps,
		PagesSnapshot:   append([]StudioPage(nil), doc.Pages...),
		EdgesSnapshot:   append([]StudioEdge(nil), doc.Edges...),
	}); err != nil {
		return StudioSummary{}, err
	}
	s.upsertCacheLocked(dir, *doc)
	if err := s.store.writeIndex(s.idxCache); err != nil {
		return StudioSummary{}, err
	}
	s.store.pruneRevisionsAndPayloads(dir, *doc, maxRetainedRevisions)
	return s.computeSummaryLocked(), nil
}

func (s *Service) UpsertItems(in UpsertItemsInput) (StudioDocument, []string, error) {
	if len(in.Items) == 0 {
		return StudioDocument{}, nil, ErrBadInput
	}
	author := strings.TrimSpace(in.Author)
	if author == "" {
		author = "agent"
	}

	s.mu.Lock()
	dir, doc, err := s.loadDocLocked(in.DocID)
	if err != nil {
		s.mu.Unlock()
		return StudioDocument{}, nil, err
	}
	if in.ExpectedRevision > 0 && in.ExpectedRevision != doc.HeadRevision {
		s.mu.Unlock()
		return StudioDocument{}, nil, ErrConflict
	}

	pageSet := map[string]bool{}
	for _, p := range doc.Pages {
		pageSet[p.ID] = true
	}
	defaultPageID := "page_1"
	if len(doc.Pages) > 0 {
		defaultPageID = doc.Pages[0].ID
	} else {
		doc.Pages = append(doc.Pages, StudioPage{ID: defaultPageID, Title: "Page 1", Order: 0})
		pageSet[defaultPageID] = true
	}

	now := s.nowMs()
	lowerExisting := make(map[string]string, len(doc.Items)+len(in.Items))
	for existingID := range doc.Items {
		lowerExisting[strings.ToLower(existingID)] = existingID
	}
	resolvedIDs := make([]string, len(in.Items))
	batchSeenLower := make(map[string]string, len(in.Items))
	for idx, spec := range in.Items {
		itemID := strings.TrimSpace(spec.ID)
		if itemID == "" {
			itemID = newID("itm")
		} else if !IsValidID(itemID) {
			s.mu.Unlock()
			return StudioDocument{}, nil, fmt.Errorf("%w: invalid item id", ErrBadInput)
		}
		if len(spec.Payload) > maxPayloadBytes {
			s.mu.Unlock()
			return StudioDocument{}, nil, fmt.Errorf("%w: payload exceeds %d bytes", ErrBadInput, maxPayloadBytes)
		}
		lower := strings.ToLower(itemID)
		if orig, conflict := lowerExisting[lower]; conflict && orig != itemID {
			s.mu.Unlock()
			return StudioDocument{}, nil, fmt.Errorf("%w: item id %q case-conflicts with %q", ErrBadInput, itemID, orig)
		}
		if prevBatch, dup := batchSeenLower[lower]; dup {
			s.mu.Unlock()
			return StudioDocument{}, nil, fmt.Errorf("%w: duplicate item id %q (%q)", ErrBadInput, itemID, prevBatch)
		}
		batchSeenLower[lower] = itemID
		resolvedIDs[idx] = itemID
	}

	updated := make([]string, 0, len(in.Items))
	for idx, spec := range in.Items {
		itemID := resolvedIDs[idx]
		pageID := strings.TrimSpace(spec.PageID)
		if pageID == "" {
			pageID = defaultPageID
		}
		if !pageSet[pageID] {
			doc.Pages = append(doc.Pages, StudioPage{ID: pageID, Title: pageID, Order: len(doc.Pages)})
			pageSet[pageID] = true
		}
		ct := strings.TrimSpace(spec.ContentType)
		if ct == "" {
			ct = "html"
		}
		payloadRef, err := s.store.writeItemPayload(dir, itemID, ct, spec.Payload)
		if err != nil {
			s.mu.Unlock()
			return StudioDocument{}, nil, err
		}
		curHash := hashContent(spec.Payload)
		prev, existed := doc.Items[itemID]
		baseHash := prev.BaselineHash
		if !existed {
			if spec.MarkBaseline || author == "user" {
				baseHash = curHash
			}
		} else if spec.MarkBaseline {
			baseHash = curHash
		}
		layout := prev.Layout
		if spec.Layout != nil {
			layout = *spec.Layout
		} else if !existed {
			col := idx % 4
			row := idx / 4
			layout = StudioLayout{
				X:      float64(col) * 420,
				Y:      float64(row) * 760,
				W:      375,
				H:      700,
				Order:  len(doc.Items),
				ZIndex: len(doc.Items) + 1,
			}
		}
		title := strings.TrimSpace(spec.Title)
		if title == "" {
			title = prev.Title
		}
		if title == "" {
			title = itemID
		}
		prov := spec.Provenance
		if prov == nil {
			prov = prev.Provenance
		}
		thumb := spec.ThumbnailRef
		if thumb == "" {
			thumb = prev.ThumbnailRef
		}
		meta := spec.Meta
		if meta == nil {
			meta = prev.Meta
		}
		doc.Items[itemID] = StudioItem{
			ID:           itemID,
			PageID:       pageID,
			Title:        title,
			Group:        strings.TrimSpace(spec.Group),
			Variant:      strings.TrimSpace(spec.Variant),
			Layout:       layout,
			ContentType:  ct,
			PayloadRef:   payloadRef,
			ThumbnailRef: thumb,
			CurrentHash:  curHash,
			BaselineHash: baseHash,
			Changed:      curHash != baseHash,
			Provenance:   prov,
			Meta:         meta,
			UpdatedAt:    now,
		}
		updated = append(updated, itemID)
	}
	sumText := strings.TrimSpace(in.Summary)
	if sumText == "" {
		sumText = fmt.Sprintf("upserted %d items", len(updated))
	}
	summary, err := s.commitDocLocked(dir, &doc, "upsert", author, sumText, updated)
	s.mu.Unlock()
	if err != nil {
		return StudioDocument{}, nil, err
	}
	s.emitDocAndSummary(DocChangedEvent{
		DocID:          doc.ID,
		StudioType:     doc.StudioType,
		ProjectID:      doc.ProjectID,
		SessionID:      doc.SessionID,
		Revision:       doc.HeadRevision,
		Reason:         "upsert",
		UpdatedItemIDs: updated,
	}, summary)
	return doc, updated, nil
}

func (s *Service) PatchItems(in PatchItemsInput) (StudioDocument, error) {
	if len(in.Patches) == 0 && len(in.DeleteItemIDs) == 0 {
		return StudioDocument{}, ErrBadInput
	}
	author := strings.TrimSpace(in.Author)
	if author == "" {
		author = "user"
	}
	s.mu.Lock()
	dir, doc, err := s.loadDocLocked(in.DocID)
	if err != nil {
		s.mu.Unlock()
		return StudioDocument{}, err
	}
	if in.ExpectedRevision > 0 && in.ExpectedRevision != doc.HeadRevision {
		s.mu.Unlock()
		return StudioDocument{}, ErrConflict
	}
	now := s.nowMs()
	affected := make([]string, 0, len(in.Patches)+len(in.DeleteItemIDs))
	for _, p := range in.Patches {
		it, ok := doc.Items[p.ID]
		if !ok {
			continue
		}
		if p.PageID != nil && *p.PageID != "" {
			it.PageID = *p.PageID
		}
		if p.Title != nil {
			it.Title = *p.Title
		}
		if p.Group != nil {
			it.Group = *p.Group
		}
		if p.Variant != nil {
			it.Variant = *p.Variant
		}
		if p.Layout != nil {
			it.Layout = *p.Layout
		}
		if p.Meta != nil {
			if it.Meta == nil {
				it.Meta = map[string]any{}
			}
			for k, v := range p.Meta {
				it.Meta[k] = v
			}
		}
		it.UpdatedAt = now
		doc.Items[p.ID] = it
		affected = append(affected, p.ID)
	}
	for _, delID := range in.DeleteItemIDs {
		if _, ok := doc.Items[delID]; ok {
			delete(doc.Items, delID)
			affected = append(affected, delID)
		}
	}
	summary, err := s.commitDocLocked(dir, &doc, "patch", author, strings.TrimSpace(in.Summary), affected)
	s.mu.Unlock()
	if err != nil {
		return StudioDocument{}, err
	}
	s.emitDocAndSummary(DocChangedEvent{
		DocID:          doc.ID,
		StudioType:     doc.StudioType,
		ProjectID:      doc.ProjectID,
		SessionID:      doc.SessionID,
		Revision:       doc.HeadRevision,
		Reason:         "patch",
		UpdatedItemIDs: affected,
	}, summary)
	return doc, nil
}

func (s *Service) UpdatePages(docID string, expectedRev int, pages []StudioPage) (StudioDocument, error) {
	s.mu.Lock()
	dir, doc, err := s.loadDocLocked(docID)
	if err != nil {
		s.mu.Unlock()
		return StudioDocument{}, err
	}
	if expectedRev > 0 && expectedRev != doc.HeadRevision {
		s.mu.Unlock()
		return StudioDocument{}, ErrConflict
	}
	doc.Pages = pages
	summary, err := s.commitDocLocked(dir, &doc, "pages", "user", "updated pages", nil)
	s.mu.Unlock()
	if err != nil {
		return StudioDocument{}, err
	}
	s.emitDocAndSummary(DocChangedEvent{
		DocID: doc.ID, StudioType: doc.StudioType, ProjectID: doc.ProjectID, SessionID: doc.SessionID,
		Revision: doc.HeadRevision, Reason: "pages",
	}, summary)
	return doc, nil
}

func (s *Service) UpsertEdges(docID string, expectedRev int, edges []StudioEdge, replace bool) (StudioDocument, error) {
	s.mu.Lock()
	dir, doc, err := s.loadDocLocked(docID)
	if err != nil {
		s.mu.Unlock()
		return StudioDocument{}, err
	}
	if expectedRev > 0 && expectedRev != doc.HeadRevision {
		s.mu.Unlock()
		return StudioDocument{}, ErrConflict
	}
	if replace {
		doc.Edges = edges
	} else {
		byID := map[string]int{}
		for i, e := range doc.Edges {
			byID[e.ID] = i
		}
		for _, e := range edges {
			if e.ID == "" {
				e.ID = newID("edge")
			}
			if idx, ok := byID[e.ID]; ok {
				doc.Edges[idx] = e
			} else {
				byID[e.ID] = len(doc.Edges)
				doc.Edges = append(doc.Edges, e)
			}
		}
	}
	summary, err := s.commitDocLocked(dir, &doc, "edges", "agent", "updated edges", nil)
	s.mu.Unlock()
	if err != nil {
		return StudioDocument{}, err
	}
	s.emitDocAndSummary(DocChangedEvent{
		DocID: doc.ID, StudioType: doc.StudioType, ProjectID: doc.ProjectID, SessionID: doc.SessionID,
		Revision: doc.HeadRevision, Reason: "edges",
	}, summary)
	return doc, nil
}

func (s *Service) ArrangeLayout(in ArrangeLayoutInput) (StudioDocument, error) {
	gapX := in.GapX
	if gapX <= 0 {
		gapX = 48
	}
	gapY := in.GapY
	if gapY <= 0 {
		gapY = 64
	}
	cols := in.Columns
	if cols <= 0 {
		cols = 4
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = "grid"
	}

	s.mu.Lock()
	dir, doc, err := s.loadDocLocked(in.DocID)
	if err != nil {
		s.mu.Unlock()
		return StudioDocument{}, err
	}
	var ids []string
	for id, it := range doc.Items {
		if in.PageID != "" && it.PageID != in.PageID {
			continue
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := doc.Items[ids[i]], doc.Items[ids[j]]
		if a.Layout.Order != b.Layout.Order {
			return a.Layout.Order < b.Layout.Order
		}
		return a.ID < b.ID
	})

	affected := make([]string, 0, len(ids))
	switch mode {
	case "row":
		x := 0.0
		for _, id := range ids {
			it := doc.Items[id]
			w := it.Layout.W
			if w <= 0 {
				w = 375
			}
			it.Layout.X = x
			it.Layout.Y = 0
			doc.Items[id] = it
			x += w + gapX
			affected = append(affected, id)
		}
	case "matrix":
		groupOrder := []string{}
		groupSeen := map[string]bool{}
		byGroup := map[string][]string{}
		for _, id := range ids {
			g := doc.Items[id].Group
			if !groupSeen[g] {
				groupSeen[g] = true
				groupOrder = append(groupOrder, g)
			}
			byGroup[g] = append(byGroup[g], id)
		}
		y := 0.0
		for _, g := range groupOrder {
			x := 0.0
			rowMaxH := 0.0
			for _, id := range byGroup[g] {
				it := doc.Items[id]
				w, h := it.Layout.W, it.Layout.H
				if w <= 0 {
					w = 375
				}
				if h <= 0 {
					h = 700
				}
				it.Layout.X = x
				it.Layout.Y = y
				doc.Items[id] = it
				x += w + gapX
				if h > rowMaxH {
					rowMaxH = h
				}
				affected = append(affected, id)
			}
			y += rowMaxH + gapY
		}
	default:
		col := 0
		x := 0.0
		y := 0.0
		rowMaxH := 0.0
		for _, id := range ids {
			it := doc.Items[id]
			w, h := it.Layout.W, it.Layout.H
			if w <= 0 {
				w = 375
			}
			if h <= 0 {
				h = 700
			}
			it.Layout.X = x
			it.Layout.Y = y
			doc.Items[id] = it
			if h > rowMaxH {
				rowMaxH = h
			}
			col++
			if col >= cols {
				col = 0
				x = 0
				y += rowMaxH + gapY
				rowMaxH = 0
			} else {
				x += w + gapX
			}
			affected = append(affected, id)
		}
	}

	summary, err := s.commitDocLocked(dir, &doc, "layout", "agent", "arranged layout ("+mode+")", affected)
	s.mu.Unlock()
	if err != nil {
		return StudioDocument{}, err
	}
	s.emitDocAndSummary(DocChangedEvent{
		DocID: doc.ID, StudioType: doc.StudioType, ProjectID: doc.ProjectID, SessionID: doc.SessionID,
		Revision: doc.HeadRevision, Reason: "layout", UpdatedItemIDs: affected,
	}, summary)
	return doc, nil
}

func (s *Service) WriteAsset(docID, relPath string, data []byte) (string, error) {
	if len(data) > maxAssetBytes {
		return "", fmt.Errorf("%w: asset exceeds %d bytes", ErrBadInput, maxAssetBytes)
	}
	s.ensureLoaded()
	s.mu.RLock()
	dir, _, err := s.loadDocReadOnlyLocked(docID)
	s.mu.RUnlock()
	if err != nil {
		return "", err
	}
	clean, err := normalizeSafeRel(relPath)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(clean, "assets/") {
		clean = "assets/" + clean
	}
	target, err := resolveInsideDocDir(dir, clean)
	if err != nil {
		return "", err
	}
	if err := writeBytesAtomic(target, data); err != nil {
		return "", err
	}
	return "studio-asset://" + docID + "/" + clean, nil
}

func (s *Service) ReadAssetURL(docID, relPath string) (string, error) {
	s.ensureLoaded()
	s.mu.RLock()
	dir, _, err := s.loadDocReadOnlyLocked(docID)
	s.mu.RUnlock()
	if err != nil {
		return "", err
	}
	clean, err := normalizeSafeRel(relPath)
	if err != nil {
		return "", err
	}
	target, err := resolveInsideDocDir(dir, clean)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(target); err != nil || st.IsDir() {
		return "", ErrNotFound
	}
	return "studio-asset://" + docID + "/" + filepath.ToSlash(clean), nil
}
