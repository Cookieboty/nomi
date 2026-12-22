package knowledge

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
)

func TestSQLiteIndexCRUDAndHybridSearch(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "index.db")
	idx := NewIndex(dbPath)
	t.Cleanup(func() { _ = idx.Close() })

	// 1. 写入中英文混合文档 + 向量
	d1 := &DocRec{
		ID:         "d1",
		SourceID:   "s1",
		Path:       "/docs/arch.md",
		Title:      "架构指南",
		Ext:        ".md",
		Mtime:      1001.5,
		Size:       128,
		IndexedAt:  1000,
		Status:     "ok",
		EmbedModel: "p1:m1",
		Chunks: []*ChunkRec{
			{ID: "d1:0", Text: "Go 内核通过 SQLite WAL 存储知识库分块和 foo_bar 标识符", Page: 1, Offset: 0, Vec: VecToB64([]float32{1, 0, 0})},
			{ID: "d1:1", Text: "第二段关于 SQLite 事务一致性和锁控制", Page: 2, Offset: 50, Vec: VecToB64([]float32{0.9, 0.1, 0})},
			{ID: "d1:2", Text: "第三段也提到了 SQLite 全文索引", Page: 3, Offset: 100, Vec: VecToB64([]float32{0.8, 0.2, 0})},
		},
	}
	d2 := &DocRec{
		ID:         "d2",
		SourceID:   "s2",
		Path:       "/docs/other.md",
		Title:      "其它来源",
		Ext:        ".md",
		Mtime:      1002.5,
		Size:       64,
		IndexedAt:  1001,
		Status:     "error",
		Error:      "parse failed",
		EmbedModel: "p1:m2",
		Chunks: []*ChunkRec{
			{ID: "d2:0", Text: "SQLite 在另一个模型和另一个来源下的记录", Offset: 0, Vec: VecToB64([]float32{1, 0, 0})},
		},
	}
	idx.Put(d1)
	idx.Put(d2)

	// List / BySource 轻量元数据不含分块正文但保留 ChunkCount
	list := idx.List()
	if len(list) != 2 || list[0].ID != "d1" || list[0].ChunkCount != 3 || len(list[0].Chunks) != 0 {
		t.Fatalf("unexpected List result: %+v", list)
	}
	got, ok := idx.Get("d1")
	if !ok || len(got.Chunks) != 3 || got.Chunks[0].Vec == "" {
		t.Fatalf("unexpected Get result: %+v ok=%v", got, ok)
	}
	st := idx.Stats()
	if st.Docs != 2 || st.Chunks != 4 || st.Vectors != 4 || st.Errors != 1 {
		t.Fatalf("unexpected Stats: %+v", st)
	}

	// 单文档 MaxPerDoc=2 限流 + 下划线标识符精确命中
	hits := idx.Search("foo_bar SQLite", SearchOpts{
		Limit:      10,
		QueryVec:   []float32{1, 0, 0},
		EmbedModel: "p1:m1",
		SourceIDs:  []string{"s1"},
		HasSources: true,
		MaxPerDoc:  2,
	})
	if len(hits) != 2 {
		t.Fatalf("expected 2 hits (MaxPerDoc=2), got %d: %+v", len(hits), hits)
	}
	if hits[0].DocID != "d1" || hits[0].ChunkID != "d1:0" {
		t.Fatalf("expected d1:0 ranked first, got %+v", hits)
	}

	// 中文分词检索 + HasSources 空允许列表返回空
	zhHits := idx.Search("内核存储", SearchOpts{Limit: 5, SourceIDs: []string{"s1"}, HasSources: true})
	if len(zhHits) == 0 || zhHits[0].ChunkID != "d1:0" {
		t.Fatalf("expected Chinese FTS5 hit d1:0, got %+v", zhHits)
	}
	emptyHits := idx.Search("SQLite", SearchOpts{Limit: 5, SourceIDs: []string{}, HasSources: true})
	if len(emptyHits) != 0 {
		t.Fatalf("expected empty hits when SourceIDs is empty with HasSources=true, got %+v", emptyHits)
	}

	// 删除来源清理
	if removed := idx.RemoveSource("s1"); removed != 1 {
		t.Fatalf("expected 1 removed for s1, got %d", removed)
	}
	if len(idx.Search("foo_bar", SearchOpts{Limit: 5})) != 0 {
		t.Fatal("expected FTS entries removed after RemoveSource")
	}

	// 关库后重新打开持久化验证
	if err := idx.Close(); err != nil {
		t.Fatal(err)
	}
	idx2 := NewIndex(dbPath)
	t.Cleanup(func() { _ = idx2.Close() })
	if len(idx2.List()) != 1 || idx2.List()[0].ID != "d2" {
		t.Fatalf("expected d2 persisted across reopen, got %+v", idx2.List())
	}
}

func TestVectorCacheClearsRemovedEntriesAndSupportsReplacement(t *testing.T) {
	idx := NewIndex("")
	t.Cleanup(func() { _ = idx.Close() })
	put := func(id string, chunks int) {
		d := &DocRec{ID: id, SourceID: id, EmbedModel: "m", Status: "ok"}
		for i := 0; i < chunks; i++ {
			d.Chunks = append(d.Chunks, &ChunkRec{
				ID:      id + ":" + string(rune('0'+i)),
				Text:    "vector cache",
				decoded: []float32{1, 0},
			})
		}
		idx.Put(d)
	}
	put("d1", 1)
	put("d2", 1)
	_ = idx.Search("", SearchOpts{QueryVec: []float32{1, 0}, EmbedModel: "m"})
	if !idx.vecValid || len(idx.vecCache) != 2 {
		t.Fatalf("expected two cached vectors, valid=%v len=%d", idx.vecValid, len(idx.vecCache))
	}
	var seqBefore int64
	if err := idx.db.QueryRow("SELECT seq FROM docs WHERE id = ?", "d1").Scan(&seqBefore); err != nil {
		t.Fatal(err)
	}
	put("d1", 2)
	if len(idx.vecCache) != 3 {
		t.Fatalf("replacement should refresh cache, got %d entries", len(idx.vecCache))
	}
	var seqAfter int64
	if err := idx.db.QueryRow("SELECT seq FROM docs WHERE id = ?", "d1").Scan(&seqAfter); err != nil {
		t.Fatal(err)
	}
	if seqAfter != seqBefore {
		t.Fatalf("updating a document changed seq from %d to %d", seqBefore, seqAfter)
	}
	idx.Remove("d1")
	for _, entry := range idx.vecCache[:cap(idx.vecCache)] {
		if entry.docID == "d1" || entry.vec != nil && entry.docID == "d1" {
			t.Fatalf("removed document remains referenced in vector cache: %+v", entry)
		}
	}
}

func TestVectorCacheRemembersOverBudgetDecisionUntilMutation(t *testing.T) {
	idx := NewIndex("")
	t.Cleanup(func() { _ = idx.Close() })
	idx.vecMu.Lock()
	idx.vecBudgetKnown = true
	idx.vecOverBudget = true
	idx.vecValid = false
	idx.vecMu.Unlock()
	entries, cached := idx.ensureVecCacheLocked()
	if cached || entries != nil {
		t.Fatalf("over-budget cache should stay disabled, cached=%v entries=%v", cached, entries)
	}
	idx.Put(&DocRec{ID: "d1", SourceID: "s1", Status: "ok"})
	idx.vecMu.Lock()
	known, over := idx.vecBudgetKnown, idx.vecOverBudget
	idx.vecMu.Unlock()
	if known || over {
		t.Fatalf("mutation must invalidate the cached budget decision, known=%v over=%v", known, over)
	}
	idx.vecMu.Lock()
	idx.vecBudgetKnown = true
	idx.vecOverBudget = true
	idx.vecValid = false
	idx.vecMu.Unlock()
	idx.RemoveBatch([]string{"d1"})
	idx.vecMu.Lock()
	known, over = idx.vecBudgetKnown, idx.vecOverBudget
	idx.vecMu.Unlock()
	if known || over {
		t.Fatalf("RemoveBatch must invalidate the cached budget decision, known=%v over=%v", known, over)
	}
}

func TestLegacyJSONMigrationAndServiceDispose(t *testing.T) {
	root := t.TempDir()
	legacyPath := filepath.Join(root, "index.json")
	payload := map[string]any{
		"v": 1,
		"docs": []any{
			map[string]any{
				"id":         "leg1",
				"sourceId":   "src1",
				"path":       "/kb/readme.txt",
				"title":      "readme.txt",
				"ext":        ".txt",
				"mtime":      1234.0,
				"size":       42,
				"indexedAt":  999,
				"status":     "ok",
				"embedModel": "p:e",
				"chunks": []any{
					map[string]any{
						"id":     "leg1:0",
						"text":   "迁移自旧版 index.json 的重要内容",
						"offset": 0,
						"vec":    VecToB64([]float32{0.6, 0.8}),
					},
				},
			},
		},
	}
	b, _ := json.Marshal(payload)
	if err := os.WriteFile(legacyPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	// 残留 .tmp 应一并清理
	_ = os.WriteFile(legacyPath+".tmp", []byte("stale"), 0o600)
	// settings.json 带上 src1
	sb, _ := json.Marshal(KbSettings{
		Sources: []KbSource{{ID: "src1", Kind: "folder", Path: "/kb", Enabled: true}},
		TopK:    6,
	})
	if err := os.WriteFile(filepath.Join(root, "settings.json"), sb, 0o600); err != nil {
		t.Fatal(err)
	}

	svc := New(Deps{
		Root:    root,
		Desktop: &deps.NoopDesktop{B: &deps.FakeBroker{Allowed: []string{"/kb"}}},
	})
	// 验证 State() 和 Docs() 正确读出迁移后的分块数
	st := svc.State()
	if st.Stats.Docs != 1 || st.Stats.Chunks != 1 || st.Stats.Vectors != 1 {
		t.Fatalf("unexpected migrated stats: %+v", st.Stats)
	}
	if len(st.Sources) != 1 || st.Sources[0].Chunks != 1 {
		t.Fatalf("unexpected migrated source chunks count: %+v", st.Sources)
	}
	rows := svc.Docs("src1", "")
	if len(rows) != 1 || rows[0].Chunks != 1 || !rows[0].Vectors {
		t.Fatalf("unexpected Docs rows: %+v", rows)
	}
	res := svc.Search(context.Background(), "重要内容", 5)
	if len(res.Hits) != 1 || res.Hits[0].ChunkID != "leg1:0" {
		t.Fatalf("expected search hit after migration, got %+v", res)
	}
	if _, err := os.Stat(legacyPath + ".bak"); err != nil {
		t.Fatalf("expected legacy json renamed to .bak: %v", err)
	}
	if _, err := os.Stat(legacyPath + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("expected stale .tmp removed")
	}

	svc.Dispose()

	// 再次重启幂等性检查
	svc2 := New(Deps{Root: root, Desktop: &deps.NoopDesktop{B: &deps.FakeBroker{Allowed: []string{"/kb"}}}})
	if svc2.State().Stats.Docs != 1 {
		t.Fatalf("expected idempotent restart, got %+v", svc2.State().Stats)
	}
	svc2.Dispose()
}

func TestMemoryIndexSingleDocBM25(t *testing.T) {
	idx := NewIndex("")
	defer idx.Close()
	idx.Put(&DocRec{
		ID:       "only1",
		SourceID: "s",
		Path:     "/a.md",
		Title:    "部署指南",
		Status:   "ok",
		Chunks:   []*ChunkRec{{ID: "only1:0", Text: "使用 sqlite wal 模式"}},
	})
	hits := idx.Search("sqlite", SearchOpts{Limit: 3})
	if len(hits) != 1 || hits[0].Score <= 0 {
		t.Fatalf("expected positive score for single-doc FTS5 hit, got %+v", hits)
	}
}

func TestGetMetaAndFTSRowidV2Migration(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "index.db")
	db, err := sql.Open("sqlite", sqliteFileURI(dbPath)+"?_foreign_keys=on&_txlock=immediate")
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	legacyStmts := []string{
		`CREATE TABLE meta (k TEXT PRIMARY KEY, v TEXT NOT NULL)`,
		`CREATE TABLE docs (
			seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT UNIQUE NOT NULL, source_id TEXT NOT NULL,
			path TEXT NOT NULL, title TEXT NOT NULL, ext TEXT NOT NULL, mtime REAL NOT NULL,
			size INTEGER NOT NULL, indexed_at INTEGER NOT NULL, status TEXT NOT NULL,
			error TEXT NOT NULL DEFAULT '', ocr INTEGER NOT NULL DEFAULT 0,
			embed_model TEXT NOT NULL DEFAULT '', chunk_count INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE chunks (
			id TEXT PRIMARY KEY, doc_id TEXT NOT NULL REFERENCES docs(id) ON DELETE CASCADE,
			ord INTEGER NOT NULL, text TEXT NOT NULL, page INTEGER NOT NULL DEFAULT 0,
			offset INTEGER NOT NULL DEFAULT 0, vec BLOB
		)`,
		`CREATE VIRTUAL TABLE chunks_fts USING fts5(chunk_id UNINDEXED, tokens, tokenize="unicode61 tokenchars '_'")`,
		`INSERT INTO docs(id, source_id, path, title, ext, mtime, size, indexed_at, status, embed_model, chunk_count)
		 VALUES('d1', 's1', '/kb/a.md', '迁移测试', '.md', 100, 10, 100, 'ok', 'm1', 1)`,
		`INSERT INTO chunks(id, doc_id, ord, text) VALUES('d1:0', 'd1', 0, '旧版 UNINDEXED 迁移验证文本')`,
		`INSERT INTO chunks_fts(chunk_id, tokens) VALUES('d1:0', '` + strings.Join(Tokenize("迁移测试\n旧版 UNINDEXED 迁移验证文本"), " ") + `')`,
	}
	for _, s := range legacyStmts {
		if _, err := db.Exec(s); err != nil {
			_ = db.Close()
			t.Fatalf("exec legacy sql failed: %v", err)
		}
	}
	_ = db.Close()

	idx := NewIndex(dbPath)
	defer idx.Close()

	meta, ok := idx.GetMeta("d1")
	if !ok || meta.Mtime != 100 || meta.EmbedModel != "m1" || meta.ChunkCount != 1 || len(meta.Chunks) != 0 {
		t.Fatalf("unexpected GetMeta result: %+v ok=%v", meta, ok)
	}
	hits := idx.Search("迁移验证", SearchOpts{Limit: 5})
	if len(hits) != 1 || hits[0].ChunkID != "d1:0" {
		t.Fatalf("expected migrated hit d1:0, got %+v", hits)
	}
	idx.Remove("d1")
	if after := idx.Search("迁移验证", SearchOpts{Limit: 5}); len(after) != 0 {
		t.Fatalf("expected 0 hits after Remove, got %+v", after)
	}
}
