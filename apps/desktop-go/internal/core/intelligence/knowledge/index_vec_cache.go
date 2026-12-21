package knowledge

import (
	"math"
	"time"
)

const (
	vecCacheIdleTTL = 10 * time.Minute
	// Keep the decoded vector cache bounded. Searches that exceed this budget
	// use the filtered SQLite path so a large knowledge base is not retained in RAM.
	vecCacheMaxBytes = 32 << 20
)

func resetVecCacheLocked(x *KnowledgeIndex) {
	clear(x.vecCache)
	x.vecCache = nil
	x.vecValid = false
	if x.vecTimer != nil {
		x.vecTimer.Stop()
		x.vecTimer = nil
	}
}

func cachedVecBytes(entries []cachedVecEntry) int {
	total := 0
	for _, e := range entries {
		total += len(e.vec) * 4
	}
	return total
}

func (x *KnowledgeIndex) touchVecIdleLocked() {
	if x.vecTimer != nil {
		x.vecTimer.Reset(vecCacheIdleTTL)
		return
	}
	x.vecTimer = time.AfterFunc(vecCacheIdleTTL, func() {
		x.vecMu.Lock()
		resetVecCacheLocked(x)
		x.vecTimer = nil
		x.vecMu.Unlock()
	})
}

func (x *KnowledgeIndex) syncVecDocPut(d *DocRec) {
	if d == nil {
		return
	}
	x.vecMu.Lock()
	defer x.vecMu.Unlock()
	if !x.vecValid {
		return
	}
	old := x.vecCache
	out := old[:0]
	for _, e := range x.vecCache {
		if e.docID != d.ID {
			out = append(out, e)
		}
	}
	for _, c := range d.Chunks {
		if c == nil {
			continue
		}
		vec := c.decoded
		if vec == nil && c.Vec != "" {
			vec = B64ToVec(c.Vec)
		}
		if len(vec) == 0 {
			continue
		}
		var sum float64
		for _, v := range vec {
			f := float64(v)
			sum += f * f
		}
		norm := math.Sqrt(sum)
		if norm <= 0 {
			continue
		}
		cp := make([]float32, len(vec))
		copy(cp, vec)
		out = append(out, cachedVecEntry{
			id:         c.ID,
			docID:      d.ID,
			sourceID:   d.SourceID,
			embedModel: d.EmbedModel,
			vec:        cp,
			norm:       norm,
		})
	}
	if len(out) < len(old) {
		clear(old[len(out):])
	}
	if cachedVecBytes(out) > vecCacheMaxBytes {
		resetVecCacheLocked(x)
		return
	}
	x.vecCache = out
	x.touchVecIdleLocked()
}

func (x *KnowledgeIndex) syncVecDocRemove(docID string) {
	x.vecMu.Lock()
	defer x.vecMu.Unlock()
	if !x.vecValid {
		return
	}
	old := x.vecCache
	out := old[:0]
	for _, e := range x.vecCache {
		if e.docID != docID {
			out = append(out, e)
		}
	}
	clear(old[len(out):])
	x.vecCache = out
	x.touchVecIdleLocked()
}

// RemoveBatch 在单个 SQLite 事务内批量删除文档并同步增量更新 vecCache。
func (x *KnowledgeIndex) RemoveBatch(ids []string) {
	if len(ids) == 0 {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed || x.db == nil {
		return
	}
	tx, err := x.db.Begin()
	if err != nil {
		return
	}
	for _, id := range ids {
		if _, err := tx.Exec(`DELETE FROM chunks_fts WHERE rowid IN (SELECT rowid FROM chunks WHERE doc_id = ?)`, id); err != nil {
			_ = tx.Rollback()
			return
		}
		if _, err := tx.Exec(`DELETE FROM docs WHERE id = ?`, id); err != nil {
			_ = tx.Rollback()
			return
		}
	}
	if err := tx.Commit(); err != nil {
		return
	}
	rm := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		rm[id] = struct{}{}
	}
	x.vecMu.Lock()
	if x.vecValid {
		old := x.vecCache
		out := old[:0]
		for _, e := range x.vecCache {
			if _, drop := rm[e.docID]; !drop {
				out = append(out, e)
			}
		}
		clear(old[len(out):])
		x.vecCache = out
		x.touchVecIdleLocked()
	}
	x.vecMu.Unlock()
}
