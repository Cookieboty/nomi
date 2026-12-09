package convstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
)

// 一条会话的托管单元坏了（checksum 不符、修订不合法、版本不认识……）时，不让它把整个应用拖下水：
//
//  1. 索引（State）：跳过这一条，别的会话照常列出 —— overlayManaged 用 noteDamagedManaged 记账，
//     不再 returns nil error 之外的任何东西。2.5.20 上出现过「32 条会话里一条 managed-v2 坏了 →
//     整个会话列表加载失败 → 对话窗口只剩错误面板」。
//  2. 内容（Messages / MessagesWindow）：退回迁移前的 messages/<id>.jsonl 只读展示
//     （legacyReadOnlyMessages）。迁移从不删旧源文件，所以这条数据一般还在。
//
// 这不是「静默回退迁移」：
//   - 迁移仍然拒绝发布不完整的结果（ErrManagedCorrupt 照旧返回给写入方）；
//   - 写入仍然被 lockWriter 挡着（managed 文件存在 → ErrManaged），不会往旧行式文件里追加；
//   - 每一份坏文件都会在 app.log 里留下文件名与原因，一次性回退只用来看。
//
// 想彻底修好这条会话，把 managed-v2/<id>.json 挪走（备份）再重开会话即可：那条索引还在，
// 会按旧行式文件重新走一遍迁移。

// noteDamagedManaged：记一份坏托管文件（State 每次都扫一遍，同一份只记一次日志）
func (s *Store) noteDamagedManaged(path string, fp fileFingerprint, err error) {
	if s.damagedLogged == nil {
		s.damagedLogged = map[string]string{}
	}
	key := fmt.Sprintf("%d:%d:%d", fp.size, fp.modNano, fp.ino)
	if s.damagedLogged[path] == key {
		return
	}
	s.damagedLogged[path] = key
	if errors.Is(err, os.ErrNotExist) {
		return // 并发删掉：不是损坏，不用记
	}
	log.Printf("[convstore] managed unit unreadable, skipped from the index (legacy messages kept): %v", err)
}

// managedCorrupt：托管单元读出来了但不能信 —— 这种才退回旧行式文件只读展示。
// 其它错误（没权限、IO 失败、临时路径问题）照旧原样往上抛：那种情况旧文件也可能读不准。
func managedCorrupt(err error) bool {
	return errors.Is(err, ErrManagedCorrupt)
}

// DamagedHint：给用户看的话 —— 说清楚「数据还在」和「怎么把它恢复成可用的」，
// 不要把 “managed authority corrupt or unsupported; refusing legacy fallback” 这种内部英文抛给界面。
func DamagedHint(err error) string {
	if err == nil || err.Error() == "" {
		return "这条会话的索引文件损坏了，消息本身还在。重启应用后如果还是这样，把 conversations/managed-v2 里同名的那份 json 移到别处（备份）再重启，会话会按原来的消息文件继续用。"
	}
	return "这条会话的索引文件损坏了，消息本身还在。重启应用后如果还是这样，把 conversations/managed-v2 里同名的那份 json 移到别处（备份）再重启，会话会按原来的消息文件继续用。（" + err.Error() + "）"
}

// legacyReadOnlyMessages：坏托管单元对应的旧行式文件（迁移前的 messages/<id>.jsonl）。
// 第二条返回值表示「确实有这么一份旧文件可读」；没有就返回 false，让调用方把原错误抛出去。
func (s *Store) legacyReadOnlyMessages(id string) ([]json.RawMessage, bool, error) {
	if !ValidID(id) {
		return nil, false, nil
	}
	path := s.msgPath(id)
	if _, err := os.Lstat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	msgs, err := readLines(path)
	if err != nil {
		return nil, false, err
	}
	if len(msgs) == 0 {
		// 文件在但是空的：展示空会话，别报「读不出来」吓人
		return []json.RawMessage{}, true, nil
	}
	return msgs, true, nil
}
