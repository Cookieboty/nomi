package convstore

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// emptyShellGrace：空壳会话要放这么久才收。「新建 → 看一眼 → 关掉」留下的空行会一直堆在侧栏，
// 但刚建的空会话可能正是用户准备开口的那一个，所以给一个宽限期再收拾。
const emptyShellGrace = 24 * time.Hour

// GcResult 是启动清理的战果（只用来打日志 / 给测试断言）。
type GcResult struct {
	EmptyShells    []string `json:"emptyShells,omitempty"`
	OrphanPreviews []string `json:"orphanPreviews,omitempty"`
	StaleLocks     []string `json:"staleLocks,omitempty"`
}

// Empty：什么都没清
func (r GcResult) Empty() bool {
	return len(r.EmptyShells) == 0 && len(r.OrphanPreviews) == 0 && len(r.StaleLocks) == 0
}

// deletionFences 读出所有永久删除围栏。ok=false 表示围栏目录读不出来（权限 / IO）：
// 调用方拿到 false 就别做任何基于围栏的判断——拿不准的时候宁可不清理，也不能把永久删除作废。
func (s *Store) deletionFences() (map[string]bool, bool) {
	fences := map[string]bool{}
	ents, err := os.ReadDir(filepath.Join(s.dir, deletedDir))
	if os.IsNotExist(err) {
		return fences, true
	}
	if err != nil {
		return nil, false
	}
	for _, de := range ents {
		id := strings.TrimSuffix(de.Name(), ".json")
		if de.IsDir() || !ValidID(id) {
			continue
		}
		fences[id] = true
	}
	return fences, true
}

// GC 启动时跑一次，只清"确定没有内容"的垃圾，从不删有消息的会话：
//
//   - 空壳会话：0 条消息、没有挂 CLI 标签（没有 tabId）、不是当前 / 最近的会话、建了超过
//     emptyShellGrace——点开就关留下的"新对话"，会一直堆在侧栏。
//   - 没有归属的预览：索引里没有、也没有消息文件 / detached 记录 / 删除围栏。
//   - 死掉的 per-会话锁文件：会话已经不在了（索引、managed 快照、消息文件、detached 全无）。
//
// 明确不碰的：有消息的会话、永久删除的围栏（那是"不许复活"的凭据）、CLI 标签壳（有 tabId，
// 正文在 harness/tabs 里）、detached 记录，以及历史上的孤儿消息文件——它们没有索引行也没有围栏，
// 按约定「不算存在」，但内容原样留着不猜（不收养、也不删）。
func (s *Store) GC(now time.Time) (GcResult, error) {
	var res GcResult
	done, err := s.lockStore()
	if err != nil {
		return res, err
	}
	defer done()
	if err := s.load(); err != nil {
		return res, err
	}
	fences, ok := s.deletionFences()
	if !ok {
		return res, nil // 围栏读不准：这轮什么都不清
	}

	// 1. 空壳会话：先改索引（与 Delete 一样，先索引后文件），失败就整轮回滚。
	kept := make([]entry, 0, len(s.doc.Conversations))
	var gone []string
	for _, e := range s.doc.Conversations {
		if s.isEmptyShellLocked(now, e, fences) {
			gone = append(gone, metaID(e.Meta))
			continue
		}
		kept = append(kept, e)
	}
	if len(gone) > 0 {
		prev := s.doc.Conversations
		s.doc.Conversations = kept
		if err := s.writeIndex(); err != nil {
			s.doc.Conversations = prev
			return res, err
		}
		s.reindex()
		for _, id := range gone {
			delete(s.previews, id)
			if err := os.Remove(s.msgPath(id)); err != nil && !os.IsNotExist(err) {
				log.Printf("[convstore] gc: removing empty %s messages failed: %v", id, err)
			}
		}
		if err := s.writePreviews(); err != nil {
			return res, err
		}
		res.EmptyShells = gone
	}

	// 2. 没有归属的预览。有消息文件的（历史孤儿）不算无归属：内容留着，只是不在列表里。
	previewsChanged := false
	for _, id := range sortedKeys(s.previews) {
		if !ValidID(id) {
			delete(s.previews, id)
			previewsChanged = true
			continue
		}
		if s.previewOwnerLocked(id, fences) {
			continue
		}
		delete(s.previews, id)
		res.OrphanPreviews = append(res.OrphanPreviews, id)
		previewsChanged = true
	}
	if previewsChanged {
		if err := s.writePreviews(); err != nil {
			return res, err
		}
	}

	// 3. 死掉的 per-会话锁文件（managed-v2/<id>.lock）
	res.StaleLocks = s.sweepStaleLocksLocked()
	return res, nil
}

// previewOwnerLocked：这条预览还有主吗（索引行 / managed 快照 / detached 记录 / 待删围栏都算）。
func (s *Store) previewOwnerLocked(id string, fences map[string]bool) bool {
	if _, ok := s.pos[id]; ok {
		return true
	}
	if fences[id] {
		return true
	}
	// 有消息文件就不算无主：那是历史上的孤儿（只是不在列表里），内容留着，预览也留着。
	for _, p := range []string{s.msgPath(id), s.managedPath(id), filepath.Join(s.dir, "detached", id+".json")} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

func (s *Store) sweepStaleLocksLocked() []string {
	dir := filepath.Join(s.dir, "managed-v2")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var removed []string
	for _, de := range ents {
		name := de.Name()
		id, ok := strings.CutSuffix(name, ".lock")
		if !ok || de.IsDir() || !ValidID(id) {
			continue
		}
		if _, inIndex := s.pos[id]; inIndex {
			continue
		}
		alive := false
		for _, p := range []string{s.managedPath(id), s.msgPath(id), filepath.Join(s.dir, "detached", id+".json")} {
			if _, err := os.Stat(p); err == nil {
				alive = true
				break
			}
		}
		if alive {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			log.Printf("[convstore] gc: removing stale lock %s failed: %v", name, err)
			continue
		}
		removed = append(removed, id)
	}
	return removed
}

// isEmptyShellLocked：这个索引行是不是一个可以收掉的空壳（判据见 GC）。
func (s *Store) isEmptyShellLocked(now time.Time, e entry, fences map[string]bool) bool {
	id := metaID(e.Meta)
	if id == "" || fences[id] {
		return false
	}
	if s.doc.Current == id || s.doc.LastNomi == id {
		return false
	}
	if e.Count != 0 {
		return false
	}
	if fi, err := os.Stat(s.msgPath(id)); err == nil && fi.Size() > 0 {
		return false
	}
	if _, err := os.Stat(s.managedPath(id)); err == nil {
		return false
	}
	// CLI 标签壳：正文在 harness/tabs，0 条消息是正常的，不能当空壳收掉
	var m nativeMeta
	if json.Unmarshal(e.Meta, &m) == nil && m.Tab != "" {
		return false
	}
	created := createdAtMillis(e.Meta)
	if created <= 0 {
		return false // 不知道建了多久就不动
	}
	return created < now.Add(-emptyShellGrace).UnixMilli()
}

func createdAtMillis(meta json.RawMessage) int64 {
	var m struct {
		CreatedAt float64 `json:"createdAt"`
	}
	if json.Unmarshal(meta, &m) != nil {
		return 0
	}
	return int64(m.CreatedAt)
}

// reportOrphanMessagesLocked：围着"消息文件在，但索引行和删除围栏都没有"的会话报一行日志。
// 这类文件按既有约定就是不存在（见 TestIndexConsistency），这里既不收养也不删——
// 但也不能再悄无声息：以前索引丢行时磁盘上一点痕迹都没有，只能靠事后数文件才发现。
func (s *Store) reportOrphanMessagesLocked() {
	ents, err := os.ReadDir(filepath.Join(s.dir, messagesDir))
	if err != nil {
		return
	}
	fences, ok := s.deletionFences()
	if !ok {
		return
	}
	var orphans []string
	for _, de := range ents {
		id, cut := strings.CutSuffix(de.Name(), ".jsonl")
		if !cut || de.IsDir() || !ValidID(id) {
			continue
		}
		if _, inIndex := s.pos[id]; inIndex {
			continue
		}
		if fences[id] {
			continue
		}
		if _, err := os.Stat(s.managedPath(id)); err == nil {
			continue // managed 快照自己就是一份列表项，不算孤儿
		}
		if fi, err := de.Info(); err != nil || fi.Size() == 0 {
			continue
		}
		orphans = append(orphans, id)
	}
	if len(orphans) == 0 {
		return
	}
	sort.Strings(orphans)
	shown := orphans
	if len(shown) > 5 {
		shown = shown[:5]
	}
	log.Printf("[convstore] %d message file(s) have no index row and no deletion fence (kept as-is): %s",
		len(orphans), strings.Join(shown, ", "))
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
