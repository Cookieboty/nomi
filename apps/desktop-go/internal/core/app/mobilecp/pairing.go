package mobilecp

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/relaycrypto"
)

// PairingTTL：配对链接的有效期。一次性：成功绑上一台手机后这个密钥立刻作废。
const PairingTTL = 5 * time.Minute

// pairingSecretBytes：配对密钥（QR / 链接里的那串）的随机字节数，base64url 后 22 个字符
const pairingSecretBytes = 16

// pairing：一次进行中的配对。内存里只留密钥的 SHA-256（不落盘、记进日志、也不进诊断），
// 校验时逐个定长比较 sha256，不按 map 查找（不泄露时序）。若开启了中继，还会附带一把
// 只留在内存里的一次性配对中继密钥，随这次配对过期或作废而丢弃。
type pairing struct {
	digest    [sha256.Size]byte
	expiresAt time.Time
	relayKey  []byte
}

// pairingStore：至多一份进行中的配对（重新生成 = 旧的立刻作废）。
type pairingStore struct {
	mu  sync.Mutex
	cur *pairing
	now func() time.Time
}

// start 生成新的配对密钥；返回明文（只交给设置页显示成链接 / QR，不写日志）。
// withRelay 为 true 时从 secret 派生一次性配对中继密钥（不放进二维码以缩短载荷）。
func (p *pairingStore) start(now func() time.Time, withRelay bool) (string, time.Time) {
	raw := make([]byte, pairingSecretBytes)
	_, _ = rand.Read(raw)
	secret := hex.EncodeToString(raw)
	exp := now().Add(PairingTTL)
	var rk []byte
	if withRelay {
		rk, _ = relaycrypto.DerivePairingKey(secret)
	}
	p.mu.Lock()
	p.cur = &pairing{digest: sha256.Sum256([]byte(secret)), expiresAt: exp, relayKey: rk}
	p.mu.Unlock()
	return secret, exp
}

// relayKeyIfActive：有进行中且未过期的配对、并带了中继密钥时，返回一份拷贝；否则返回 nil。
func (p *pairingStore) relayKeyIfActive(now time.Time) []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cur == nil || !now.Before(p.cur.expiresAt) || len(p.cur.relayKey) == 0 {
		return nil
	}
	return append([]byte(nil), p.cur.relayKey...)
}

// consume：密钥有效（存在、未过期）时返回 true 并作废它。第三个返回值表示这次配对是否启用了配对中继。
// 成功与否都作废：猜错一次就让当前这把密钥失效，用户要重新生成——同时只能有一个「正在配对的手机」。
func (p *pairingStore) consume(secret string, now time.Time) (bool, [sha256.Size]byte, bool) {
	want := sha256.Sum256([]byte(secret))
	p.mu.Lock()
	defer p.mu.Unlock()
	cur := p.cur
	if cur == nil {
		return false, want, false
	}
	p.cur = nil
	ok := now.Before(cur.expiresAt) && subtle.ConstantTimeCompare(cur.digest[:], want[:]) == 1
	return ok, want, ok && len(cur.relayKey) > 0
}

// active：还剩多久（没有进行中的配对时为 0）
func (p *pairingStore) active(now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cur == nil || !now.Before(p.cur.expiresAt) {
		return 0
	}
	return p.cur.expiresAt.Sub(now)
}

// cancel 作废进行中的配对（设置页「取消配对」）
func (p *pairingStore) cancel() {
	p.mu.Lock()
	p.cur = nil
	p.mu.Unlock()
}
