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
	// Drop the slice header without clearing the backing array so concurrent
	// readers holding an earlier snapshot can finish safely.
	x.vecCache = nil
	x.vecValid = false
	x.vecTouchGen++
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
	x.vecTouchGen++
	gen := x.vecTouchGen
	if x.vecTimer != nil {
		x.vecTimer.Stop()
	}
	x.vecTimer = time.AfterFunc(vecCacheIdleTTL, func() {
		x.vecMu.Lock()
		if x.vecTouchGen == gen {
			resetVecCacheLocked(x)
		}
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
		x.vecBudgetKnown = false
		x.vecOverBudget = false
		return
	}
	inserted := make([]cachedVecEntry, 0, len(d.Chunks))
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
		inserted = append(inserted, cachedVecEntry{
			id:         c.ID,
			docID:      d.ID,
			sourceID:   d.SourceID,
			embedModel: d.EmbedModel,
			vec:        cp,
			norm:       norm,
		})
	}
	// Copy-on-write so concurrent Search readers keep an immutable snapshot,
	// and keep the updated doc at its original position to preserve ORDER BY d.seq ASC, c.ord ASC.
	out := make([]cachedVecEntry, 0, len(x.vecCache)+len(inserted))
	placed := false
	for _, e := range x.vecCache {
		if e.docID == d.ID {
			if !placed {
				out = append(out, inserted...)
				placed = true
			}
			continue
		}
		out = append(out, e)
	}
	if !placed {
		out = append(out, inserted...)
	}
	if cachedVecBytes(out) > vecCacheMaxBytes {
		x.vecBudgetKnown = true
		x.vecOverBudget = true
		resetVecCacheLocked(x)
		return
	}
	x.vecBudgetKnown = true
	x.vecOverBudget = false
	x.vecCache = out
	x.touchVecIdleLocked()
}

func (x *KnowledgeIndex) syncVecDocRemove(docID string) {
	x.vecMu.Lock()
	defer x.vecMu.Unlock()
	if !x.vecValid {
		x.vecBudgetKnown = false
		x.vecOverBudget = false
		return
	}
	out := make([]cachedVecEntry, 0, len(x.vecCache))
	for _, e := range x.vecCache {
		if e.docID != docID {
			out = append(out, e)
		}
	}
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
	delFTS, err := tx.Prepare(`DELETE FROM chunks_fts WHERE rowid IN (SELECT rowid FROM chunks WHERE doc_id = ?)`)
	if err != nil {
		_ = tx.Rollback()
		return
	}
	defer delFTS.Close()
	delDoc, err := tx.Prepare(`DELETE FROM docs WHERE id = ?`)
	if err != nil {
		_ = tx.Rollback()
		return
	}
	defer delDoc.Close()
	for _, id := range ids {
		if _, err := delFTS.Exec(id); err != nil {
			_ = tx.Rollback()
			return
		}
		if _, err := delDoc.Exec(id); err != nil {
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
		out := make([]cachedVecEntry, 0, len(x.vecCache))
		for _, e := range x.vecCache {
			if _, drop := rm[e.docID]; !drop {
				out = append(out, e)
			}
		}
		x.vecCache = out
		x.touchVecIdleLocked()
	} else {
		x.vecBudgetKnown = false
		x.vecOverBudget = false
	}
	x.vecMu.Unlock()
}
