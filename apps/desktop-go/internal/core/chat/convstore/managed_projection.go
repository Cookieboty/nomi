package convstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

func projectManaged(d ManagedDocument, limit int) ([]json.RawMessage, error) {
	msgs, _, _, _, err := projectManagedWindow(d, 0, "", limit)
	return msgs, err
}

// projectManagedWindow 仅对落入 [start:end] 分页窗口内的条目执行 Raw 反序列化、trace 投影与重新编码，
// 避免长会话向上分页时全量投影所有历史消息。
func projectManagedWindow(d ManagedDocument, beforeSeq int, beforeID string, limit int) (window []json.RawMessage, startSeq int, more bool, total int, err error) {
	latest := map[string]int{}
	for i, e := range d.State.History {
		latest[e.ID] = i
	}
	indexes := make([]int, 0, len(latest))
	for _, i := range latest {
		if !d.State.History[i].Tombstone {
			indexes = append(indexes, i)
		}
	}
	sort.Slice(indexes, func(i, j int) bool { return d.State.History[indexes[i]].Order < d.State.History[indexes[j]].Order })
	canceledTail, err := projectCanceledTail(d, latest, indexes)
	if err != nil {
		return nil, 0, false, 0, err
	}
	hasTail := len(canceledTail) > 0
	total = len(indexes)
	if hasTail {
		total++
	}
	end := total
	if beforeID != "" {
		if hasTail {
			var hdr struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(canceledTail, &hdr) == nil && hdr.ID == beforeID {
				end = len(indexes)
			}
		}
		if end == total {
			for idx := len(indexes) - 1; idx >= 0; idx-- {
				if d.State.History[indexes[idx]].ID == beforeID {
					end = idx
					break
				}
			}
		}
	} else if beforeSeq > 0 && beforeSeq-1 < end {
		end = beforeSeq - 1
	}
	start := 0
	if limit > 0 && end > limit {
		start = end - limit
	}
	includeTail := hasTail && end == total && start < total
	histEnd := end
	if histEnd > len(indexes) {
		histEnd = len(indexes)
	}
	histStart := start
	if histStart > histEnd {
		histStart = histEnd
	}
	outCap := histEnd - histStart
	if includeTail {
		outCap++
	}
	out := make([]json.RawMessage, 0, outCap)
	for _, i := range indexes[histStart:histEnd] {
		e := d.State.History[i]
		obj := map[string]json.RawMessage{}
		if len(e.Raw) > 0 {
			if err := json.Unmarshal(e.Raw, &obj); err != nil {
				return nil, 0, false, 0, ErrManagedCorrupt
			}
		}
		obj["id"], _ = json.Marshal(e.ID)
		obj["role"], _ = json.Marshal(e.Role)
		obj["content"], _ = json.Marshal(e.Text)
		if len(e.Images) > 0 {
			images := []map[string]any{}
			for _, ref := range e.Images {
				if strings.HasPrefix(ref, "conversation-attachment:") {
					id := strings.TrimPrefix(ref, "conversation-attachment:")
					url := convassets.URL(d.State.ConversationID, id)
					images = append(images, map[string]any{"url": url, "thumb": url, "width": 0, "height": 0})
				}
			}
			if len(images) > 0 {
				obj["images"], _ = json.Marshal(images)
			}
		}
		if e.Timestamp != 0 {
			obj["timestamp"], _ = json.Marshal(e.Timestamp)
		}
		if e.Role == "assistant" && (len(e.Raw) == 0 || e.Origin != "legacy-api") {
			if e.Origin != "" && e.Origin != "background-task" && e.Origin != "legacy-api" {
				if _, has := obj["runtimeBackend"]; !has {
					obj["runtimeBackend"], _ = json.Marshal(e.Origin)
				}
			}
			if e.Model != "" && e.Model != "cli-default" && e.Model != "chat-route" {
				if _, has := obj["modelId"]; !has {
					obj["modelId"], _ = json.Marshal(e.Model)
				}
			}
			if e.ResponseModel != "" {
				if _, has := obj["responseModel"]; !has {
					obj["responseModel"], _ = json.Marshal(e.ResponseModel)
				}
			}
			if e.DurationMs > 0 {
				if _, has := obj["durationMs"]; !has {
					obj["durationMs"], _ = json.Marshal(e.DurationMs)
				}
			}
			if e.Usage != nil {
				if _, has := obj["usage"]; !has {
					obj["usage"], _ = json.Marshal(e.Usage)
				}
			}
			if trace := projectTrace(e.Trace); len(trace) > 0 {
				if _, has := obj["trace"]; !has {
					obj["trace"], _ = json.Marshal(trace)
				}
			}
			if e.Stopped {
				if _, has := obj["stopped"]; !has {
					obj["stopped"], _ = json.Marshal(true)
				}
			}
		}
		b, err := json.Marshal(obj)
		if err != nil {
			return nil, 0, false, 0, err
		}
		out = append(out, b)
	}
	if includeTail {
		out = append(out, canceledTail)
	}
	return out, start + 1, start > 0, total, nil
}

func projectCanceledTail(d ManagedDocument, latest map[string]int, indexes []int) (json.RawMessage, error) {
	a := d.State.Active
	if a == nil || a.Phase != cr.PhaseCanceled || a.Request.MessageID == "" || a.ReplyID == "" || len(indexes) == 0 {
		return nil, nil
	}
	if _, hasReply := latest[a.ReplyID]; hasReply {
		return nil, nil
	}
	lastEntry := d.State.History[indexes[len(indexes)-1]]
	if lastEntry.Role != "user" || lastEntry.ID != a.Request.MessageID {
		return nil, nil
	}
	obj := map[string]any{
		"id":      a.ReplyID,
		"role":    "assistant",
		"content": "",
		"stopped": true,
	}
	if lastEntry.Timestamp != 0 {
		obj["timestamp"] = lastEntry.Timestamp
	}
	if backend := d.State.Selected.Identity.DriverID; backend != "" {
		obj["runtimeBackend"] = backend
	}
	if model := d.State.Selected.Env.Model; model != "" && model != "cli-default" && model != "chat-route" {
		obj["modelId"] = model
	}
	return json.Marshal(obj)
}

func projectTrace(entries []cr.TraceEntry) []map[string]any {
	if len(entries) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(entries))
	for _, tr := range entries {
		switch tr.Kind {
		case "thinking":
			text := tr.Detail
			if text == "" {
				text = tr.Summary
			}
			if text == "" {
				continue
			}
			item := map[string]any{
				"type": "thinking",
				"text": text,
			}
			if tr.At != 0 {
				item["at"] = tr.At
			}
			if tr.EndedAt > 0 {
				item["endedAt"] = tr.EndedAt
			}
			if tr.TextAt != nil {
				item["textAt"] = *tr.TextAt
			}
			out = append(out, item)
		case "interject":
			text := tr.Summary
			if text == "" {
				text = tr.Detail
			}
			if text == "" {
				continue
			}
			item := map[string]any{"type": "interject", "text": text}
			if tr.At != 0 {
				item["at"] = tr.At
			}
			if tr.TextAt != nil {
				item["textAt"] = *tr.TextAt
			}
			out = append(out, item)
		case "system":
			text := tr.Summary
			if text == "" {
				text = tr.Detail
			}
			if text == "" {
				continue
			}
			item := map[string]any{"type": "system", "text": text}
			if tr.Tool != "" {
				item["tag"] = tr.Tool
			}
			if tr.Detail != "" && tr.Detail != text {
				item["detail"] = tr.Detail
			}
			if tr.At != 0 {
				item["at"] = tr.At
			}
			if tr.TextAt != nil {
				item["textAt"] = *tr.TextAt
			}
			out = append(out, item)
		case "plan":
			var payload struct {
				PlanID   string           `json:"planId"`
				Entries  []map[string]any `json:"entries"`
				Markdown string           `json:"markdown"`
				URI      string           `json:"uri"`
			}
			if tr.Detail == "" || json.Unmarshal([]byte(tr.Detail), &payload) != nil {
				continue
			}
			if len(payload.Entries) == 0 && strings.TrimSpace(payload.Markdown) == "" && strings.TrimSpace(payload.URI) == "" {
				continue
			}
			entries := payload.Entries
			if entries == nil {
				entries = []map[string]any{}
			}
			item := map[string]any{
				"type":    "plan",
				"entries": entries,
			}
			if payload.PlanID != "" {
				item["planId"] = payload.PlanID
			}
			if payload.Markdown != "" {
				item["markdown"] = payload.Markdown
			}
			if payload.URI != "" {
				item["uri"] = payload.URI
			}
			if tr.At != 0 {
				item["at"] = tr.At
			}
			if tr.TextAt != nil {
				item["textAt"] = *tr.TextAt
			}
			out = append(out, item)
		case "plan-removed", "agent":
			continue
		default:
			name := tr.Tool
			if name == "" {
				name = tr.Summary
			}
			if name == "" {
				name = "tool"
			}
			status := "start"
			switch tr.Status {
			case "completed", "done":
				status = "done"
			case "error", "failed", "denied":
				status = "error"
			}
			item := map[string]any{
				"type":   "tool",
				"name":   name,
				"status": status,
			}
			if tr.ID != "" {
				item["id"] = tr.ID
			}
			if tr.Summary != "" && tr.Summary != name {
				item["title"] = tr.Summary
			}
			if tr.Detail != "" {
				item["input"] = tr.Detail
				if tr.ID == "" {
					item["detail"] = tr.Detail
				}
			}
			if tr.Output != "" {
				item["output"] = tr.Output
			}
			if tr.At != 0 {
				item["at"] = tr.At
			}
			if tr.EndedAt > 0 {
				item["endedAt"] = tr.EndedAt
			}
			if tr.TextAt != nil {
				item["textAt"] = *tr.TextAt
			}
			out = append(out, item)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
func projectManagedMeta(d ManagedDocument) (json.RawMessage, error) {
	driverID := strings.TrimSpace(d.State.Selected.Identity.DriverID)
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(d.Meta, &obj); err != nil {
		return nil, ErrManagedCorrupt
	}
	if driverID == "" {
		if _, has := obj["runtimeBackend"]; !has {
			return json.RawMessage(append([]byte(nil), d.Meta...)), nil
		}
		delete(obj, "runtimeBackend")
	} else {
		rawDriver, err := json.Marshal(driverID)
		if err != nil {
			return nil, err
		}
		obj["runtimeBackend"] = rawDriver
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

type managedSummary struct {
	fp         fileFingerprint
	deleted    bool
	id         string
	meta       json.RawMessage
	count      int
	hasPreview bool
	preview    string
}

func hasCanceledTail(d ManagedDocument, latest map[string]int, indexes []int) bool {
	a := d.State.Active
	if a == nil || a.Phase != cr.PhaseCanceled || a.Request.MessageID == "" || a.ReplyID == "" || len(indexes) == 0 {
		return false
	}
	if _, hasReply := latest[a.ReplyID]; hasReply {
		return false
	}
	lastEntry := d.State.History[indexes[len(indexes)-1]]
	return lastEntry.Role == "user" && lastEntry.ID == a.Request.MessageID
}

// summarizeManagedHistory 仅依据 History 与 Active 直接计算条数及首条用户消息前 300 字符预览，
// 避免冷启动索引阶段对全部历史消息及数千条 TraceEntry 做无谓的全量 JSON 编解码。
func summarizeManagedHistory(d ManagedDocument) (count int, preview string, hasPreview bool, err error) {
	latest := make(map[string]int, len(d.State.History))
	for i, e := range d.State.History {
		latest[e.ID] = i
	}
	indexes := make([]int, 0, len(latest))
	for _, i := range latest {
		if !d.State.History[i].Tombstone {
			indexes = append(indexes, i)
		}
	}
	sort.Slice(indexes, func(i, j int) bool { return d.State.History[indexes[i]].Order < d.State.History[indexes[j]].Order })
	for _, i := range indexes {
		e := d.State.History[i]
		if len(e.Raw) > 0 {
			var obj map[string]json.RawMessage
			if json.Unmarshal(e.Raw, &obj) != nil {
				return 0, "", false, ErrManagedCorrupt
			}
		}
	}
	count = len(indexes)
	if hasCanceledTail(d, latest, indexes) {
		count++
	}
	for _, i := range indexes {
		e := d.State.History[i]
		if e.Role == "user" {
			r := []rune(e.Text)
			if len(r) > 300 {
				r = r[:300]
			}
			return count, string(r), true, nil
		}
	}
	return count, "", false, nil
}

func buildManagedSummary(fp fileFingerprint, d ManagedDocument) (managedSummary, error) {
	sum := managedSummary{
		fp:      fp,
		deleted: d.Deleted,
		id:      d.State.ConversationID,
	}
	if !d.Deleted {
		count, preview, hasPreview, err := summarizeManagedHistory(d)
		if err != nil {
			return managedSummary{}, err
		}
		meta, err := projectManagedMeta(d)
		if err != nil {
			return managedSummary{}, err
		}
		sum.meta = meta
		sum.count = count
		sum.hasPreview = hasPreview
		sum.preview = preview
	}
	return sum, nil
}

const summaryCacheFile = ".summary-cache.json"
const summaryCacheVersion = 1

type persistedManagedSummary struct {
	Size       int64           `json:"size"`
	ModNano    int64           `json:"modNano"`
	Ino        uint64          `json:"ino,omitempty"`
	Deleted    bool            `json:"deleted,omitempty"`
	ID         string          `json:"id"`
	Meta       json.RawMessage `json:"meta,omitempty"`
	Count      int             `json:"count"`
	HasPreview bool            `json:"hasPreview,omitempty"`
	Preview    string          `json:"preview,omitempty"`
}

type persistedSummaryCache struct {
	Version int                                `json:"version"`
	Entries map[string]persistedManagedSummary `json:"entries"`
}

func (s *Store) summaryCachePath() string {
	return filepath.Join(s.dir, "managed-v2", summaryCacheFile)
}

func (s *Store) loadSummaryCacheLocked() {
	if s.summaryCacheLoaded {
		return
	}
	s.summaryCacheLoaded = true
	b, err := os.ReadFile(s.summaryCachePath())
	if err != nil {
		return
	}
	var doc persistedSummaryCache
	if json.Unmarshal(b, &doc) != nil || doc.Version != summaryCacheVersion || len(doc.Entries) == 0 {
		return
	}
	dir := filepath.Join(s.dir, "managed-v2")
	if s.managedCache == nil {
		s.managedCache = make(map[string]managedSummary, len(doc.Entries))
	}
	for name, e := range doc.Entries {
		id, ok := strings.CutSuffix(name, ".json")
		if !ok || strings.HasPrefix(name, ".") || !ValidID(id) {
			continue
		}
		if !e.Deleted && e.ID != id {
			continue
		}
		if !e.Deleted && len(e.Meta) > 0 {
			if _, mid, err := normMeta(e.Meta, id); err != nil || mid != id {
				continue
			}
		}
		path := filepath.Join(dir, name)
		if _, exists := s.managedCache[path]; exists {
			continue
		}
		s.managedCache[path] = managedSummary{
			fp:         fileFingerprint{size: e.Size, modNano: e.ModNano, ino: e.Ino},
			deleted:    e.Deleted,
			id:         e.ID,
			meta:       append(json.RawMessage(nil), e.Meta...),
			count:      e.Count,
			hasPreview: e.HasPreview,
			preview:    e.Preview,
		}
	}
}

func (s *Store) snapshotSummaryCacheLocked() map[string]persistedManagedSummary {
	if len(s.managedCache) == 0 {
		return nil
	}
	out := make(map[string]persistedManagedSummary, len(s.managedCache))
	for path, sum := range s.managedCache {
		name := filepath.Base(path)
		if !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".") {
			continue
		}
		out[name] = persistedManagedSummary{
			Size:       sum.fp.size,
			ModNano:    sum.fp.modNano,
			Ino:        sum.fp.ino,
			Deleted:    sum.deleted,
			ID:         sum.id,
			Meta:       append(json.RawMessage(nil), sum.meta...),
			Count:      sum.count,
			HasPreview: sum.hasPreview,
			Preview:    sum.preview,
		}
	}
	return out
}

func writeSummaryCacheFile(path string, entries map[string]persistedManagedSummary) {
	if len(entries) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			log.Printf("[convstore] remove empty summary cache failed: %v", err)
		}
		return
	}
	b, err := json.Marshal(persistedSummaryCache{Version: summaryCacheVersion, Entries: entries})
	if err != nil {
		log.Printf("[convstore] marshal summary cache failed: %v", err)
		return
	}
	if err := utils.WritePrivateFileAtomic(path, b); err != nil {
		log.Printf("[convstore] write summary cache failed: %v", err)
	}
}

func (s *Store) persistSummaryCacheLocked() {
	if _, err := os.Stat(filepath.Join(s.dir, "managed-v2")); err != nil {
		return
	}
	writeSummaryCacheFile(s.summaryCachePath(), s.snapshotSummaryCacheLocked())
}

func (s *Store) invalidateManagedSummaryCacheLocked(path string) {
	s.loadSummaryCacheLocked()
	if s.managedCache != nil {
		if _, ok := s.managedCache[path]; ok {
			delete(s.managedCache, path)
			s.persistSummaryCacheLocked()
		}
	}
}

func damagedFingerprintKey(fp fileFingerprint, fpOK bool, err error) string {
	if fpOK {
		return fmt.Sprintf("%d:%d:%d", fp.size, fp.modNano, fp.ino)
	}
	return "err:" + err.Error()
}

func (s *Store) noteDamagedManagedLocked(id, path string, fp fileFingerprint, fpOK bool, err error) {
	if s.damagedLogged == nil {
		s.damagedLogged = map[string]string{}
	}
	key := damagedFingerprintKey(fp, fpOK, err)
	if s.damagedLogged[path] == key {
		return
	}
	s.damagedLogged[path] = key
	log.Printf("[convstore] isolating unreadable managed conversation %s: %v", id, err)
}

func readManagedSummaryFromDisk(path string, fp fileFingerprint) (managedSummary, error) {
	d, err := readManaged(path)
	if err != nil {
		return managedSummary{}, err
	}
	return buildManagedSummary(fp, d)
}

func (s *Store) readManagedSummaryLocked(path string) (managedSummary, error) {
	s.loadSummaryCacheLocked()
	fp, fpOK := statFingerprint(path)
	if fpOK && s.managedCache != nil {
		if cached, ok := s.managedCache[path]; ok && cached.fp == fp {
			return cached, nil
		}
	}
	sum, err := readManagedSummaryFromDisk(path, fp)
	if err != nil {
		if s.managedCache != nil {
			delete(s.managedCache, path)
			s.persistSummaryCacheLocked()
		}
		return managedSummary{}, err
	}
	if fpOK {
		if s.managedCache == nil {
			s.managedCache = map[string]managedSummary{}
		}
		s.managedCache[path] = sum
		s.persistSummaryCacheLocked()
	}
	return sum, nil
}

type managedPathSlot struct {
	id   string
	path string
	fp   fileFingerprint
	fpOK bool
	sum  managedSummary
	hit  bool
	err  error
}

type managedOverlayPlan struct {
	slots      []managedPathSlot
	missIdx    []int
	seenPaths  map[string]struct{}
	deletedIDs []string
}

func (s *Store) prepareManagedOverlayLocked() (*managedOverlayPlan, error) {
	dir := filepath.Join(s.dir, "managed-v2")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		s.managedCache = nil
		s.summaryCacheLoaded = true
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.loadSummaryCacheLocked()
	plan := &managedOverlayPlan{
		slots:     make([]managedPathSlot, 0, len(entries)),
		seenPaths: make(map[string]struct{}, len(entries)),
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		id, ok := strings.CutSuffix(name, ".json")
		if !ok || !ValidID(id) {
			continue
		}
		if err := s.notDeleted(id); err != nil {
			if errors.Is(err, ErrDeleted) {
				plan.deletedIDs = append(plan.deletedIDs, id)
				continue
			}
			log.Printf("[convstore] skipping managed conversation %s due to deletion check error: %v", id, err)
			continue
		}
		path := filepath.Join(dir, name)
		plan.seenPaths[path] = struct{}{}
		fp, fpOK := statFingerprint(path)
		slot := managedPathSlot{id: id, path: path, fp: fp, fpOK: fpOK}
		if fpOK && s.managedCache != nil {
			if cached, ok := s.managedCache[path]; ok && cached.fp == fp {
				slot.sum = cached
				slot.hit = true
			}
		}
		if !slot.hit {
			plan.missIdx = append(plan.missIdx, len(plan.slots))
		}
		plan.slots = append(plan.slots, slot)
	}
	return plan, nil
}

func (s *Store) scanManagedSlots(plan *managedOverlayPlan) {
	if plan == nil || len(plan.missIdx) == 0 {
		return
	}
	if len(plan.missIdx) == 1 {
		i := plan.missIdx[0]
		plan.slots[i].sum, plan.slots[i].err = readManagedSummaryFromDisk(plan.slots[i].path, plan.slots[i].fp)
		return
	}
	workers := runtime.GOMAXPROCS(0)
	if workers > 4 {
		workers = 4
	}
	if workers < 2 {
		workers = 2
	}
	if workers > len(plan.missIdx) {
		workers = len(plan.missIdx)
	}
	jobs := make(chan int, len(plan.missIdx))
	for _, idx := range plan.missIdx {
		jobs <- idx
	}
	close(jobs)
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				plan.slots[idx].sum, plan.slots[idx].err = readManagedSummaryFromDisk(plan.slots[idx].path, plan.slots[idx].fp)
			}
		}()
	}
	wg.Wait()
}

func removeConversationFromState(st *State, pos map[string]int, id string) {
	kept := st.Conversations[:0]
	for _, m := range st.Conversations {
		if metaID(m) != id {
			kept = append(kept, m)
		}
	}
	st.Conversations = kept
	for k := range pos {
		delete(pos, k)
	}
	for i, m := range kept {
		pos[metaID(m)] = i
	}
	delete(st.Counts, id)
	delete(st.Previews, id)
	if st.Current == id {
		st.Current = ""
	}
	if st.LastNomi == id {
		st.LastNomi = ""
	}
}

func corruptManagedMeta(id string, existing json.RawMessage) json.RawMessage {
	if len(existing) > 0 {
		var obj map[string]any
		if json.Unmarshal(existing, &obj) == nil && obj != nil {
			obj["id"] = id
			obj["corrupt"] = true
			if b, err := json.Marshal(obj); err == nil {
				return b
			}
		}
	}
	b, _ := json.Marshal(map[string]any{
		"id":      id,
		"name":    id,
		"backend": "nomi",
		"corrupt": true,
	})
	return b
}

func (s *Store) applyManagedOverlayLocked(st *State, plan *managedOverlayPlan) {
	if plan == nil {
		return
	}
	pos := make(map[string]int, len(st.Conversations))
	for i, meta := range st.Conversations {
		pos[metaID(meta)] = i
	}
	for _, id := range plan.deletedIDs {
		removeConversationFromState(st, pos, id)
	}
	cacheDirty := false
	for _, slot := range plan.slots {
		if slot.err != nil {
			if s.managedCache != nil {
				if _, ok := s.managedCache[slot.path]; ok {
					delete(s.managedCache, slot.path)
					cacheDirty = true
				}
			}
			if os.IsNotExist(slot.err) {
				if s.damagedLogged != nil {
					delete(s.damagedLogged, slot.path)
				}
				continue
			}
			s.noteDamagedManagedLocked(slot.id, slot.path, slot.fp, slot.fpOK, slot.err)
			st.Managed = append(st.Managed, slot.id)
			st.CorruptManaged = append(st.CorruptManaged, slot.id)
			if i, ok := pos[slot.id]; ok {
				st.Conversations[i] = corruptManagedMeta(slot.id, st.Conversations[i])
			} else {
				pos[slot.id] = len(st.Conversations)
				st.Conversations = append(st.Conversations, corruptManagedMeta(slot.id, nil))
			}
			delete(st.Counts, slot.id)
			delete(st.Previews, slot.id)
			if st.Current == slot.id {
				st.Current = ""
			}
			if st.LastNomi == slot.id {
				st.LastNomi = ""
			}
			continue
		}
		if s.damagedLogged != nil {
			delete(s.damagedLogged, slot.path)
		}
		if !slot.hit && slot.fpOK {
			if curFP, ok := statFingerprint(slot.path); ok && curFP == slot.fp {
				if s.managedCache == nil {
					s.managedCache = map[string]managedSummary{}
				}
				s.managedCache[slot.path] = slot.sum
				cacheDirty = true
			}
		}
		sum := slot.sum
		id := sum.id
		if sum.deleted || s.notDeleted(id) != nil {
			removeConversationFromState(st, pos, id)
			continue
		}
		st.Managed = append(st.Managed, id)
		metaCopy := append(json.RawMessage(nil), sum.meta...)
		if i, ok := pos[id]; ok {
			st.Conversations[i] = metaCopy
		} else {
			pos[id] = len(st.Conversations)
			st.Conversations = append(st.Conversations, metaCopy)
		}
		st.Counts[id] = sum.count
		if sum.hasPreview {
			st.Previews[id] = sum.preview
		} else {
			delete(st.Previews, id)
		}
	}
	for k := range s.managedCache {
		if _, ok := plan.seenPaths[k]; !ok {
			delete(s.managedCache, k)
			cacheDirty = true
		}
	}
	for k := range s.damagedLogged {
		if _, ok := plan.seenPaths[k]; !ok {
			delete(s.damagedLogged, k)
		}
	}
	if cacheDirty {
		writeSummaryCacheFile(s.summaryCachePath(), s.snapshotSummaryCacheLocked())
	}
}
