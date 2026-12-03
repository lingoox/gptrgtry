package gateway

import (
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"strings"
	"sync"
)

// 白名单拒绝时对外的错误类别与机器可读码。
//
// ⚠️ **与限流的那一组分开** —— 「你不许来」(403/ip_not_allowed)
// 与「你叫得太勤」(429/rate_limit_error)是两回事,不许混(L5)。
const (
	// kindIPNotAllowed 是「来源不在白名单内」。
	kindIPNotAllowed = "ip_not_allowed"
	// codeIPNotAllowed 是白名单拒绝的机器可读码。
	codeIPNotAllowed = "ip_not_allowed"
)

// WhitelistKeyFunc 决定「这个请求算谁头上」。
//
// 返回值:
//   - addr: 客户端地址;判定主体不是 IP 时给零值。
//   - id:   精确身份(留给 P4-5 的 token id);没有时给空串。
//   - err:  认不出身份时给非 nil ⇒ 判定失败 ⇒ 拒绝(L11)。
//
// ⚠️ **P4-5 会把它换成按 token id** —— 那是「per-token 白名单」的接入口(L1)。
type WhitelistKeyFunc func(r *http.Request) (netip.Addr, string, error)

// WhitelistOptions 是白名单的可调项;零值即可用(按来源 IP 判定,不打日志)。
type WhitelistOptions struct {
	// Key 决定判定主体;nil ⇒ 按来源 IP。
	Key WhitelistKeyFunc
	// Logger 是日志;nil ⇒ 丢弃(测试用)。
	Logger *log.Logger
}

// whitelistEntry 是名单里的一条。
//
// ⚠️ **三种形态互斥** —— 一条要么是网段,要么是精确 IP,要么是精确身份。
type whitelistEntry struct {
	// prefix 是网段条目;零值(Invalid)表示不是。
	prefix netip.Prefix
	// addr 是精确 IP 条目;零值表示不是。
	addr netip.Addr
	// id 是精确身份条目;空串表示不是。
	id string
}

// matches 判断这个身份是否命中这条。
func (e whitelistEntry) matches(addr netip.Addr, id string) bool {
	switch {
	case e.prefix.IsValid():
		// ⚠️ **地址无效 ⇒ 不命中** —— 别让「认不出客户端」的请求蒙混过关。
		return addr.IsValid() && e.prefix.Contains(addr)
	case e.addr.IsValid():
		return addr.IsValid() && e.addr == addr
	default:
		return id != "" && e.id == id
	}
}

// Whitelist 是可热更新的白名单。
//
// ⚠️ **零值不可用** —— 用 NewWhitelist 造。
type Whitelist struct {
	// mu 保护 entries。
	//
	// ⚠️ **读多写少** —— 判定极高频,热更新极低频(L9)。
	mu sync.RWMutex
	// entries 是当前名单 —— **整份替换,绝不原地改**(L8/L10)。
	entries []whitelistEntry
	// key 决定判定主体;nil ⇒ 按来源 IP。
	//
	// ⚠️ **构造之后不再变** ⇒ 读它不需要加锁。
	key WhitelistKeyFunc
	// logger 是告警日志;nil ⇒ 丢弃。
	logger *log.Logger
	// emptyWarned 记录「当前这份名单是空的」这件事**告警过没有**。
	//
	// ⚠️ **按状态翻转告警,不是「一辈子只告警一次」** ——
	// 「空 → 有 → 空」这**第二次变空必须再告警一次**,
	// 否则白名单**静默 fail-open**(放行一切)而日志里一条新告警都没有。
	//
	// ⚠️ **受 mu 保护** —— 它是会被写的状态,不能当只读字段。
	emptyWarned bool
}

// NewWhitelist 造白名单。
//
// ⚠️ items 非法 ⇒ 返回错误,**不造出半个白名单**(L8)。
func NewWhitelist(items []string, opts WhitelistOptions) (*Whitelist, error) {
	entries, err := parseWhitelistEntries(items)
	if err != nil {
		return nil, err
	}
	return &Whitelist{
		entries: entries,
		key:     opts.Key,
		logger:  opts.Logger,
	}, nil
}

// SetWhitelist 热更新名单。
//
// ⚠️ **整份原子替换** —— 任一条非法 ⇒ 整份不生效,旧名单保留(L8)。
// ⚠️ **错误里不回显条目内容** —— 只说「第几条非法」。
func (w *Whitelist) SetWhitelist(items []string) error {
	if w == nil {
		return nil
	}
	entries, err := parseWhitelistEntries(items)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.entries = entries
	// ⚠️ **名单非空 ⇒ 把「已经告警过空」这个状态清掉** ——
	// 下一次再变空时必须**再**告警一次(L6)。
	if len(entries) > 0 {
		w.emptyWarned = false
	}
	return nil
}

// Allowed 判断这个请求是否在白名单里。
//
// ⚠️ **空名单 = 放行一切**(L6) —— 网关在名单没推下来时仍然可用。
// ⚠️ **认不出身份 = 拒绝**(L11) —— 认不出客户端是谁不该放行。
func (w *Whitelist) Allowed(r *http.Request) bool {
	if w == nil {
		return true
	}
	w.mu.RLock()
	entries := w.entries
	w.mu.RUnlock()
	// ⚠️ **条目一旦建好就不再改** ⇒ 拿着这份切片出锁是安全的(L10)。
	if len(entries) == 0 {
		// ⚠️ **名单为空 ⇒ 白名单静默失效** ⇒ 必须告警,让运维看得见(L6)。
		w.warnEmpty()
		return true
	}
	addr, id, err := w.identity(r)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.matches(addr, id) {
			return true
		}
	}
	return false
}

// identity 解析这个请求的身份。
func (w *Whitelist) identity(r *http.Request) (netip.Addr, string, error) {
	key := w.key
	if key == nil {
		key = defaultWhitelistKey
	}
	return key(r)
}

// warnEmpty 告警「名单为空」。
//
// ⚠️ **按状态翻转告警** —— 同一个「空」状态只告警一次,
// 但「空 → 有 → 空」的**第二次变空**要**再**告警一次(L6)。
func (w *Whitelist) warnEmpty() {
	w.mu.Lock()
	// ⚠️ **在写锁内复查名单是不是真的空** —— 调用方拿的是**快照**,
	// 这中间名单可能已经被推成非空 ⇒ 那时的告警是**误报**,
	// 而误报会把「已经告警过空」置上 ⇒ **下一次真变空就不再告警**
	// ⇒ 正是 L6 要消灭的**静默 fail-open**。
	if len(w.entries) != 0 {
		w.mu.Unlock()
		return
	}
	already := w.emptyWarned
	w.emptyWarned = true
	w.mu.Unlock()
	if already || w.logger == nil {
		return
	}
	w.logger.Printf("⚠️ 白名单为空 ⇒ 白名单不生效(放行一切);请确认名单是否已下发")
}

// parseWhitelistEntries 把名单条目解析成内部条目。
//
// ⚠️ **任一条非法 ⇒ 整份失败**(L8) —— 半份生效的白名单比不生效更危险。
func parseWhitelistEntries(items []string) ([]whitelistEntry, error) {
	out := make([]whitelistEntry, 0, len(items))
	for i, raw := range items {
		item := strings.TrimSpace(raw)
		if item == "" {
			// ⚠️ 空条目跳过,不算非法 —— 配置里常有尾随空行。
			continue
		}
		if strings.Contains(item, "/") {
			p, err := netip.ParsePrefix(item)
			if err != nil {
				return nil, fmt.Errorf("白名单第 %d 条不是合法网段", i+1)
			}
			if p.Addr().Is4In6() {
				return nil, fmt.Errorf("白名单第 %d 条用了 v4-mapped 写法,请改写成 v4", i+1)
			}
			out = append(out, whitelistEntry{prefix: p})
			continue
		}
		if addr, err := netip.ParseAddr(item); err == nil {
			if addr.Is4In6() {
				return nil, fmt.Errorf("白名单第 %d 条用了 v4-mapped 写法,请改写成 v4", i+1)
			}
			// ⚠️ **剥掉 zone** —— 客户端侧的 zone 已被 clientAddr 剥掉,
			// 名单侧不剥 ⇒ **两边口径不对称** ⇒ `fe80::1%eth0` 这种条目
			// **永远匹配不上**客户端(客户端那边是 `fe80::1`)。
			addr = addr.WithZone("")
			out = append(out, whitelistEntry{addr: addr})
			continue
		}
		// ⚠️ **不是 IP ⇒ 当作精确身份** —— 这是留给 P4-5 的 token id 的口子(L7)。
		out = append(out, whitelistEntry{id: item})
	}
	return out, nil
}

// defaultWhitelistKey 按来源 IP 判定。
//
// ⚠️ **与限流共用 clientAddr** —— 两边看的是同一个地址(L2)。
func defaultWhitelistKey(r *http.Request) (netip.Addr, string, error) {
	addr, err := clientAddr(r)
	if err != nil {
		return netip.Addr{}, "", err
	}
	return addr, "", nil
}

// writeIPNotAllowed 写一个 403 响应。
//
// ⚠️ **不回显客户端 IP** —— IP 可伪造,回显只会告诉攻击者「你被拒了」(L5)。
func writeIPNotAllowed(w http.ResponseWriter) {
	writeJSON(w, http.StatusForbidden, ErrorResponse{
		Error: ErrorDetail{
			Message: "来源不在白名单内",
			Type:    kindIPNotAllowed,
			Code:    codeIPNotAllowed,
		},
	})
}
