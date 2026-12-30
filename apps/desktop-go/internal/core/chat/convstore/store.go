// Package convstore 是对话窗口（Nomi 对话、CLI 标签的侧栏镜像）的会话存储。
//
// 布局（userData/conversations/）：
//
//	index.json            元信息列表（视图的 ChatSession 去掉 messages，原样保存）+ 每个会话的条数 +
//	                      当前会话 / 最近的 Nomi 会话 + 是否已从视图旧的 localStorage 导入
//	migrated.json         「已导入」标记的另一份（索引坏了也不会再导一次旧数据）
//	previews.json         { id: 第一条用户消息的前 300 字 }（侧栏搜索用，只在变了时重写）
//	messages/<id>.jsonl   一行一条消息（视图的 ChatMessage，内核不解析，原样保存）
//
// 追加只往 jsonl 末尾写，不重写整份；整份替换（编辑重发、清空、分叉、裁掉最旧的）、索引与预览都是
// 原子写（临时文件 + rename，0600）。内存里只有索引与预览，消息按需从文件读。
//
// 崩溃安全：先写消息文件再写索引（新建 / 导入），先写索引再删消息文件（删除）；没进索引的消息文件
// 当作不存在。追加写了一半的最后一行读的时候跳过，下一次追加前先补一个换行，不会和新消息粘在一起。
//
// 索引坏了（不是 JSON）或不见了、但还有消息文件：坏文件挪到一边，按 messages/*.jsonl 重建索引
// （元信息按消息补，标成 recovered）。「已导入」另存一份（migrated.json），索引重建后视图也不会再从
// 旧 localStorage 导一遍（导了也不覆盖已有的 id）。
// 索引读不出来（权限 / IO 错误）时所有调用都报错、不当作空，免得下一次写把它覆盖掉。
package convstore

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

// Dir 是 userData 下的目录名
const Dir = "conversations"

const (
	indexFile    = "index.json"
	previewsFile = "previews.json"
	migratedFile = "migrated.json"
	messagesDir  = "messages"
	// deletedDir：删除围栏目录（每个被永久删除的会话留一个 <id>.json）
	deletedDir   = "deleted"
	importSuffix = ".import"
	// 一行消息的上限（含图片缩略图的消息也远小于它）；超过的行读的时候跳过
	maxLineBytes = 32 << 20
)

var (
	// ErrNotFound：索引里没有这个会话
	ErrNotFound = errors.New("conversation not found")
	// ErrBadID：会话 id 不合法（也是文件名，只认字母、数字、_、-）
	ErrBadID = errors.New("invalid conversation id")
	// ErrBadMessage：消息 / 元信息不是 JSON 对象
	ErrBadMessage = errors.New("message must be a JSON object")
)

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// Windows 的保留设备名（加了扩展名也不能当文件名）
var reserved = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}

// ValidID：会话 id 能不能当文件名（与契约 packages/contract 的 isValidConversationId 一致）
func ValidID(id string) bool {
	if !idRe.MatchString(id) {
		return false
	}
	u := strings.ToUpper(id)
	if reserved[u] {
		return false
	}
	if len(u) == 4 && (strings.HasPrefix(u, "COM") || strings.HasPrefix(u, "LPT")) && u[3] >= '0' && u[3] <= '9' {
		return false
	}
	return true
}

type entry struct {
	Meta  json.RawMessage `json:"meta"`
	Count int             `json:"count"`
}

type migratedMark struct {
	At    int64 `json:"at"`
	Count int   `json:"count"`
}

type indexDoc struct {
	Version       int           `json:"version"`
	Current       string        `json:"current,omitempty"`
	LastNomi      string        `json:"lastNomi,omitempty"`
	Migrated      *migratedMark `json:"migrated,omitempty"`
	Conversations []entry       `json:"conversations"`
}

// State 是 conversations.state 的返回值
type State struct {
	Conversations  []json.RawMessage `json:"conversations"`
	Managed        []string          `json:"managed,omitempty"`
	CorruptManaged []string          `json:"corruptManaged,omitempty"`
	Previews       map[string]string `json:"previews"`
	Counts         map[string]int    `json:"counts"`
	Current        string            `json:"current,omitempty"`
	LastNomi       string            `json:"lastNomi,omitempty"`
	Migrated       bool              `json:"migrated"`
}

type stateCall struct {
	done chan struct{}
	st   State
	err  error
}

// Store：并发安全（一把锁，所有文件操作在锁内做）
type Store struct {
	opMu       sync.Mutex
	operations map[string]map[*context.CancelFunc]bool
	assets     *convassets.Store
	dir        string
	now        func() time.Time

	stateFlightMu sync.Mutex
	stateFlight   *stateCall

	mu         sync.Mutex
	loaded     bool
	lastDiskFP string
	// locked：本次 load 是否在写锁里（只有写锁里才允许顺手修索引、落盘）
	locked             bool
	doc                indexDoc
	pos                map[string]int // id → doc.Conversations 下标
	previews           map[string]string
	managedCache       map[string]managedSummary // managedPath → 投影摘要缓存（受 s.mu 保护）
	summaryCacheLoaded bool
	damagedLogged      map[string]string // managedPath → 已记日志的坏文件指纹（受 s.mu 保护）
	// writeFile：索引的原子写（测试里换成会失败的）
	writeFile func(path string, b []byte) error
}

func New(userData string) *Store {
	return &Store{assets: convassets.New(userData), dir: filepath.Join(userData, Dir), now: time.Now, writeFile: utils.WritePrivateFileAtomic}
}

func (s *Store) msgPath(id string) string {
	return filepath.Join(s.dir, messagesDir, id+".jsonl")
}

// load 懒加载索引与预览。索引不是 JSON：挪到一边、从消息文件重建；索引不在但有消息文件：同样重建。
// 读不出来（不是「不存在」）时报错，下次调用再试（不当作空，免得覆盖）。
func (s *Store) load() error {
	if s.loaded {
		return nil
	}
	doc := indexDoc{Version: 1}
	rebuild := false
	b, err := os.ReadFile(filepath.Join(s.dir, indexFile))
	switch {
	case err == nil:
		var d indexDoc
		if json.Unmarshal(b, &d) == nil {
			doc = d
			doc.Version = 1
		} else {
			if err := s.setAside(indexFile); err != nil {
				return err
			}
			rebuild = true
		}
	case os.IsNotExist(err):
		rebuild = true
	default:
		return err
	}
	previews := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(s.dir, previewsFile)); err == nil {
		_ = json.Unmarshal(b, &previews)
		if previews == nil {
			previews = map[string]string{}
		}
	}
	s.doc, s.previews = doc, previews
	// 「已导入」以另一份标记为准（索引重建后也还在）：不会再从旧 localStorage 导一遍；
	// 没导完就中断的（没有标记）下次照常续导，导入不覆盖已有的 id
	if s.doc.Migrated == nil {
		if b, err := os.ReadFile(filepath.Join(s.dir, migratedFile)); err == nil {
			var m migratedMark
			if json.Unmarshal(b, &m) == nil {
				s.doc.Migrated = &m
			}
		}
	} else if _, err := os.Stat(filepath.Join(s.dir, migratedFile)); os.IsNotExist(err) {
		_ = s.writeMigratedMark() // 补上另一份标记（只有索引里那份的数据）
	}
	if rebuild {
		n, err := s.rebuildFromMessages()
		if err != nil {
			return err
		}
		if n > 0 {
			if err := s.writeIndex(); err != nil {
				return err
			}
		}
	}
	// 去掉坏行（没有合法 id 的）与重复 id。丢掉的都要留一行日志：索引行没了就无法从界面
	// 再找到这个会话（消息文件还在，但按约定不再算存在），静默丢行等于静默丢会话。
	kept := s.doc.Conversations[:0]
	s.pos = map[string]int{}
	for _, e := range s.doc.Conversations {
		id := metaID(e.Meta)
		if !ValidID(id) {
			log.Printf("[convstore] dropping index row without a usable id: %.160s", strings.TrimSpace(string(e.Meta)))
			continue
		}
		if prev, dup := s.pos[id]; dup {
			// 同一个 id 出现多次：留条数多的那一行，别把聊过的内容换成空壳
			if e.Count > kept[prev].Count {
				kept[prev] = e
			}
			log.Printf("[convstore] dropped duplicate index row for %s", id)
			continue
		}
		s.pos[id] = len(kept)
		kept = append(kept, e)
	}
	s.doc.Conversations = kept
	s.loaded = true
	s.lastDiskFP = s.diskFingerprint()
	// 有写锁就以围栏为准修一遍索引（见 healLocked），修了才落盘。
	// 读接口也走同一把锁，所以启动后第一次 state 就会把索引校正过来。
	if s.locked && s.healLocked() {
		if err := s.writePreviews(); err != nil {
			return err
		}
		if err := s.writeIndex(); err != nil {
			return err
		}
	}
	return nil
}

// healLocked 以围栏为准修索引（只在持写锁时调用，返回是否有改动）：
// 有删除围栏的 id 一律从索引里去掉 —— 旧快照 / 另一个 Store 实例 / 旧写入者把行写回来的，
// 下次加载再被去掉，永久删除的会话不会在重启后复活。
// 反过来不会“收养”没进索引的消息文件：没进索引就是不存在（见 TestIndexConsistency），
// 删除是先改索引再删消息文件，孤儿文件可能正是删除没跑完的残留，捧回来等于把删掉的会话变回去。
func (s *Store) healLocked() bool {
	fences, ok := s.deletionFences()
	if !ok {
		return false // 围栏目录读不出来：这轮不修，别拿不准的判断去删索引行
	}
	changed := false
	kept := make([]entry, 0, len(s.doc.Conversations))
	pos := map[string]int{}
	for _, e := range s.doc.Conversations {
		id := metaID(e.Meta)
		if fences[id] {
			changed = true
			log.Printf("[convstore] dropping fenced conversation %s from index", id)
			delete(s.previews, id)
			continue
		}
		if _, dup := pos[id]; dup {
			changed = true
			continue
		}
		pos[id] = len(kept)
		kept = append(kept, e)
	}
	s.doc.Conversations, s.pos = kept, pos
	if s.doc.Current != "" && fences[s.doc.Current] {
		s.doc.Current = ""
		changed = true
	}
	if s.doc.LastNomi != "" && fences[s.doc.LastNomi] {
		s.doc.LastNomi = ""
		changed = true
	}
	if changed {
		log.Printf("[convstore] index healed against %d deletion fence(s)", len(fences))
	}
	return changed
}

// Heal 启动时调一次：持写锁把索引按围栏校正一遍（详见 healLocked），
// 不依赖“启动后有写入/读索引”才修，删掉的会话重启后不会再回到列表里。
// 顺手把“消息文件在、索引行和围栏都没有”的会话报一次日志（不收养也不删）。
func (s *Store) Heal() error {
	done, err := s.lockStore()
	if err != nil {
		return err
	}
	defer done()
	if err := s.load(); err != nil {
		return err
	}
	s.reportOrphanMessagesLocked()
	return nil
}

// setAside 把坏文件挪开（不覆盖之前挪开的）
func (s *Store) setAside(name string) error {
	src := filepath.Join(s.dir, name)
	dst := src + ".corrupt"
	if _, err := os.Stat(dst); err == nil {
		dst = fmt.Sprintf("%s.corrupt-%d", src, s.now().UnixMilli())
	}
	return os.Rename(src, dst)
}

// rebuildFromMessages 按 messages/*.jsonl 重建索引（索引坏了 / 丢了）。返回有几个消息文件（含空的）；
// 只有消息的会话进索引，元信息按消息补（名字取第一条用户消息，时间取消息的时间戳），标 recovered。
func (s *Store) rebuildFromMessages() (int, error) {
	ents, err := os.ReadDir(filepath.Join(s.dir, messagesDir))
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	type found struct {
		e       entry
		created int64
	}
	var list []found
	files := 0
	for _, de := range ents {
		name := de.Name()
		id, ok := strings.CutSuffix(name, ".jsonl")
		if !ok || de.IsDir() || !ValidID(id) {
			continue
		}
		if err := s.notDeleted(id); err != nil {
			if errors.Is(err, ErrDeleted) {
				continue
			}
			return 0, err
		}
		files++
		msgs, err := readLines(s.msgPath(id))
		if err != nil {
			log.Printf("[convstore] skipping unreadable messages file %s during rebuild: %v", id, err)
			continue
		}
		if len(msgs) == 0 {
			continue
		}
		var mtime int64
		if fi, err := de.Info(); err == nil {
			mtime = fi.ModTime().UnixMilli()
		}
		meta, created := recoveredMeta(id, msgs, mtime)
		list = append(list, found{entry{Meta: meta, Count: len(msgs)}, created})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].created < list[j].created })
	s.doc.Conversations = make([]entry, 0, len(list))
	for _, f := range list {
		s.doc.Conversations = append(s.doc.Conversations, f.e)
	}
	return files, nil
}

// recoveredMeta 按消息补一份元信息（视图的 ChatSession 字段：id / name / createdAt / updatedAt / backend）
func recoveredMeta(id string, msgs []json.RawMessage, mtime int64) (json.RawMessage, int64) {
	var first, last int64
	name := ""
	for _, raw := range msgs {
		var m struct {
			Role      string  `json:"role"`
			Content   any     `json:"content"`
			Timestamp float64 `json:"timestamp"`
		}
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		if ts := int64(m.Timestamp); ts > 0 {
			if first == 0 || ts < first {
				first = ts
			}
			if ts > last {
				last = ts
			}
		}
		if name == "" && m.Role == "user" {
			if c, ok := m.Content.(string); ok {
				name = shortName(c)
			}
		}
	}
	if first == 0 {
		first, last = mtime, mtime
	}
	if name == "" {
		name = id
	}
	b, _ := json.Marshal(map[string]any{
		"id": id, "name": name, "createdAt": first, "updatedAt": last, "backend": "nomi", "recovered": true,
	})
	return b, first
}

// shortName：第一条用户消息压掉空白后的前 30 个字（与视图默认标题一致）
func shortName(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= 30 {
		return s
	}
	r := []rune(s)
	return string(r[:30])
}

func metaID(meta json.RawMessage) string {
	var m struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(meta, &m) != nil {
		return ""
	}
	return m.ID
}

// normMeta：元信息必须是 JSON 对象，id 合法；want 非空时必须等于它
func normMeta(meta json.RawMessage, want string) (json.RawMessage, string, error) {
	c, err := compactObject(meta)
	if err != nil {
		return nil, "", err
	}
	id := metaID(c)
	if !ValidID(id) || (want != "" && id != want) {
		return nil, "", ErrBadID
	}
	return c, id, nil
}

func compactObject(raw json.RawMessage) (json.RawMessage, error) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '{' || !json.Valid(t) {
		return nil, ErrBadMessage
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, t); err != nil {
		return nil, ErrBadMessage
	}
	return buf.Bytes(), nil
}

// encodeLines：每条消息压成一行（json.Compact 只去掉字符串外的空白，内容原样）
func encodeLines(msgs []json.RawMessage) ([]byte, error) {
	var buf bytes.Buffer
	for _, m := range msgs {
		c, err := compactObject(m)
		if err != nil {
			return nil, err
		}
		buf.Write(c)
		buf.WriteByte('\n')
	}
	return buf.Bytes(), nil
}

func (s *Store) writeIndex() error {
	b, err := json.Marshal(s.doc)
	if err != nil {
		s.invalidateLoadedState()
		return err
	}
	if err := s.writeFile(filepath.Join(s.dir, indexFile), b); err != nil {
		s.invalidateLoadedState()
		return err
	}
	s.lastDiskFP = s.diskFingerprint()
	return nil
}

func (s *Store) writePreviews() error {
	b, err := json.Marshal(s.previews)
	if err != nil {
		s.invalidateLoadedState()
		return err
	}
	if err := utils.WritePrivateFileAtomic(filepath.Join(s.dir, previewsFile), b); err != nil {
		s.invalidateLoadedState()
		return err
	}
	s.lastDiskFP = s.diskFingerprint()
	return nil
}

// invalidateLoadedState drops the in-memory view after a failed persistence
// operation. The caller still holds the store lock, so the next operation will
// reload the last durable index and previews before applying another mutation.
func (s *Store) invalidateLoadedState() {
	s.loaded = false
	s.lastDiskFP = ""
}

func (s *Store) diskFingerprint() string {
	var b strings.Builder
	for _, name := range []string{indexFile, previewsFile, deletedDir} {
		p := filepath.Join(s.dir, name)
		st, err := os.Stat(p)
		if err != nil {
			b.WriteString(name)
			b.WriteString(":missing;")
			continue
		}
		b.WriteString(name)
		b.WriteByte(':')
		b.WriteString(fmt.Sprintf("%d:%d;", st.ModTime().UnixNano(), st.Size()))
	}
	return b.String()
}

func (s *Store) writeMigratedMark() error {
	b, err := json.Marshal(s.doc.Migrated)
	if err != nil {
		return err
	}
	return utils.WritePrivateFileAtomic(filepath.Join(s.dir, migratedFile), b)
}

// setPreview 返回是否变了
func (s *Store) setPreview(id string, p *string) bool {
	if p == nil {
		return false
	}
	if old, ok := s.previews[id]; ok && old == *p {
		return false
	}
	s.previews[id] = *p
	return true
}

func cloneState(in State) State {
	out := State{
		Conversations: make([]json.RawMessage, len(in.Conversations)),
		Previews:      make(map[string]string, len(in.Previews)),
		Counts:        make(map[string]int, len(in.Counts)),
		Current:       in.Current,
		LastNomi:      in.LastNomi,
		Migrated:      in.Migrated,
	}
	for i, c := range in.Conversations {
		out.Conversations[i] = append(json.RawMessage(nil), c...)
	}
	if len(in.Managed) > 0 {
		out.Managed = append([]string(nil), in.Managed...)
	}
	if len(in.CorruptManaged) > 0 {
		out.CorruptManaged = append([]string(nil), in.CorruptManaged...)
	}
	for k, v := range in.Previews {
		out.Previews[k] = v
	}
	for k, v := range in.Counts {
		out.Counts[k] = v
	}
	return out
}

// State：索引快照（元信息、预览、条数、指针）。并发到达的请求复用同一次在途读取。
func (s *Store) State() (State, error) {
	s.stateFlightMu.Lock()
	if c := s.stateFlight; c != nil {
		s.stateFlightMu.Unlock()
		<-c.done
		if c.err != nil {
			return State{}, c.err
		}
		return cloneState(c.st), nil
	}
	c := &stateCall{done: make(chan struct{})}
	s.stateFlight = c
	s.stateFlightMu.Unlock()

	st, err := s.stateOnce()
	c.st, c.err = st, err

	s.stateFlightMu.Lock()
	if s.stateFlight == c {
		s.stateFlight = nil
	}
	s.stateFlightMu.Unlock()
	close(c.done)
	if err != nil {
		return State{}, err
	}
	return cloneState(st), nil
}

func (s *Store) stateOnce() (State, error) {
	done, lockErr := s.lockStore()
	if lockErr != nil {
		return State{}, lockErr
	}
	if err := s.load(); err != nil {
		done()
		return State{}, err
	}
	st := State{
		Conversations: make([]json.RawMessage, 0, len(s.doc.Conversations)),
		Previews:      make(map[string]string, len(s.previews)),
		Counts:        make(map[string]int, len(s.doc.Conversations)),
		Current:       s.doc.Current,
		LastNomi:      s.doc.LastNomi,
		Migrated:      s.doc.Migrated != nil,
	}
	fences := map[string]bool{}
	if ents, err := os.ReadDir(filepath.Join(s.dir, "deleted")); err == nil {
		for _, ent := range ents {
			if !ent.IsDir() {
				if cid, ok := strings.CutSuffix(ent.Name(), ".json"); ok {
					fences[cid] = true
				}
			}
		}
	}
	for _, e := range s.doc.Conversations {
		id := metaID(e.Meta)
		if fences[id] {
			continue
		}
		st.Conversations = append(st.Conversations, append(json.RawMessage(nil), e.Meta...))
		st.Counts[id] = e.Count
		if p, ok := s.previews[id]; ok {
			st.Previews[id] = p
		}
	}
	plan, err := s.prepareManagedOverlayLocked()
	// 若全部命中内存/磁盘缓存（或无托管目录），在锁内直接合并并立即返回。
	if err != nil || plan == nil || len(plan.missIdx) == 0 {
		if err == nil && plan != nil {
			s.applyManagedOverlayLocked(&st, plan)
		}
		done()
		if err != nil {
			return State{}, err
		}
		return st, nil
	}
	// 存在未命中文件时立刻释放 .writer.lock 与 s.mu，在锁外并发读盘校验。
	done()

	s.scanManagedSlots(plan)

	s.mu.Lock()
	s.applyManagedOverlayLocked(&st, plan)
	s.mu.Unlock()
	return st, nil
}

// ConversationMeta 返回单个会话的元信息（不触发全量托管目录扫描）。
func (s *Store) ConversationMeta(id string) (json.RawMessage, bool, error) {
	done, lockErr := s.lockStore()
	if lockErr != nil {
		return nil, false, lockErr
	}
	defer done()
	if ValidID(id) {
		if err := s.notDeleted(id); err != nil {
			return nil, false, err
		}
		sum, err := s.readManagedSummaryLocked(s.managedPath(id))
		if err == nil {
			if sum.deleted {
				return nil, false, nil
			}
			return append(json.RawMessage(nil), sum.meta...), true, nil
		}
		if !os.IsNotExist(err) {
			return nil, false, err
		}
	}
	if err := s.load(); err != nil {
		return nil, false, err
	}
	i, ok := s.pos[id]
	if !ok {
		return nil, false, nil
	}
	return append(json.RawMessage(nil), s.doc.Conversations[i].Meta...), true, nil
}

// Messages 读一个会话的消息（limit > 0 时只要最后 limit 条）。坏行（写了一半）跳过。
func (s *Store) Messages(id string, limit int) ([]json.RawMessage, error) {
	if ValidID(id) {
		if err := s.notDeleted(id); err != nil {
			return nil, ErrNotFound
		}
	}
	if !ValidID(id) {
		return nil, ErrBadID
	}
	done, lockErr := s.lockStore()
	if lockErr != nil {
		return nil, lockErr
	}
	defer done()
	if d, err := readManaged(s.managedPath(id)); err == nil {
		if d.Deleted {
			return nil, ErrNotFound
		}
		return projectManaged(d, limit)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	i, ok := s.pos[id]
	if !ok {
		return []json.RawMessage{}, nil
	}
	msgs, err := readLines(s.msgPath(id))
	if err != nil {
		return nil, err
	}
	// 条数以文件为准（上次追加后没来得及写索引时会差几条）
	s.doc.Conversations[i].Count = len(msgs)
	if limit > 0 && len(msgs) > limit {
		msgs = msgs[len(msgs)-limit:]
	}
	return msgs, nil
}

// MessagesWindow 按向上游标分页读取历史消息（beforeID 优先，其次 1-based beforeSeq），
// 返回当前窗口消息、首条的 1-based 序号 startSeq、是否仍有更早历史 more，以及总条数 total。
func (s *Store) MessagesWindow(id string, beforeSeq int, beforeID string, limit int) (msgs []json.RawMessage, startSeq int, more bool, total int, err error) {
	if !ValidID(id) {
		return nil, 0, false, 0, ErrBadID
	}
	done, lockErr := s.lockStore()
	if lockErr != nil {
		return nil, 0, false, 0, lockErr
	}
	defer done()
	var all []json.RawMessage
	if d, rerr := readManaged(s.managedPath(id)); rerr == nil {
		if d.Deleted {
			return nil, 0, false, 0, ErrNotFound
		}
		return projectManagedWindow(d, beforeSeq, beforeID, limit)
	} else if !os.IsNotExist(rerr) {
		return nil, 0, false, 0, rerr
	} else {
		if lerr := s.load(); lerr != nil {
			return nil, 0, false, 0, lerr
		}
		i, ok := s.pos[id]
		if !ok {
			return []json.RawMessage{}, 1, false, 0, nil
		}
		all, err = readLines(s.msgPath(id))
		if err != nil {
			return nil, 0, false, 0, err
		}
		s.doc.Conversations[i].Count = len(all)
	}
	total = len(all)
	end := total
	if beforeID != "" {
		var hdr struct {
			ID string `json:"id"`
		}
		for idx := total - 1; idx >= 0; idx-- {
			hdr.ID = ""
			if json.Unmarshal(all[idx], &hdr) == nil && hdr.ID == beforeID {
				end = idx
				break
			}
		}
	} else if beforeSeq > 0 && beforeSeq-1 < end {
		end = beforeSeq - 1
	}
	start := 0
	if limit > 0 && end > limit {
		start = end - limit
	}
	window := append([]json.RawMessage(nil), all[start:end]...)
	return window, start + 1, start > 0, total, nil
}

func readLines(path string) ([]json.RawMessage, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []json.RawMessage{}, nil
		}
		return nil, err
	}
	defer f.Close()
	out := []json.RawMessage{}
	r := bufio.NewReaderSize(f, 64<<10)
	for {
		line, err := readLine(r)
		if len(line) > 0 {
			t := bytes.TrimSpace(line)
			if len(t) > 0 && t[0] == '{' && json.Valid(t) {
				out = append(out, json.RawMessage(append([]byte(nil), t...)))
			}
		}
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// readLine 读一行（不含换行）；超过 maxLineBytes 的整行丢掉
func readLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	tooLong := false
	for {
		chunk, err := r.ReadSlice('\n')
		if !tooLong {
			if len(line)+len(chunk) > maxLineBytes {
				tooLong, line = true, nil
			} else {
				line = append(line, chunk...)
			}
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if tooLong {
			line = nil
		}
		return bytes.TrimSuffix(line, []byte{'\n'}), err
	}
}

// appendFile 往 jsonl 末尾追加；文件末尾不是换行（上次写了一半）时先补一个
func appendFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > 0 {
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, st.Size()-1); err == nil && last[0] != '\n' {
			data = append([]byte{'\n'}, data...)
		}
	}
	_, err = f.Write(data)
	return err
}

// trimSlack：超过上限这么多条才整份重写（不每次追加都重写）
func trimSlack(max int) int {
	if s := max / 10; s > 20 {
		return s
	}
	return 20
}
