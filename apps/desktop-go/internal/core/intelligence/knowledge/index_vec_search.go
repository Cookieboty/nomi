package knowledge

import (
	"container/heap"
	"encoding/binary"
	"math"
	"sort"
	"strings"
)

func cosineVecBlob(a []float32, blob []byte) float64 {
	if len(a) == 0 || len(blob)%4 != 0 || len(blob)/4 != len(a) {
		return 0
	}
	n := len(a)
	var dot, na, nb float64
	for i := 0; i < n; i++ {
		x := float64(a[i])
		y := float64(math.Float32frombits(binary.LittleEndian.Uint32(blob[4*i:])))
		dot += x * y
		na += x * x
		nb += y * y
	}
	if na != 0 && nb != 0 {
		return dot / math.Sqrt(na*nb)
	}
	return 0
}

type vecCand struct {
	id    string
	score float64
	ord   int
}

type vecCandHeap []vecCand

func (h vecCandHeap) Len() int { return len(h) }
func (h vecCandHeap) Less(i, j int) bool {
	if h[i].score != h[j].score {
		return h[i].score < h[j].score
	}
	return h[i].ord > h[j].ord
}
func (h vecCandHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *vecCandHeap) Push(x any)   { *h = append(*h, x.(vecCand)) }
func (h *vecCandHeap) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	*h = old[:n-1]
	return x
}

func decodeVecBlob(blob []byte) ([]float32, float64) {
	n := len(blob) / 4
	if n == 0 {
		return nil, 0
	}
	vec := make([]float32, n)
	var sum float64
	for i := 0; i < n; i++ {
		v := math.Float32frombits(binary.LittleEndian.Uint32(blob[i*4:]))
		vec[i] = v
		f := float64(v)
		sum += f * f
	}
	return vec, math.Sqrt(sum)
}

func (x *KnowledgeIndex) ensureVecCacheLocked() ([]cachedVecEntry, bool) {
	x.vecMu.Lock()
	defer x.vecMu.Unlock()
	if x.vecValid {
		x.touchVecIdleLocked()
		return x.vecCache, true
	}
	if x.vecBudgetKnown && x.vecOverBudget {
		return nil, false
	}
	if !x.vecBudgetKnown {
		var payloadBytes int64
		if err := x.db.QueryRow(`SELECT COALESCE(SUM(length(vec)), 0) FROM chunks WHERE vec IS NOT NULL`).Scan(&payloadBytes); err != nil {
			return nil, false
		}
		x.vecBudgetKnown = true
		x.vecOverBudget = payloadBytes > vecCacheMaxBytes
		if x.vecOverBudget {
			resetVecCacheLocked(x)
			return nil, false
		}
	}
	rows, err := x.db.Query(
		`SELECT c.id, c.doc_id, d.source_id, d.embed_model, c.vec
		 FROM chunks c
		 JOIN docs d ON d.id = c.doc_id
		 WHERE c.vec IS NOT NULL
		 ORDER BY d.seq ASC, c.ord ASC`,
	)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	var entries []cachedVecEntry
	for rows.Next() {
		var id, docID, src, em string
		var blob []byte
		if err := rows.Scan(&id, &docID, &src, &em, &blob); err == nil && len(blob) >= 4 {
			vec, norm := decodeVecBlob(blob)
			if len(vec) > 0 && norm > 0 {
				entries = append(entries, cachedVecEntry{id: id, docID: docID, sourceID: src, embedModel: em, vec: vec, norm: norm})
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false
	}
	x.vecCache = entries
	x.vecValid = true
	x.touchVecIdleLocked()
	return entries, true
}

func (x *KnowledgeIndex) searchVecLocked(qv []float32, embedModel string, sourceIDs []string) []Scored {
	entries, cached := x.ensureVecCacheLocked()
	if !cached {
		return x.searchVecSQLLocked(qv, embedModel, sourceIDs)
	}
	if len(entries) == 0 || len(qv) == 0 {
		return []Scored{}
	}
	var srcSet map[string]bool
	if len(sourceIDs) > 0 {
		srcSet = make(map[string]bool, len(sourceIDs))
		for _, sid := range sourceIDs {
			srcSet[sid] = true
		}
	}
	var qSum float64
	for _, v := range qv {
		f := float64(v)
		qSum += f * f
	}
	qNorm := math.Sqrt(qSum)
	if qNorm == 0 {
		return []Scored{}
	}

	var top vecCandHeap
	ord := 0
	for i := range entries {
		e := &entries[i]
		if srcSet != nil && !srcSet[e.sourceID] {
			continue
		}
		if embedModel != "" && e.embedModel != embedModel {
			continue
		}
		if len(e.vec) == len(qv) {
			var dot float64
			for j, v := range qv {
				dot += float64(v) * float64(e.vec[j])
			}
			if sc := dot / (qNorm * e.norm); sc > 0.2 {
				if len(top) < 60 {
					heap.Push(&top, vecCand{id: e.id, score: sc, ord: ord})
				} else if sc > top[0].score {
					top[0] = vecCand{id: e.id, score: sc, ord: ord}
					heap.Fix(&top, 0)
				}
			}
		}
		ord++
	}
	sort.Slice(top, func(i, j int) bool {
		if top[i].score != top[j].score {
			return top[i].score > top[j].score
		}
		return top[i].ord < top[j].ord
	})
	out := make([]Scored, len(top))
	for i, c := range top {
		out[i] = Scored{ID: c.id, Score: c.score}
	}
	return out
}

func (x *KnowledgeIndex) searchVecSQLLocked(qv []float32, embedModel string, sourceIDs []string) []Scored {
	if len(qv) == 0 {
		return []Scored{}
	}
	var where strings.Builder
	where.WriteString("c.vec IS NOT NULL")
	var args []any
	if len(sourceIDs) > 0 {
		clause, sourceArgs := sourceClause("d", sourceIDs)
		where.WriteString(clause)
		args = append(args, sourceArgs...)
	}
	if embedModel != "" {
		where.WriteString(" AND d.embed_model = ?")
		args = append(args, embedModel)
	}
	rows, err := x.db.Query(
		`SELECT c.id, c.vec
		 FROM chunks c
		 JOIN docs d ON d.id = c.doc_id
		 WHERE `+where.String()+`
		 ORDER BY d.seq ASC, c.ord ASC`,
		args...,
	)
	if err != nil {
		return []Scored{}
	}
	defer rows.Close()
	var top vecCandHeap
	ord := 0
	for rows.Next() {
		var id string
		var blob []byte
		if err := rows.Scan(&id, &blob); err != nil {
			continue
		}
		if sc := cosineVecBlob(qv, blob); sc > 0.2 {
			if len(top) < 60 {
				heap.Push(&top, vecCand{id: id, score: sc, ord: ord})
			} else if sc > top[0].score {
				top[0] = vecCand{id: id, score: sc, ord: ord}
				heap.Fix(&top, 0)
			}
		}
		ord++
	}
	sort.Slice(top, func(i, j int) bool {
		if top[i].score != top[j].score {
			return top[i].score > top[j].score
		}
		return top[i].ord < top[j].ord
	})
	out := make([]Scored, len(top))
	for i, c := range top {
		out[i] = Scored{ID: c.id, Score: c.score}
	}
	return out
}
