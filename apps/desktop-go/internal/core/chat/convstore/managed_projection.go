package convstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
)

func projectManaged(d ManagedDocument, limit int) ([]json.RawMessage, error) {
	latest := map[string]int{}
	for i, e := range d.State.History {
		latest[e.ID] = i
	}
	indexes := []int{}
	for _, i := range latest {
		if !d.State.History[i].Tombstone {
			indexes = append(indexes, i)
		}
	}
	sort.Slice(indexes, func(i, j int) bool { return d.State.History[indexes[i]].Order < d.State.History[indexes[j]].Order })
	canceledTail, err := projectCanceledTail(d, latest, indexes)
	if err != nil {
		return nil, err
	}
	if limit > 0 {
		keep := limit
		if len(canceledTail) > 0 {
			keep--
		}
		if keep <= 0 {
			indexes = nil
		} else if len(indexes) > keep {
			indexes = indexes[len(indexes)-keep:]
		}
	}
	outCap := len(indexes)
	if len(canceledTail) > 0 {
		outCap++
	}
	out := make([]json.RawMessage, 0, outCap)
	for _, i := range indexes {
		e := d.State.History[i]
		obj := map[string]json.RawMessage{}
		if len(e.Raw) > 0 {
			if err := json.Unmarshal(e.Raw, &obj); err != nil {
				return nil, ErrManagedCorrupt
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
			return nil, err
		}
		out = append(out, b)
	}
	if len(canceledTail) > 0 {
		out = append(out, canceledTail)
	}
	return out, nil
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

func (s *Store) putManagedSummaryCacheLocked(path string, fp fileFingerprint, d ManagedDocument) {
	sum, err := buildManagedSummary(fp, d)
	if err != nil {
		if s.managedCache != nil {
			delete(s.managedCache, path)
		}
		return
	}
	if s.managedCache == nil {
		s.managedCache = map[string]managedSummary{}
	}
	s.managedCache[path] = sum
}

func readManagedSummaryFromDisk(path string, fp fileFingerprint) (managedSummary, error) {
	d, err := readManaged(path)
	if err != nil {
		return managedSummary{}, err
	}
	return buildManagedSummary(fp, d)
}

func (s *Store) readManagedSummaryLocked(path string) (managedSummary, error) {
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
		}
		return managedSummary{}, err
	}
	if fpOK {
		if s.managedCache == nil {
			s.managedCache = map[string]managedSummary{}
		}
		s.managedCache[path] = sum
	}
	return sum, nil
}

func (s *Store) overlayManaged(st *State) error {
	dir := filepath.Join(s.dir, "managed-v2")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		s.managedCache = nil
		return nil
	}
	if err != nil {
		return err
	}
	pos := map[string]int{}
	for i, meta := range st.Conversations {
		pos[metaID(meta)] = i
	}
	paths := make([]string, 0, len(entries))
	seenPaths := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		paths = append(paths, path)
		seenPaths[path] = struct{}{}
	}
	type pathSlot struct {
		path string
		fp   fileFingerprint
		fpOK bool
		sum  managedSummary
		hit  bool
		err  error
	}
	slots := make([]pathSlot, len(paths))
	missIdx := make([]int, 0, len(paths))
	for i, path := range paths {
		fp, fpOK := statFingerprint(path)
		slots[i] = pathSlot{path: path, fp: fp, fpOK: fpOK}
		if fpOK && s.managedCache != nil {
			if cached, ok := s.managedCache[path]; ok && cached.fp == fp {
				slots[i].sum = cached
				slots[i].hit = true
				continue
			}
		}
		missIdx = append(missIdx, i)
	}
	if len(missIdx) == 1 {
		i := missIdx[0]
		slots[i].sum, slots[i].err = readManagedSummaryFromDisk(slots[i].path, slots[i].fp)
	} else if len(missIdx) > 1 {
		workers := runtime.GOMAXPROCS(0)
		if workers > 4 {
			workers = 4
		}
		if workers < 2 {
			workers = 2
		}
		if workers > len(missIdx) {
			workers = len(missIdx)
		}
		jobs := make(chan int, len(missIdx))
		for _, idx := range missIdx {
			jobs <- idx
		}
		close(jobs)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for idx := range jobs {
					slots[idx].sum, slots[idx].err = readManagedSummaryFromDisk(slots[idx].path, slots[idx].fp)
				}
			}()
		}
		wg.Wait()
	}
	for _, slot := range slots {
		if slot.err != nil {
			if s.managedCache != nil {
				delete(s.managedCache, slot.path)
			}
			return slot.err
		}
		if !slot.hit && slot.fpOK {
			if s.managedCache == nil {
				s.managedCache = map[string]managedSummary{}
			}
			s.managedCache[slot.path] = slot.sum
		}
		sum := slot.sum
		id := sum.id
		if sum.deleted || s.notDeleted(id) != nil {
			kept := st.Conversations[:0]
			for _, m := range st.Conversations {
				if metaID(m) != id {
					kept = append(kept, m)
				}
			}
			st.Conversations = kept
			pos = map[string]int{}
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
		if _, ok := seenPaths[k]; !ok {
			delete(s.managedCache, k)
		}
	}
	return nil
}
