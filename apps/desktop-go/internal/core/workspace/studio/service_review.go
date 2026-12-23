package studio

import (
	"fmt"
	"sort"
	"strings"
)

func docStats(doc StudioDocument) (changedCount, openComments int) {
	for _, it := range doc.Items {
		if it.Changed {
			changedCount++
		}
	}
	for _, a := range doc.Annotations {
		if a.Status == "open" {
			openComments++
		}
	}
	return changedCount, openComments
}

func isEmptyShellDoc(entry StudioDocIndexEntry) bool {
	return entry.ItemCount == 0 && entry.ContentVersion == 0 && len(entry.Deliveries) == 0 && entry.OpenComments == 0
}

func (s *Service) computeSummaryLocked() StudioSummary {
	byProj := map[string]StudioBucketSummary{}
	bySess := map[string]StudioBucketSummary{}
	totalDocs := 0

	projLatest := map[string]int64{}
	sessLatest := map[string]int64{}

	for _, entry := range s.entries {
		if isEmptyShellDoc(entry) {
			continue
		}
		totalDocs++
		if entry.ProjectID != "" {
			b := byProj[entry.ProjectID]
			b.DocCount++
			b.ItemCount += entry.ItemCount
			b.ChangedCount += entry.ChangedCount
			b.OpenComments += entry.OpenComments
			if entry.UpdatedAt >= projLatest[entry.ProjectID] {
				projLatest[entry.ProjectID] = entry.UpdatedAt
				b.LatestDocID = entry.ID
				b.LatestStudioType = entry.StudioType
				b.LatestTitle = entry.Title
			}
			byProj[entry.ProjectID] = b
		}
		sessions := map[string]bool{strings.TrimPrefix(entry.SessionID, "nomi:"): true}
		for _, d := range entry.Deliveries {
			if d.Action != "reference" {
				sessions[strings.TrimPrefix(d.SessionID, "nomi:")] = true
			}
		}
		for session := range sessions {
			if session == "" {
				continue
			}
			b := bySess[session]
			b.DocCount++
			b.ItemCount += entry.ItemCount
			b.ChangedCount += entry.ChangedCount
			b.OpenComments += entry.OpenComments
			if entry.UpdatedAt >= sessLatest[session] {
				sessLatest[session] = entry.UpdatedAt
				b.LatestDocID = entry.ID
				b.LatestStudioType = entry.StudioType
				b.LatestTitle = entry.Title
			}
			bySess[session] = b
		}
	}
	return StudioSummary{
		ByProject: byProj,
		BySession: bySess,
		TotalDocs: totalDocs,
	}
}

func (s *Service) Summary() StudioSummary {
	s.ensureLoaded()
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.computeSummaryLocked()
}

func (s *Service) AddComment(in AddCommentInput) (StudioAnnotation, StudioDocument, error) {
	body := strings.TrimSpace(in.Body)
	if body == "" || strings.TrimSpace(in.ItemID) == "" {
		return StudioAnnotation{}, StudioDocument{}, ErrBadInput
	}
	author := strings.TrimSpace(in.Author)
	if author == "" {
		author = "user"
	}

	s.mu.Lock()
	dir, doc, err := s.loadDocLocked(in.DocID)
	if err != nil {
		s.mu.Unlock()
		return StudioAnnotation{}, StudioDocument{}, err
	}
	if _, ok := doc.Items[in.ItemID]; !ok {
		s.mu.Unlock()
		return StudioAnnotation{}, StudioDocument{}, ErrNotFound
	}
	now := s.nowMs()
	ann := StudioAnnotation{
		ID:        newID("ann"),
		ItemID:    in.ItemID,
		Author:    author,
		Anchor:    in.Anchor,
		Body:      body,
		Status:    "open",
		Replies:   []StudioAnnotationReply{},
		CreatedAt: now,
		UpdatedAt: now,
	}
	doc.Annotations = append(doc.Annotations, ann)
	summary, err := s.commitDocLocked(dir, &doc, "comment", author, "added comment", []string{in.ItemID})
	s.mu.Unlock()
	if err != nil {
		return StudioAnnotation{}, StudioDocument{}, err
	}
	s.emitDocAndSummary(DocChangedEvent{
		DocID: doc.ID, StudioType: doc.StudioType, ProjectID: doc.ProjectID, SessionID: doc.SessionID,
		Revision: doc.HeadRevision, Reason: "comment", UpdatedItemIDs: []string{in.ItemID},
	}, summary)
	return ann, doc, nil
}

func (s *Service) ReplyComment(docID, annotationID, author, body string) (StudioAnnotation, StudioDocument, error) {
	body = strings.TrimSpace(body)
	if body == "" || strings.TrimSpace(annotationID) == "" {
		return StudioAnnotation{}, StudioDocument{}, ErrBadInput
	}
	if strings.TrimSpace(author) == "" {
		author = "user"
	}
	s.mu.Lock()
	dir, doc, err := s.loadDocLocked(docID)
	if err != nil {
		s.mu.Unlock()
		return StudioAnnotation{}, StudioDocument{}, err
	}
	now := s.nowMs()
	idxFound := -1
	for i := range doc.Annotations {
		if doc.Annotations[i].ID == annotationID {
			idxFound = i
			break
		}
	}
	if idxFound < 0 {
		s.mu.Unlock()
		return StudioAnnotation{}, StudioDocument{}, ErrNotFound
	}
	doc.Annotations[idxFound].Replies = append(doc.Annotations[idxFound].Replies, StudioAnnotationReply{
		ID:        newID("rep"),
		Author:    author,
		Body:      body,
		CreatedAt: now,
	})
	doc.Annotations[idxFound].UpdatedAt = now
	updatedAnn := doc.Annotations[idxFound]
	summary, err := s.commitDocLocked(dir, &doc, "comment-reply", author, "replied to comment", []string{updatedAnn.ItemID})
	s.mu.Unlock()
	if err != nil {
		return StudioAnnotation{}, StudioDocument{}, err
	}
	s.emitDocAndSummary(DocChangedEvent{
		DocID: doc.ID, StudioType: doc.StudioType, ProjectID: doc.ProjectID, SessionID: doc.SessionID,
		Revision: doc.HeadRevision, Reason: "comment-reply", UpdatedItemIDs: []string{updatedAnn.ItemID},
	}, summary)
	return updatedAnn, doc, nil
}

func (s *Service) ResolveComment(docID, annotationID, status, runID, resSummary string) (StudioAnnotation, StudioDocument, error) {
	st := strings.TrimSpace(status)
	if st == "" {
		st = "resolved"
	}
	if st != "open" && st != "resolved" {
		return StudioAnnotation{}, StudioDocument{}, ErrBadInput
	}
	s.mu.Lock()
	dir, doc, err := s.loadDocLocked(docID)
	if err != nil {
		s.mu.Unlock()
		return StudioAnnotation{}, StudioDocument{}, err
	}
	idxFound := -1
	for i := range doc.Annotations {
		if doc.Annotations[i].ID == annotationID {
			idxFound = i
			break
		}
	}
	if idxFound < 0 {
		s.mu.Unlock()
		return StudioAnnotation{}, StudioDocument{}, ErrNotFound
	}
	doc.Annotations[idxFound].Status = st
	doc.Annotations[idxFound].ResolvedByRunID = strings.TrimSpace(runID)
	doc.Annotations[idxFound].ResolutionSummary = strings.TrimSpace(resSummary)
	doc.Annotations[idxFound].UpdatedAt = s.nowMs()
	updatedAnn := doc.Annotations[idxFound]
	summary, err := s.commitDocLocked(dir, &doc, "comment-resolve", "agent", "resolved comment", []string{updatedAnn.ItemID})
	s.mu.Unlock()
	if err != nil {
		return StudioAnnotation{}, StudioDocument{}, err
	}
	s.emitDocAndSummary(DocChangedEvent{
		DocID: doc.ID, StudioType: doc.StudioType, ProjectID: doc.ProjectID, SessionID: doc.SessionID,
		Revision: doc.HeadRevision, Reason: "comment-resolve", UpdatedItemIDs: []string{updatedAnn.ItemID},
	}, summary)
	return updatedAnn, doc, nil
}

func (s *Service) AcceptRevision(docID string, itemIDs []string) (StudioDocument, error) {
	s.mu.Lock()
	dir, doc, err := s.loadDocLocked(docID)
	if err != nil {
		s.mu.Unlock()
		return StudioDocument{}, err
	}
	targetSet := map[string]bool{}
	for _, id := range itemIDs {
		targetSet[id] = true
	}
	all := len(targetSet) == 0
	affected := make([]string, 0)
	for id, it := range doc.Items {
		if !all && !targetSet[id] {
			continue
		}
		if it.BaselineHash != it.CurrentHash || it.Changed {
			it.BaselineHash = it.CurrentHash
			it.Changed = false
			doc.Items[id] = it
			affected = append(affected, id)
		}
	}
	sort.Strings(affected)
	summary, err := s.commitDocLocked(dir, &doc, "accept", "user", "accepted changes", affected)
	s.mu.Unlock()
	if err != nil {
		return StudioDocument{}, err
	}
	s.emitDocAndSummary(DocChangedEvent{
		DocID: doc.ID, StudioType: doc.StudioType, ProjectID: doc.ProjectID, SessionID: doc.SessionID,
		Revision: doc.HeadRevision, Reason: "accept", UpdatedItemIDs: affected,
	}, summary)
	return doc, nil
}

func (s *Service) ListRevisions(docID string) ([]StudioRevision, error) {
	s.ensureLoaded()
	s.mu.RLock()
	defer s.mu.RUnlock()
	dir, doc, err := s.loadDocReadOnlyLocked(docID)
	if err != nil {
		return nil, err
	}
	return s.store.loadRevisions(dir, doc.HeadRevision), nil
}

func (s *Service) GetRevisionDiff(docID string, revision int) (RevisionDiffView, error) {
	s.ensureLoaded()
	s.mu.RLock()
	defer s.mu.RUnlock()
	dir, doc, err := s.loadDocReadOnlyLocked(docID)
	if err != nil {
		return RevisionDiffView{}, err
	}
	revs := s.store.loadRevisions(dir, doc.HeadRevision)
	var target *StudioRevision
	if revision <= 0 && len(revs) > 0 {
		target = &revs[len(revs)-1]
	} else {
		for i := range revs {
			if revs[i].Revision == revision {
				target = &revs[i]
				break
			}
		}
	}
	diffItems := make([]RevisionDiffItem, 0, len(doc.Items))
	for _, it := range doc.Items {
		entry := RevisionDiffItem{
			ItemID:       it.ID,
			Title:        it.Title,
			CurrentHash:  it.CurrentHash,
			BaselineHash: it.BaselineHash,
			Changed:      it.Changed,
		}
		if target != nil {
			if snap, ok := target.ItemSnapshots[it.ID]; ok {
				entry.RevisionHash = snap.CurrentHash
				entry.ExistsInRevision = true
			}
		}
		diffItems = append(diffItems, entry)
	}
	sort.Slice(diffItems, func(i, j int) bool { return diffItems[i].ItemID < diffItems[j].ItemID })
	out := RevisionDiffView{
		DocID:        doc.ID,
		Revision:     revision,
		HeadRevision: doc.HeadRevision,
		Items:        diffItems,
	}
	if target != nil {
		out.Revision = target.Revision
		out.Summary = target.Summary
		out.Timestamp = target.Timestamp
	}
	return out, nil
}

// RestoreRevision rolls a Studio document back to the snapshot captured at target revision.
func (s *Service) RestoreRevision(docID string, revision int, author string) (StudioDocument, error) {
	if revision < 1 {
		return StudioDocument{}, fmt.Errorf("%w: revision must be >= 1", ErrBadInput)
	}
	auth := strings.TrimSpace(author)
	if auth == "" {
		auth = "user"
	}

	s.mu.Lock()
	dir, doc, err := s.loadDocLocked(docID)
	if err != nil {
		s.mu.Unlock()
		return StudioDocument{}, err
	}
	revs := s.store.loadRevisions(dir, doc.HeadRevision)
	var target *StudioRevision
	for i := range revs {
		if revs[i].Revision == revision {
			target = &revs[i]
			break
		}
	}
	if target == nil {
		s.mu.Unlock()
		return StudioDocument{}, fmt.Errorf("%w: revision %d not found", ErrNotFound, revision)
	}

	restoredItems := make(map[string]StudioItem, len(target.ItemSnapshots))
	affectedMap := make(map[string]bool)
	for id := range doc.Items {
		affectedMap[id] = true
	}
	for id, snap := range target.ItemSnapshots {
		snap.Changed = snap.CurrentHash != snap.BaselineHash
		restoredItems[id] = snap
		affectedMap[id] = true
	}
	doc.Items = restoredItems
	if target.PagesSnapshot != nil {
		doc.Pages = append([]StudioPage(nil), target.PagesSnapshot...)
	}
	if target.EdgesSnapshot != nil {
		doc.Edges = append([]StudioEdge(nil), target.EdgesSnapshot...)
	}
	affected := make([]string, 0, len(affectedMap))
	for id := range affectedMap {
		affected = append(affected, id)
	}
	sort.Strings(affected)

	summary, err := s.commitDocLocked(dir, &doc, "restore", auth, fmt.Sprintf("restored revision %d", revision), affected)
	s.mu.Unlock()
	if err != nil {
		return StudioDocument{}, err
	}
	s.emitDocAndSummary(DocChangedEvent{
		DocID: doc.ID, StudioType: doc.StudioType, ProjectID: doc.ProjectID, SessionID: doc.SessionID,
		Revision: doc.HeadRevision, Reason: "restore", UpdatedItemIDs: affected,
	}, summary)
	return doc, nil
}

func (s *Service) Handoff(in HandoffInput) (HandoffResult, error) {
	targetType := strings.TrimSpace(in.TargetStudioType)
	if targetType == "" || strings.TrimSpace(in.SourceDocID) == "" {
		return HandoffResult{}, ErrBadInput
	}

	s.ensureLoaded()
	s.mu.RLock()
	srcDir, srcDoc, err := s.loadDocReadOnlyLocked(in.SourceDocID)
	if err != nil {
		s.mu.RUnlock()
		return HandoffResult{}, err
	}
	wanted := in.ItemIDs
	if len(wanted) == 0 {
		for id := range srcDoc.Items {
			wanted = append(wanted, id)
		}
		sort.Strings(wanted)
	}
	specs := make([]UpsertItemSpec, 0, len(wanted))
	copiedIDs := make([]string, 0, len(wanted))
	for _, id := range wanted {
		it, ok := srcDoc.Items[id]
		if !ok {
			continue
		}
		payload := s.store.readItemPayload(srcDir, it.PayloadRef)
		copiedIDs = append(copiedIDs, id)
		specs = append(specs, UpsertItemSpec{
			Title:        it.Title,
			Group:        it.Group,
			Variant:      it.Variant,
			ContentType:  it.ContentType,
			Payload:      payload,
			ThumbnailRef: it.ThumbnailRef,
			Provenance: &StudioProvenance{
				SessionID:          srcDoc.SessionID,
				DerivedFromItemIDs: []string{id},
			},
			Meta: it.Meta,
		})
	}
	s.mu.RUnlock()

	if len(specs) == 0 {
		return HandoffResult{}, fmt.Errorf("%w: no source items found", ErrNotFound)
	}

	projectID := strings.TrimSpace(in.ProjectID)
	if projectID == "" {
		projectID = srcDoc.ProjectID
	}
	sessionID := strings.TrimSpace(in.SessionID)
	if sessionID == "" {
		sessionID = srcDoc.SessionID
	}
	targetTitle := strings.TrimSpace(in.TargetTitle)
	if targetTitle == "" {
		targetTitle = srcDoc.Title + " -> " + targetType
	}

	var targetDoc StudioDocument
	if strings.TrimSpace(in.TargetDocID) != "" {
		doc, _, err := s.UpsertItems(UpsertItemsInput{
			DocID:   in.TargetDocID,
			Author:  "handoff",
			Summary: fmt.Sprintf("handoff %d items from %s", len(specs), srcDoc.ID),
			Items:   specs,
		})
		if err != nil {
			return HandoffResult{}, err
		}
		targetDoc = doc
	} else {
		created, err := s.CreateDoc(CreateDocInput{
			StudioType: targetType,
			Title:      targetTitle,
			ProjectID:  projectID,
			SessionID:  sessionID,
		})
		if err != nil {
			return HandoffResult{}, err
		}
		doc, _, err := s.UpsertItems(UpsertItemsInput{
			DocID:   created.ID,
			Author:  "handoff",
			Summary: fmt.Sprintf("handoff %d items from %s", len(specs), srcDoc.ID),
			Items:   specs,
		})
		if err != nil {
			return HandoffResult{}, err
		}
		targetDoc = doc
	}

	if s.opts.OnHandoff != nil {
		s.opts.OnHandoff(HandoffEvent{
			SourceDocID:      srcDoc.ID,
			TargetDocID:      targetDoc.ID,
			TargetStudioType: targetDoc.StudioType,
			TargetTitle:      targetDoc.Title,
			ProjectID:        targetDoc.ProjectID,
			SessionID:        targetDoc.SessionID,
			CopiedItemIDs:    copiedIDs,
		})
	}
	return HandoffResult{
		TargetDoc:        targetDoc,
		SourceDocID:      srcDoc.ID,
		TargetStudioType: targetDoc.StudioType,
		CopiedItemIDs:    copiedIDs,
	}, nil
}
