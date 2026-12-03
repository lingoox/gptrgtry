# P4-4 IP 白名单 —— 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 给 `POST /v1/images/generations` 加一层 **IP 白名单**：不在名单里的来源 IP **直接 403**，一个号都不许领；同时把「客户端地址」的解析**抽成一处**，让白名单与 P4-3 的限流**共用同一个来源**。

**Architecture:** 新建 `internal/gateway/whitelist.go` —— 一份**可热更新**的白名单（条目是 **CIDR** 或**精确身份**），判定主体由一个可注入的 `WhitelistKeyFunc` 决定：默认按**来源 IP**，P4-5 落地后改成按 token id —— **白名单本身不知道 token 长什么样**。另新建 `internal/gateway/clientaddr.go` —— **唯一**一处「客户端地址」的解析（**不认 `X-Forwarded-For`**），P4-3 的 `defaultRateLimitKey` 改为调用它 ⇒ **改一处，两处生效**。网关在 `handleImages` 的**最前面**做白名单判定（比读 body 还早），被拒的请求**不消耗限流令牌、不领号**。

**Tech Stack:** Go 1.25；**不引入新依赖**（`net/netip` 是标准库）；`sync` / `time` / `net/http` / `log`。

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com`、`auth.openai.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF。**验格式要看索引**：`git show :<file> | gofmt -d`（空 = 干净）。不要对全仓库跑 `gofmt -w`。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。Go 注释里的中文句子：**句号用全角 `。`**，而**逗号、冒号、分号、括号一律用半角** `,` `:` `;` `(` `)` —— 这是**仓库既有风格**（账本 **M299**；⚠️ **只有句号是全角**）。
- **错误信息里不回显凭据。** token / cookie / 邮箱 / **代理口令** 一律不进错误文本（账号 **id** 可以）。
- ⚠️ **错误信息里也不回显客户端 IP** —— IP 可伪造，回显它只会教攻击者怎么绕（见 §二 L5）。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- **提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。**
- **协调方提交必须用显式路径**（`git commit -- <路径>`），**绝不 `git add -A`**。
- **测试不要 `time.Sleep`**：需要「等一会儿」的地方一律注入时钟或注入 sleep 函数。
- ⚠️ **本卡不许引入新的第三方依赖** —— `net/netip` 是标准库，不需要改 `go.mod`。

---

## 一、现状（**代码事实**，不是推测）

### 1.1 网关现在的请求路径（P4-3 之后）

`internal/gateway/server.go` 的 `ServeHTTP` → `handleImages`：

```
路径/方法不对 → 404 / 405
  ↓
handleImages:
  读 body（上限 1 MiB）→ 400
  解析请求体 → 400
  ↓
**限流判定**（P4-3）：在**取号之前**，按张数收费 ⇒ 429 + rate_limit_error
  ↓
generateAll(ctx, req)   ← images.go：拆 n 个子请求、每个子请求换号重试
  ↓
200 / 4xx / 5xx
```

⇒ **现在没有任何 IP 白名单**：任何能连到网关的 IP 都能调用（只受 P4-3 的限流约束）。

### 1.2 网关**没有**调用方身份（P4-5 未落地）

与 P4-3 开工时的现状一样：全仓库搜 `apikey` / `bearer` / `authorization`，
命中的**全部**是**上游 ChatGPT 侧**的（`internal/auth`、`internal/imgapi`、`internal/pool`）⇒
**网关对外（调用方 → 网关）这一侧，一个 token 都没有**。

⇒ 本卡的白名单**只能按来源 IP** 判定 ⇒ 必须留一个**可注入的判定主体**给 P4-5（§二 L1）。

### 1.3 P4-3 已经交给本卡的东西

`docs/superpowers/plans/2026-12-03-p4-3-rate-limit.md`：

- **§七 交给 P4-4 的义务**：「白名单与限流是**两道独立的门**：白名单拒 **403**、限流拒 **429**；
  ⚠️ 本卡的默认 key 是 IP 且**不认 XFF** ⇒ P4-4 拍板「认不认 XFF / 信任哪些代理」时**两边必须一起改**，
  否则按 IP 的限流会跟着伪造的头一起被绕过。」
- **§二 L2**：`RateLimitKeyFunc` 是「per-调用方限流」的接入口 ⇒ P4-5 落地后改成按 token id。

⇒ 「XFF 两边一起改」是**已经写下来的义务** ⇒ 本卡的做法就是把它**变成结构上不可能漏**（§二 L2）。

### 1.4 P4-5 依赖本卡（card 的依赖字段还没写，但目标里写了）

P4-5 的 `goal` 是「创建对外访问 token，并把它**绑定到白名单**与限流策略」⇒
**P4-5 要往白名单里塞「per-token」的东西** ⇒ 本卡的白名单必须能**按 token 身份**判定
⇒ 判定主体可注入（§二 L1），且白名单条目要能装**非 IP 的身份**（§二 L7）。

### 1.5 网关侧现成的零件

| 零件 | 位置 | 本卡怎么用 |
|---|---|---|
| `writeJSON(w, status, body any)` | `openai.go:218` | 写 403 响应 |
| `ErrorResponse` / `ErrorDetail`（含 `Code any`） | `openai.go:92/103` | 403 的响应体 |
| `writeError(w, status, errType, message)` | `openai.go:235` | ⚠️ **没有 code 参数** ⇒ 本卡要**自己写一个** `writeIPNotAllowed`（同 P4-3 的 `writeRateLimited`） |
| `Server` / `ServerOptions` / `NewServer` | `server.go` | 加白名单的接线（同 P4-3 加限流的三处） |
| `handleImages` | `server.go:136` | 白名单判定的落点 |
| `defaultRateLimitKey` | `limiter.go` | ⚠️ **本卡要改它**（§三·3.3）—— 这是**唯一**一处动 P4-3 文件的地方 |
| `fakePool`（有 `acquireCalls`） / `okFactory` / `okClient` / `postJSON` / `assertNoSecrets` | `server_test.go` | 同包已有，**不许重复定义** |
| `Limiter`（`global.tokens` / `buckets` 包内可见） | `limiter.go` | 观测「白名单在限流之前」用 |
| `s.logf` | `server.go:224` | 白名单告警日志 |

### 1.6 后续卡片对本卡的依赖

- **P4-5**（访问 token）：要把 `WhitelistKey` 换成按 token id ⇒ 本卡必须留这个口。
- **P4-7**（对外错误码定稿）：本卡的 403 要进错误码表 ⇒ 本卡只给**自洽**的一组。
- **P5-2**（配置下发 / 多 VPS）：本卡的白名单要能**热改** ⇒ 留 `SetWhitelist`；⚠️ 多节点各一份 ⇒ 见 §七。

---

## 二、决策

**L1 —— 白名单的判定主体可注入。**
`WhitelistKeyFunc func(r *http.Request) (string, error)`：返回「这个请求算谁头上」。
默认按**来源 IP**；P4-5 落地后改成按 token id。
⇒ **回答 card 的坑「全站白名单 还是 per-token 白名单」：这不是二选一。**
本卡实现「按来源 IP 的站点级白名单」，同时把判定主体做成可注入的 ⇒
P4-5 落地时**换 key 函数**即可，不用改白名单本体。

**L2 —— 客户端地址的解析抽到一处，两处共用。**
新建 `internal/gateway/clientaddr.go` 的 `clientAddr(r) (netip.Addr, error)`；
P4-3 的 `defaultRateLimitKey` 改为调用它 ⇒ **白名单与限流看的是同一个地址**。
⇒ 「XFF 两边必须一起改」这条义务从此**结构上不可能漏**：
以后要支持 XFF，**改 `clientaddr.go` 一个函数**即可。
⚠️ 这是本卡**唯一**要动 P4-3 文件的地方（改 `limiter.go` 的 `defaultRateLimitKey` 一个函数）。

**L3 —— 默认不认 `X-Forwarded-For` / `X-Real-IP`。**
它们**可伪造** ⇒ 认了它们，白名单与限流就都成了摆设。
⇒ 但**接入口留在 L2 的那个函数里** ⇒ 将来要认（部署在已知代理后面），改一处即可。

**L4 —— 白名单判定在「限流」之前、在「取号」之前、且在「读 body」之前。**
- 在**限流之前** ⇒ 被白名单拒的请求**不消耗限流令牌**（否则攻击者可以先把别人的令牌扣光）。
- 在**取号之前** ⇒ 被拒的请求**一个号都不领**（同 P4-3 的 L4）。
- 在**读 body 之前** ⇒ 被拒的请求连请求体都不解析（省 CPU；标准做法，Go 的 http server 会 drain 或关连接）。

**L5 —— 拒绝响应：403 + `type=ip_not_allowed` + `code=ip_not_allowed`，不回显 IP。**
与限流的 **429 + `rate_limit_error` / `rate_limit_exceeded`** 是**两组不同的值**
⇒ 「你不许来」与「你叫得太勤」在对外错误码表里**不许混**（P4-7 定稿时要盯）。
⚠️ **不回显客户端 IP**：它可伪造，回显只会告诉攻击者「你被拒了，因为你的头是这么写的」。

**L6 —— 空名单 = 放行（fail-open），但必须告警。**
- 空名单 ⇒ **不拦任何 IP**（与 P4-3 的 L11「limiter == nil ⇒ 不限流」同构）⇒
  网关在名单没推下来时**仍然可用**（不会因为配置没到位而全站不可用）。
- ⚠️ **代价**：名单没推下来 ⇒ 白名单**静默失效** ⇒ 所以**必须**在第一次命中空名单时打一条**告警日志**
  （`⚠️ 白名单为空 ⇒ 白名单不生效(放行一切)`），让运维看得见。
- 名单**一旦非空** ⇒ **严格生效**（fail-closed）。
- ⚠️ **按状态翻转告警,不是「一辈子只告警一次」** —— 「**空 → 有 → 空**」的**第二次变空必须再告警一次**,
  否则白名单**静默 fail-open**(放行一切)而日志里一条新告警都没有。
  ⇒ 同一个「空」状态只告警一次;**翻转**时再告警。
- ⚠️ **告警前必须在写锁内复查「名单是不是真的空」** —— 判定方拿的是**快照**,
  这中间名单可能已经被推成非空 ⇒ 那时的告警是**误报**,
  而**误报比不告警更坏**:它把「已经告警过空」置上 ⇒ **下一次真变空就不再告警**
  ⇒ **静默 fail-open** 复现。

**L7 —— 名单条目分两类：CIDR 与精确身份。**
- 含 `/` ⇒ 必须是**合法的 CIDR**（`netip.ParsePrefix`）⇒ **v4 或 v6**；
  ⚠️ **不接受 `::ffff:…` 那种 v4-mapped 写法**（少见的歧义）⇒ 直接报错，让人改写成 v4。
- 不含 `/` ⇒ 若是合法 IP ⇒ **归一化**（`Unmap` + **去 IPv6 zone**）后当**精确条目**；
  否则 ⇒ 当作**精确身份**原样保留（**留给 P4-5 的 token id**）。
- ⚠️ **精确条目也要去掉 IPv6 zone**（`fe80::1%eth0` ⇒ `fe80::1`）—— 客户端侧的 zone 已被
  `clientAddr` 剥掉（Task 1 的修复轮 1）⇒ 名单侧不剥就是**两边口径不对称**
  ⇒ 那种条目**永远匹配不上**客户端 ⇒ 该客户端被**永久 403**。
- ⚠️ **CIDR 条目带 zone 是不合法的**（`netip.ParsePrefix` 直接报错）⇒ 整份名单不生效。
⇒ 一份名单同时支持「按网段放行」与「按身份放行」。

**L8 —— 热更新：整份原子替换，解析失败则整份不生效。**
`SetWhitelist(items []string) error`：**先全部解析**，任一条非法 ⇒ **返回错误并保留旧名单**。
⇒ **半份生效的白名单比不生效更危险**（你以为放行了 A，其实没放行 B）。
⚠️ 错误信息里**不回显条目内容**（只说「第几条非法」）—— 名单将来可能装敏感值。

**L9 —— 读多写少：一个 `sync.RWMutex` + 判定走读锁。**
热更新极低频、判定极高频 ⇒ 判定走 `RLock`，更新走 `Lock` ⇒ 热更新不会阻塞在途请求。

**L10 —— 一次判定只取一次快照。**
判定在**同一个读锁内**完成 ⇒ 热更新不会让一次判定看到「半新半旧」的名单。

**L11 —— 客户端地址解析不出来 ⇒ 白名单拒绝（fail-closed）。**
「认不出客户端是谁」不该放行 ⇒ 解析失败 ⇒ **403**。
（限流那边仍按旧口径 fail-open ⇒ **用「不带端口的 host」当 key**。）
⚠️ **必须是「不带端口的 host」** —— 带着端口的话，同一个客户端换个源端口就换一个桶
⇒ **per-key 限流会被绕开**；丢掉端口 ⇒ 退化成一个**共享**的桶（宁可过严，不可放过）。
⇒ 这**正是 P4-3 落地前 `defaultRateLimitKey` 的口径**（`net.SplitHostPort` 取 host ⇒ 端口被丢掉）。

**L12 —— 白名单与限流是两道独立的门。**
白名单拒 **403**、限流拒 **429**；白名单拒的请求**不消耗令牌**（L4）⇒ 两道门各司其职。

**L13 —— 白名单只作用于 `POST /v1/images/generations`（目前唯一的端点）。**
判定放在 `handleImages` 里（不是 `ServeHTTP` 的路径检查里）⇒
将来出现「不该受白名单约束」的公开端点（如健康检查）时，**显式豁免**即可。

**L14 —— 白名单允许热更新，但**跨节点不原子**。**
`SetWhitelist` 是**单节点**的 ⇒ 多 VPS 部署时各节点**各自生效** ⇒
配置下发（P5-2）时有一个短暂窗口，各节点名单不完全一致 ⇒ 见 §七。

**L15 —— 非目标（明确不做）。**
不做 per-token 白名单（P4-5）、不做集中式名单（P5-2）、不做 UA / 地理库 / 指纹识别、
不把「见过的 IP」自动加白、不做端口或协议级过滤、不做 IPv4-mapped CIDR 的兼容。
## 三、参考实现（**照抄**）

### 3.1 新建 `internal/gateway/clientaddr.go` —— **全文照抄**

```go
package gateway

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
)

// errNoClientAddr 表示「认不出客户端地址」。
//
// ⚠️ **这个错误只在本包内流转** —— 它不会进任何对外的响应文本。
var errNoClientAddr = errors.New("认不出客户端地址")

// clientAddr 取这个请求的客户端地址。
//
// ⚠️ **只认 RemoteAddr** —— X-Forwarded-For / X-Real-IP 都是可伪造的头,
// 认了它们,白名单与限流就都成了摆设(L3)。
// ⚠️ **全仓唯一一处解析客户端地址的地方** —— 白名单与限流共用它(L2);
// 以后要支持「部署在已知代理后面」,只改这一个函数。
func clientAddr(r *http.Request) (netip.Addr, error) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, errNoClientAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, errNoClientAddr
	}
	// ⚠️ **去掉 zone** —— zone 是本地网卡的名字,不是客户端身份的一部分;
	// 留着它 ⇒ netip.Prefix.Contains 对带 zone 的地址**恒为 false**
	// ⇒ 白名单会把走 link-local 的 v6 客户端**误判成 403**。
	addr = addr.WithZone("")
	// ⚠️ **Unmap** —— ::ffff:1.2.3.4 与 1.2.3.4 是同一个客户端,
	// 不归一化就会被当成两个不同的 key。
	return addr.Unmap(), nil
}

// clientHost 在**认不出 IP** 时给出「不带端口的原始 host」。
//
// ⚠️ **口径必须与 P4-3 落地前的 defaultRateLimitKey 逐字一致** ——
// 那时是 `net.SplitHostPort` 取 host ⇒ **端口被丢掉**。
// ⚠️ **必须丢掉端口** —— 带着端口的话,同一个客户端换个源端口就换一个桶
// ⇒ **per-key 限流会被绕开**;丢掉端口 ⇒ 退化成一个**共享**的桶(宁可过严,不可放过)。
func clientHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
```

### 3.2 新建 `internal/gateway/whitelist.go` —— **全文照抄**

```go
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
```

### 3.3 改 `internal/gateway/limiter.go` —— **一处 + 删一个导入**

把 `defaultRateLimitKey` 换成下面这版（**其余一字不动**）：

```go
// defaultRateLimitKey 用远端 IP 当桶的键。
//
// ⚠️ **不认 X-Forwarded-For** —— 那是个可伪造的头,认它等于把限流白送出去。
// ⚠️ **和白名单共用 clientAddr** —— 两边看的是同一个地址(L2)。
// ⚠️ **同一个 NAT 后面的多个客户端会共用一个桶** —— P4-5 的 token 落地后应尽快切到按 token 分桶。
func defaultRateLimitKey(r *http.Request) string {
	addr, err := clientAddr(r)
	if err != nil {
		// ⚠️ **认不出地址就用「不带端口的 host」当 key** —— 与 P4-3 落地前逐字同口径:
		// 退化成一个**共享**的桶(而不是「每个源端口一个桶」—— 那会被绕开)。
		return clientHost(r)
	}
	return addr.String()
}
```

⚠️ **同时删掉 `limiter.go` 的 `"net"` 导入** —— 改完之后 `net` 包在 `limiter.go` 里**没人用了**
（留着会编译不过:`imported and not used`）。

### 3.4 改 `internal/gateway/server.go` —— **四处**

**① `Server` 结构体**（在 `rateLimitKey` 那行后面加一行）：

```go
	// rateLimitKey 决定请求算在哪个桶上;nil ⇒ 用远端 IP(L2)。
	rateLimitKey RateLimitKeyFunc
	// whitelist 是白名单;nil ⇒ **不启用白名单**(放行一切)。
	whitelist *Whitelist
```

**② `ServerOptions`**（在 `RateLimitKey` 字段后面加一块）：

```go
	// RateLimitKey 决定「这个请求算谁头上」;nil ⇒ 用远端 IP。
	//
	// ⚠️ **P4-5 会把它换成按 token id** —— 那是「per-token 限流」的接入口(L2/L13)。
	RateLimitKey RateLimitKeyFunc
	// Whitelist 是白名单;nil ⇒ **不启用白名单**(放行一切)。
	//
	// ⚠️ **判定主体在白名单自己身上**(WhitelistOptions.Key)——
	// P4-5 造一个按 token id 判定的白名单塞进来即可。
	Whitelist *Whitelist
```

**③ `NewServer`**（在 `return &Server{…}` 里加一行）：

```go
	return &Server{
		pool:         p,
		client:       c,
		now:          now,
		logger:       opts.Logger,
		maxAttempts:  opts.MaxAttempts,
		limiter:      opts.Limiter,
		rateLimitKey: key,
		whitelist:    opts.Whitelist,
	}, nil
```

**④ `handleImages`**（在 `ctx := r.Context()` 之后、读 body 之前插进去）：

```go
	// ⚠️ **白名单在最前面** —— 不在名单里的请求连请求体都不读(L4):
	// 不消耗限流令牌、不领号、不解析参数。
	if s.whitelist != nil && !s.whitelist.Allowed(r) {
		writeIPNotAllowed(w)
		return
	}
```

### 3.5 **不许改**的文件

- `internal/gateway/openai.go` —— 协议层一个字不动（本卡复用它的 `writeJSON` / `ErrorResponse` / `ErrorDetail`）。
- `internal/gateway/server_test.go` / `limiter_test.go` / `images_test.go` —— **一条既有用例都不许动**（P4-1 / P4-2 / P4-3 的语义不许变）。
- `internal/pool/**`、`internal/imgapi/**`、`internal/auth/**` —— 本卡与它们无关。
- `go.mod` / `go.sum` —— **不许加依赖**（`net/netip` 是标准库）。

---

## 四、端到端链路（本卡要证明的那条）

```
POST /v1/images/generations
  ↓
ServeHTTP:  路径不对 → 404;方法不对 → 405
  ↓
handleImages:
  ① **白名单判定**(本卡新增)—— 不在名单里 ⇒ **403 ip_not_allowed**
       · 名单为空        ⇒ 放行一切(并告警一次)
       · 认不出客户端地址 ⇒ 拒绝(403)
  ② 读 body(≤ 1 MiB) → 400
  ③ 解析请求体 → 400
  ④ **限流判定**(P4-3)—— 超限 ⇒ **429 rate_limit_error**
  ⑤ generateAll:拆 n 个子请求,每个子请求换号重试
  ⑥ 200
```

**两道门的关系**（本卡最核心的一条）：

| | 白名单（P4-4） | 限流（P4-3） |
|---|---|---|
| 拒的状态码 | **403** | **429** |
| `type` | `ip_not_allowed` | `rate_limit_error` |
| `code` | `ip_not_allowed` | `rate_limit_exceeded` |
| 拒的时候扣限流令牌吗 | **不扣**(先于限流) | — |
| 拒的时候领号吗 | **不领**(先于取号) | **不领**(先于取号) |
| 判定主体 | `WhitelistKeyFunc`(默认来源 IP) | `RateLimitKeyFunc`(默认来源 IP) |
| 空/关 | 白名单为空 ⇒ 放行 | 没装限流器 ⇒ 不限流 |

⇒ **两道门各自独立、各自可关** ⇒ P4-4 可以单独上线,不必等 P4-3;反过来也一样。

---

## 五、测试用例表（**逐条都要有**）

### 5.1 本卡新增的用例

| 编号 | 用例 | 前置 | 动作 | 期望 |
|---|---|---|---|---|
| T44.1 | `TestClientAddrParsesRemoteAddr` | — | `clientAddr` 传 `"192.0.2.7:5555"` / `"[2001:db8::1]:443"` / `"[fe80::1%eth0]:443"` | `192.0.2.7` / `2001:db8::1` / **`fe80::1`(zone 必须被去掉)** |
| T44.2 | `TestClientAddrRejectsUnparseableAddr` | — | `clientAddr` 传 `"not-an-address"` / `"example.com:80"` / `""` / `"192.0.2.1"` | **每次都报错**,且 **`errors.Is(err, errNoClientAddr)` 为真** |
| T44.3 | `TestClientAddrUnmapsV4Mapped` | — | `clientAddr(RemoteAddr="[::ffff:192.0.2.7]:5555")` | 得到 `192.0.2.7`(归一化) |
| T44.4 | `TestClientAddrIgnoresForwardedFor` | 请求带 `X-Forwarded-For` / `X-Real-IP` | `clientAddr` | 仍得到 `192.0.2.7`(**不认可伪造的头**) |
| T44.5 | `TestDefaultRateLimitKeyUsesClientAddr` | — | `defaultRateLimitKey` 五种输入 | `"192.0.2.7"` / `"192.0.2.7"`(v4-mapped) / `"garbage"`(切不开 ⇒ 原始串) / **`"example.com"`(主机名 ⇒ 不带端口,两次都相同)** |
| T44.6 | `TestWhitelistRejectsUnknownIP` | 名单 `["192.0.2.1"]` | 从 `198.51.100.9` 发一次 | **403**;`type=ip_not_allowed`;`code=ip_not_allowed`;**响应体不含 `198.51.100.9`** |
| T44.7 | `TestWhitelistAllowsListedIP` | 名单 `["192.0.2.1"]` | 从 `192.0.2.1` 发一次 | **200** |
| T44.8 | `TestWhitelistMatchesIPv4CIDR` | 名单 `["192.0.2.0/24"]` | 分别从 `192.0.2.55` / `198.51.100.9` 发 | 前者 **200**,后者 **403** |
| T44.9 | `TestWhitelistMatchesIPv6CIDR` | 名单 `["2001:db8::/32"]` | 分别从 `2001:db8::1` / `2001:db9::1` 发 | 前者 **200**,后者 **403** |
| T44.10 | `TestWhitelistEmptyListAllowsAll` | 名单为空 + 挂 logger | 从任意 IP 发 **两次** | 两次都 **200**;日志里有「白名单为空」;**且只打一次** |
| T44.11 | `TestWhitelistHotUpdateAddsEntry` | 名单 `["192.0.2.1"]` | 先发一次(403)⇒ `SetWhitelist(["192.0.2.1","198.51.100.9"])` ⇒ 再发一次 | 先 403,后 **200** |
| T44.12 | `TestWhitelistHotUpdateRemovesEntry` | 名单 `["192.0.2.1","198.51.100.9"]` | 先发一次(200)⇒ `SetWhitelist(["192.0.2.1"])` ⇒ 再发一次 | 先 200,后 **403** |
| T44.13 | `TestWhitelistRejectsInvalidEntryAndKeepsOld` | 名单 `["192.0.2.1"]` | `SetWhitelist(["192.0.2.1","not-a-cidr/24"])` | **返回错误**;**错误里不含 `not-a-cidr`**;**旧名单原样还在**(在的仍 200,不在的仍 403) |
| T44.14 | `TestWhitelistCheckHappensBeforeRateLimit` | 装了限流器 + 白名单 | 从不在名单的 IP 发一次 | **403**;**限流器一个桶都没建**(`len(lim.buckets)==0`);**全局令牌没被扣** |
| T44.15 | `TestWhitelistCheckHappensBeforeAcquire` | 白名单 + 假号池 | 从不在名单的 IP 发一次 | **403**;**`acquireCalls` 没变** |
| T44.16 | `TestWhitelistIgnoresForwardedFor` | 名单 `["192.0.2.1"]` | 从 `198.51.100.9` 发,**带 `X-Forwarded-For: 192.0.2.1`** | **403**(XFF 不能放行) |
| T44.17 | `TestWhitelistDeniesUnparseableClientAddr` | 名单 `["192.0.2.1"]` | 从 `RemoteAddr="garbage"` 发一次 | **403** |
| T44.18 | `TestWhitelistNormalizesV4MappedAddr` | 名单 `["192.0.2.0/24"]` | 分别从 `192.0.2.7` / `[::ffff:192.0.2.7]` 发 | **两次都 200**(两种写法是同一个客户端) |
| T44.19 | `TestWhitelistAndLimiterShareClientAddr` | 装了限流器 + 白名单 `["192.0.2.0/24"]` | 从 `192.0.2.7` 发一次 | **200**;**限流器的桶键就是 `"192.0.2.7"`** |
| T44.20 | `TestWhitelistMatchesExactIdentity` | 自定义 key 返回 `(零地址, "tok_abc", nil)` | 名单 `["tok_abc"]` 与 `["tok_xyz"]` 各发一次 | 前者 **200**,后者 **403**(P4-5 的口子) |
| T44.21 | 精确 IP 条目**剥掉 IPv6 zone** ⇒ 名单写 `fe80::1%eth0` 也能匹配上客户端 | `whitelist_test.go`:白名单 `["fe80::1%eth0"]`,客户端 `[fe80::1%eth0]:1234` | T44.21 | 带 zone 的精确条目没剥 zone ⇒ 客户端侧已被剥 ⇒ **匹配不上** ⇒ 403 断言失败 |
| T44.22 | 名单「空 → 有 → 空」⇒ **第二次变空要再告警一次** | `whitelist_test.go`:空名单 ⇒ 推一份有效名单 ⇒ 再清空 | T44.22 | 告警只打「一辈子一次」⇒ 第二次变空**静默 fail-open** ⇒ 告警次数断言失败 |
| T44.23 | **迟到的**空名单告警(快照已过期)⇒ **不误报、也不置位** | `whitelist_test.go`:名单先空 ⇒ 手工把 `entries` 换成非空 ⇒ 再调 `warnEmpty` | T44.23 | 误报把「已经告警过空」置上 ⇒ **下一次真变空不再告警** ⇒ 告警次数断言失败 |

### 5.2 **不许改**的既有用例

P4-1 / P4-2 / P4-3 的**全部**用例（本卡没改它们的语义 ⇒ 必须原样绿）：
`server_test.go` 的全部、`images_test.go` 的全部、`limiter_test.go` 的 T43.1~T43.17。
⚠️ **特别不许动 T43.9**（`TestServerWithoutLimiter` —— 限流器可为 nil）与 **T43.15**
（`TestServerRateLimitCheckHappensBeforeAcquire`）—— 本卡的 T44.14 / T44.15 是它们的**白名单版孪生**。

### 5.3 测试用的新假件

| 假件 | 放哪 | 作用 |
|---|---|---|
| `newAddrReq(remoteAddr string) *http.Request` | `clientaddr_test.go` | 造一个指定远端地址的请求 |
| `postFrom(t, s, remoteAddr, body) *httptest.ResponseRecorder` | `whitelist_test.go` | 从指定 IP 发一次请求 |
| `newWLServer(t, p, c, wl, lim) *Server` | `whitelist_test.go` | 造一个装了白名单(可选装限流器)的网关 |
| `wlServer(t, items, opts) *Server` | `whitelist_test.go` | 造一个只装了白名单的网关(白名单条目非法时直接失败) |

⚠️ **不许重复定义**同包已有的 `postJSON` / `postLimit` / `newTestServer` / `newLimitedServer` /
`okFactory` / `okClient` / `fakePool` / `fakeImageClient` / `fixedNow` / `fakeClock` / `newFakeClock` /
`testLimitCfg` / `imgResult` —— 重复定义会**编译不过**。

### 5.4 新建 `internal/gateway/clientaddr_test.go` —— **全文照抄**

```go
package gateway

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// newAddrReq 造一个指定远端地址的请求。
//
// ⚠️ **httptest.NewRequest 的默认 RemoteAddr 是 "192.0.2.1:1234"** ——
// 要测别的地址就得自己改。
func newAddrReq(remoteAddr string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, ImagesPath, nil)
	req.RemoteAddr = remoteAddr
	return req
}

// T44.1 —— clientAddr 解析 host:port。
func TestClientAddrParsesRemoteAddr(t *testing.T) {
	addr, err := clientAddr(newAddrReq("192.0.2.7:5555"))
	if err != nil {
		t.Fatalf("解析远端地址: %v", err)
	}
	if addr.String() != "192.0.2.7" {
		t.Fatalf("地址 = %q,想要 %q", addr.String(), "192.0.2.7")
	}
	// ⚠️ **纯 IPv6** —— 不是 v4-mapped 的那条正常 v6 路径。
	v6, err := clientAddr(newAddrReq("[2001:db8::1]:443"))
	if err != nil {
		t.Fatalf("解析 IPv6 地址: %v", err)
	}
	if v6.String() != "2001:db8::1" {
		t.Fatalf("IPv6 地址 = %q,想要 %q", v6.String(), "2001:db8::1")
	}
	// ⚠️ **zone 必须被去掉** —— zone 是本地网卡名,不是客户端身份;
	// 留着它 ⇒ netip.Prefix.Contains 恒为 false ⇒ 白名单会误判 403。
	zoned, err := clientAddr(newAddrReq("[fe80::1%eth0]:443"))
	if err != nil {
		t.Fatalf("解析带 zone 的 IPv6 地址: %v", err)
	}
	if zoned.String() != "fe80::1" {
		t.Fatalf("带 zone 的地址 = %q,想要 %q(zone 必须被去掉)", zoned.String(), "fe80::1")
	}
}

// T44.2 —— clientAddr 解析不出来 ⇒ 报错。
func TestClientAddrRejectsUnparseableAddr(t *testing.T) {
	for _, addr := range []string{"not-an-address", "example.com:80", "", "192.0.2.1"} {
		_, err := clientAddr(newAddrReq(addr))
		if err == nil {
			t.Fatalf("远端地址 %q 解析失败却没报错", addr)
		}
		// ⚠️ **必须是哨兵错误** —— Task 2 的 fail-closed 分支靠它区分「认不出地址」。
		if !errors.Is(err, errNoClientAddr) {
			t.Fatalf("远端地址 %q 的错误 = %v,想要 %v", addr, err, errNoClientAddr)
		}
	}
}

// T44.3 —— clientAddr 归一化 v4-mapped 地址。
func TestClientAddrUnmapsV4Mapped(t *testing.T) {
	addr, err := clientAddr(newAddrReq("[::ffff:192.0.2.7]:5555"))
	if err != nil {
		t.Fatalf("解析 v4-mapped 地址: %v", err)
	}
	if addr.String() != "192.0.2.7" {
		t.Fatalf("v4-mapped 地址 = %q,想要 %q", addr.String(), "192.0.2.7")
	}
}

// T44.4 —— clientAddr 不认 X-Forwarded-For。
func TestClientAddrIgnoresForwardedFor(t *testing.T) {
	req := newAddrReq("192.0.2.7:5555")
	req.Header.Set("X-Forwarded-For", "10.0.0.1")
	req.Header.Set("X-Real-IP", "10.0.0.2")
	addr, err := clientAddr(req)
	if err != nil {
		t.Fatalf("解析远端地址: %v", err)
	}
	if addr.String() != "192.0.2.7" {
		t.Fatalf("带 XFF 的请求地址 = %q,想要 %q(不该认可伪造的头)", addr.String(), "192.0.2.7")
	}
}

// T44.5 —— defaultRateLimitKey 走 clientAddr;切不开端口时退回原始串,切得开但 host 不是 IP 时退回不带端口的 host。
func TestDefaultRateLimitKeyUsesClientAddr(t *testing.T) {
	if got := defaultRateLimitKey(newAddrReq("192.0.2.7:5555")); got != "192.0.2.7" {
		t.Fatalf("限流的键 = %q,想要 %q", got, "192.0.2.7")
	}
	if got := defaultRateLimitKey(newAddrReq("[::ffff:192.0.2.7]:5555")); got != "192.0.2.7" {
		t.Fatalf("v4-mapped 的限流键 = %q,想要 %q", got, "192.0.2.7")
	}
	if got := defaultRateLimitKey(newAddrReq("garbage")); got != "garbage" {
		t.Fatalf("解析失败时限流的键 = %q,想要原始串 %q", got, "garbage")
	}
	// ⚠️ **认不出 IP 时必须去掉端口** —— 带着端口的话,同一个客户端换个源端口
	// 就换一个桶 ⇒ **per-key 限流会被绕开**。
	if got := defaultRateLimitKey(newAddrReq("example.com:1234")); got != "example.com" {
		t.Fatalf("主机名地址的限流键 = %q,想要不带端口的 %q", got, "example.com")
	}
	if got := defaultRateLimitKey(newAddrReq("example.com:5678")); got != "example.com" {
		t.Fatalf("主机名地址的限流键 = %q,想要不带端口的 %q", got, "example.com")
	}
}
```

### 5.5 新建 `internal/gateway/whitelist_test.go` —— **全文照抄**

```go
package gateway

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/pool"
)

// postFrom 发一次来自指定远端地址的 POST。
func postFrom(t *testing.T, s *Server, remoteAddr, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(body))
	req.RemoteAddr = remoteAddr
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

// newWLServer 造一个装了白名单(可选装限流器)的网关。
func newWLServer(t *testing.T, p AccountPool, c ClientFactory, wl *Whitelist, lim *Limiter) *Server {
	t.Helper()
	s, err := NewServer(p, c, ServerOptions{
		Now:       func() time.Time { return fixedNow },
		Whitelist: wl,
		Limiter:   lim,
	})
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}
	return s
}

// wlServer 造一个只装了白名单的网关(白名单条目非法时直接失败)。
func wlServer(t *testing.T, items []string, opts WhitelistOptions) *Server {
	t.Helper()
	wl, err := NewWhitelist(items, opts)
	if err != nil {
		t.Fatalf("造白名单: %v", err)
	}
	return newWLServer(t, &fakePool{account: pool.Account{ID: 7}}, okFactory(okClient()), wl, nil)
}

// T44.6 —— 不在名单里的 IP ⇒ 403 + ip_not_allowed,且不回显 IP。
func TestWhitelistRejectsUnknownIP(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.1"}, WhitelistOptions{})
	rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d,想要 403", rec.Code)
	}
	var resp ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应: %v", err)
	}
	if resp.Error.Type != kindIPNotAllowed {
		t.Fatalf("type = %q,想要 %q", resp.Error.Type, kindIPNotAllowed)
	}
	if resp.Error.Code != codeIPNotAllowed {
		t.Fatalf("code = %v,想要 %q", resp.Error.Code, codeIPNotAllowed)
	}
	// ⚠️ **不许回显 IP** —— IP 可伪造,回显只会告诉攻击者他被拒了。
	if strings.Contains(rec.Body.String(), "198.51.100.9") {
		t.Fatalf("响应里回显了客户端 IP: %s", rec.Body.String())
	}
}

// T44.7 —— 在名单里的 IP ⇒ 放行。
func TestWhitelistAllowsListedIP(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.1"}, WhitelistOptions{})
	rec := postFrom(t, s, "192.0.2.1:1234", `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200", rec.Code)
	}
}

// T44.8 —— CIDR(v4):网段内放行,网段外拒绝。
func TestWhitelistMatchesIPv4CIDR(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.0/24"}, WhitelistOptions{})
	if rec := postFrom(t, s, "192.0.2.55:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("网段内的地址被拒了,状态码 = %d", rec.Code)
	}
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("网段外的地址没被拒,状态码 = %d", rec.Code)
	}
}

// T44.9 —— CIDR(v6):网段内放行,网段外拒绝。
func TestWhitelistMatchesIPv6CIDR(t *testing.T) {
	s := wlServer(t, []string{"2001:db8::/32"}, WhitelistOptions{})
	if rec := postFrom(t, s, "[2001:db8::1]:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("v6 网段内的地址被拒了,状态码 = %d", rec.Code)
	}
	if rec := postFrom(t, s, "[2001:db9::1]:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("v6 网段外的地址没被拒,状态码 = %d", rec.Code)
	}
}

// T44.10 —— 空名单 ⇒ 放行一切(且只告警一次)。
func TestWhitelistEmptyListAllowsAll(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)
	s := wlServer(t, nil, WhitelistOptions{Logger: logger})
	for i := 0; i < 2; i++ {
		rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("空名单时请求被拒了,状态码 = %d", rec.Code)
		}
	}
	if !strings.Contains(buf.String(), "白名单为空") {
		t.Fatalf("空名单时没有告警,日志 = %q", buf.String())
	}
	if n := strings.Count(buf.String(), "白名单为空"); n != 1 {
		t.Fatalf("告警打了 %d 次,想要 1 次", n)
	}
}

// T44.11 —— 热更新:加一条 ⇒ 新 IP 放行。
func TestWhitelistHotUpdateAddsEntry(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.1"}, WhitelistOptions{})
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("更新前不该放行,状态码 = %d", rec.Code)
	}
	wl := s.whitelist
	if err := wl.SetWhitelist([]string{"192.0.2.1", "198.51.100.9"}); err != nil {
		t.Fatalf("热更新: %v", err)
	}
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("更新后该放行,状态码 = %d", rec.Code)
	}
}

// T44.12 —— 热更新:删一条 ⇒ 原 IP 被拒。
func TestWhitelistHotUpdateRemovesEntry(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.1", "198.51.100.9"}, WhitelistOptions{})
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("更新前该放行,状态码 = %d", rec.Code)
	}
	wl := s.whitelist
	if err := wl.SetWhitelist([]string{"192.0.2.1"}); err != nil {
		t.Fatalf("热更新: %v", err)
	}
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("更新后不该放行,状态码 = %d", rec.Code)
	}
}

// T44.13 —— 非法条目 ⇒ 报错且旧名单原样保留。
func TestWhitelistRejectsInvalidEntryAndKeepsOld(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.1"}, WhitelistOptions{})
	wl := s.whitelist
	err := wl.SetWhitelist([]string{"192.0.2.1", "not-a-cidr/24"})
	if err == nil {
		t.Fatalf("非法网段却收下了")
	}
	// ⚠️ **错误里不许回显条目内容**。
	if strings.Contains(err.Error(), "not-a-cidr") {
		t.Fatalf("错误里回显了名单条目: %v", err)
	}
	// ⚠️ **旧名单原样还在**。
	if rec := postFrom(t, s, "192.0.2.1:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("旧名单没保留,状态码 = %d", rec.Code)
	}
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("旧名单没保留,状态码 = %d", rec.Code)
	}
}

// T44.14 —— 白名单在限流之前 ⇒ 被拒的请求不消耗限流令牌。
func TestWhitelistCheckHappensBeforeRateLimit(t *testing.T) {
	clk := newFakeClock()
	lim, err := NewLimiter(testLimitCfg(0.0001, 10), clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	wl, err := NewWhitelist([]string{"192.0.2.1"}, WhitelistOptions{})
	if err != nil {
		t.Fatalf("造白名单: %v", err)
	}
	s := newWLServer(t, &fakePool{account: pool.Account{ID: 7}}, okFactory(okClient()), wl, lim)
	rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d,想要 403", rec.Code)
	}
	// ⚠️ **限流器一个桶都没建** —— 说明压根没走到限流那一步。
	if len(lim.buckets) != 0 {
		t.Fatalf("被白名单拒的请求还是走了限流(桶数 = %d)", len(lim.buckets))
	}
	if lim.global.tokens != float64(lim.cfg.GlobalBurst) {
		t.Fatalf("全局令牌被扣了: %v", lim.global.tokens)
	}
}

// T44.15 —— 白名单在取号之前 ⇒ 被拒的请求一个号都不领。
func TestWhitelistCheckHappensBeforeAcquire(t *testing.T) {
	p := &fakePool{account: pool.Account{ID: 7}}
	wl, err := NewWhitelist([]string{"192.0.2.1"}, WhitelistOptions{})
	if err != nil {
		t.Fatalf("造白名单: %v", err)
	}
	s := newWLServer(t, p, okFactory(okClient()), wl, nil)
	before := p.acquireCalls
	rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d,想要 403", rec.Code)
	}
	if p.acquireCalls != before {
		t.Fatalf("被白名单拒的请求还是领了号(Acquire %d -> %d)", before, p.acquireCalls)
	}
}

// T44.16 —— 白名单不认 X-Forwarded-For。
func TestWhitelistIgnoresForwardedFor(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.1"}, WhitelistOptions{})
	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(`{"prompt":"一只猫"}`))
	req.RemoteAddr = "198.51.100.9:1234"
	req.Header.Set("X-Forwarded-For", "192.0.2.1")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("带 XFF 的请求不该被放行,状态码 = %d", rec.Code)
	}
}

// T44.17 —— 认不出客户端地址 ⇒ 拒绝。
func TestWhitelistDeniesUnparseableClientAddr(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.1"}, WhitelistOptions{})
	rec := postFrom(t, s, "garbage", `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("认不出客户端地址却放行了,状态码 = %d", rec.Code)
	}
}

// T44.18 —— v4-mapped 归一化:两种写法判定一致。
func TestWhitelistNormalizesV4MappedAddr(t *testing.T) {
	s := wlServer(t, []string{"192.0.2.0/24"}, WhitelistOptions{})
	if rec := postFrom(t, s, "192.0.2.7:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("v4 写法被拒了,状态码 = %d", rec.Code)
	}
	if rec := postFrom(t, s, "[::ffff:192.0.2.7]:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("v4-mapped 写法被拒了,状态码 = %d", rec.Code)
	}
}

// T44.19 —— 白名单与限流看的是同一个地址。
func TestWhitelistAndLimiterShareClientAddr(t *testing.T) {
	clk := newFakeClock()
	lim, err := NewLimiter(testLimitCfg(0.0001, 10), clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	wl, err := NewWhitelist([]string{"192.0.2.0/24"}, WhitelistOptions{})
	if err != nil {
		t.Fatalf("造白名单: %v", err)
	}
	s := newWLServer(t, &fakePool{account: pool.Account{ID: 7}}, okFactory(okClient()), wl, lim)
	if rec := postFrom(t, s, "192.0.2.7:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200", rec.Code)
	}
	// ⚠️ **限流的桶键就是归一化后的地址** —— 两边同源。
	if _, ok := lim.buckets["192.0.2.7"]; !ok {
		t.Fatalf("限流的桶键不是归一化后的地址,桶 = %v", lim.buckets)
	}
}

// T44.21 —— 精确 IP 条目**剥掉 IPv6 zone**。
//
// ⚠️ **客户端侧的 zone 已被 clientAddr 剥掉** ⇒ 名单侧也要剥 ⇒ 两边口径一致。
func TestWhitelistStripsZoneFromExactEntry(t *testing.T) {
	s := wlServer(t, []string{"fe80::1%eth0"}, WhitelistOptions{})
	if rec := postFrom(t, s, "[fe80::1%eth0]:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("带 zone 的精确条目没匹配上,状态码 = %d", rec.Code)
	}
}

// T44.23 —— **迟到的**空名单告警(快照已过期)⇒ **不误报、也不置位**。
//
// ⚠️ **置位比误报更危险** —— 误报把「已经告警过空」置上,
// 下一次**真变空**就不告警了 ⇒ **静默 fail-open** 复现。
//
// ⚠️ **白盒用例**:同包测试**直接驱动内部状态**,把那个窄窗口**确定性地**复现出来
// (压测式的并发用例会 flaky ⇒ 钉不住)。
func TestWhitelistDoesNotWarnOnStaleEmptySnapshot(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)
	wl, err := NewWhitelist(nil, WhitelistOptions{Logger: logger})
	if err != nil {
		t.Fatalf("造白名单: %v", err)
	}
	// ⚠️ **模拟**「Allowed 取到空快照 ⇒ 然后名单被推成非空 ⇒ 才轮到 warnEmpty 取锁」。
	entries, err := parseWhitelistEntries([]string{"192.0.2.1"})
	if err != nil {
		t.Fatalf("造条目: %v", err)
	}
	wl.mu.Lock()
	wl.entries = entries
	wl.mu.Unlock()
	// 这次 warnEmpty 看到的名单**非空** ⇒ 不该告警、也不该置位。
	wl.warnEmpty()
	if strings.Contains(buf.String(), "白名单为空") {
		t.Fatalf("名单其实非空却告警了,日志 = %q", buf.String())
	}
	// ⚠️ **关键**:因为没有置位,下一次**真变空**必须**再**告警。
	if err := wl.SetWhitelist(nil); err != nil {
		t.Fatalf("热更新: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(`{"prompt":"一只猫"}`))
	req.RemoteAddr = "198.51.100.9:1234"
	if !wl.Allowed(req) {
		t.Fatalf("空名单时不该拒绝")
	}
	if n := strings.Count(buf.String(), "白名单为空"); n != 1 {
		t.Fatalf("真变空后告警了 %d 次,想要 1 次", n)
	}
}

// T44.22 —— 名单「空 → 有 → 空」⇒ **第二次变空要再告警一次**。
//
// ⚠️ **白名单静默 fail-open 必须看得见** —— 只告警「一辈子一次」的话,
// 「空 → 有 → 空」的第二次变空就是**静默失效**,日志里一条新告警都没有。
func TestWhitelistWarnsAgainWhenListBecomesEmpty(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)
	s := wlServer(t, nil, WhitelistOptions{Logger: logger})
	// 第一次为空 ⇒ 告警一次。
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("空名单时请求被拒了,状态码 = %d", rec.Code)
	}
	if n := strings.Count(buf.String(), "白名单为空"); n != 1 {
		t.Fatalf("第一次为空时告警打了 %d 次,想要 1 次", n)
	}
	// 推一份有效名单 ⇒ 名单生效。
	if err := s.whitelist.SetWhitelist([]string{"192.0.2.1"}); err != nil {
		t.Fatalf("热更新: %v", err)
	}
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("名单生效后不该放行,状态码 = %d", rec.Code)
	}
	// 再清空 ⇒ 必须**再**告警一次。
	if err := s.whitelist.SetWhitelist(nil); err != nil {
		t.Fatalf("热更新: %v", err)
	}
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("名单又空了却没放行,状态码 = %d", rec.Code)
	}
	if n := strings.Count(buf.String(), "白名单为空"); n != 2 {
		t.Fatalf("第二次变空后告警一共打了 %d 次,想要 2 次", n)
	}
}

// T44.20 —— 精确身份条目生效(P4-5 的接入口)。
func TestWhitelistMatchesExactIdentity(t *testing.T) {
	key := func(r *http.Request) (netip.Addr, string, error) {
		return netip.Addr{}, "tok_abc", nil
	}
	s := wlServer(t, []string{"tok_abc"}, WhitelistOptions{Key: key})
	if rec := postFrom(t, s, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("身份匹配却没放行,状态码 = %d", rec.Code)
	}
	s2 := wlServer(t, []string{"tok_xyz"}, WhitelistOptions{Key: key})
	if rec := postFrom(t, s2, "198.51.100.9:1234", `{"prompt":"一只猫"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("身份不匹配却放行了,状态码 = %d", rec.Code)
	}
}
```

---

## 六、变异自证（**每条都要自己跑，交不出证据等于没做**）

⚠️ **协议**（与 P4-3 同款，**一条都不许放宽**）：
1. 在**仓库外**的副本上改（副本**不许放 `%TEMP%` 底下** —— Go 工具链在系统临时根下会拒绝 `go.mod`）；
2. 打上变异前**先打印锚点命中次数**（**≠ 1 立即中止**）；
3. 跑 `go test ./internal/gateway/ -count=1` ⇒ **必须红**；
4. ⚠️ **红的原因必须是「断言失败」** —— **编译失败 / panic 都算假红**（硬约束 #13）⇒
   这样的变异**不许硬凑**，回去把锚点与用例改到「能红得对」；
5. 用 **pristine 副本 `cp` 回去 + md5 比对**（⚠️ **全程不用 `git checkout --`**）⇒ 确认还原后仍全绿；
6. 副本用完**删掉**，**不许提交**。

| 编号 | 变异点 | 怎么改（锚点） | 期望红的用例 | 红的原因 |
|---|---|---|---|---|
| P44-M1 | 白名单判定**跑到限流之后** | `internal/gateway/server.go`:把 `if s.whitelist != nil && !s.whitelist.Allowed(r) {` 那一块**移到**限流判定块**之后** | T44.14 | 限流器建了桶、全局令牌被扣 ⇒ `len(lim.buckets) != 0` 断言失败 |
| P44-M2 | 白名单判定**跑到取号之后** | 同上:把那一块**移到** `s.generateAll(ctx, req)` **之后** | T44.15（**连带 T44.14**：整块挪到取号之后 ⇒ 也落到了限流之后） | 请求真的领了号 ⇒ `acquireCalls` 断言失败 |
| P44-M3 | **空名单改成拒一切** | `internal/gateway/whitelist.go`:锚点 `w.warnEmptyOnce()\n\t\treturn true` ⇒ 改成 `return false` | T44.10 | 空名单时请求变 403 ⇒ 状态码断言失败 |
| P44-M4 | **非法条目被跳过**(整份不生效的保证没了) | `internal/gateway/whitelist.go`:锚点 `entries, err := parseWhitelistEntries(items)\n\tif err != nil {\n\t\treturn err\n\t}` ⇒ **整块**换成 `entries, _ := parseWhitelistEntries(items)` ⚠️ **不能只删 `return err`** —— 那样 `err` 声明了却没用 ⇒ **编译失败 = 假红**(硬约束 #13) | T44.13 | `SetWhitelist` 不再报错 ⇒ `err == nil` 断言失败 |
| P44-M5 | **非 IP 条目被忽略**(P4-5 的口子没了) | `internal/gateway/whitelist.go`:锚点 `out = append(out, whitelistEntry{id: item})` ⇒ 改成 `continue` | T44.20 | 身份名单变空 ⇒ 空名单放行一切 ⇒ 本该 403 的那个变成了 200 |
| P44-M6 | **clientAddr 认 X-Forwarded-For** | `internal/gateway/clientaddr.go`:锚点 **整块四行**<br>`host, _, err := net.SplitHostPort(r.RemoteAddr)`<br>`if err != nil {`<br>`	return netip.Addr{}, errNoClientAddr`<br>`}`<br>⇒ **整块**换成<br>`host := r.Header.Get("X-Forwarded-For")`<br>`if host == "" {`<br>`	h, _, err := net.SplitHostPort(r.RemoteAddr)`<br>`	if err != nil {`<br>`		return netip.Addr{}, errNoClientAddr`<br>`	}`<br>`	host = h`<br>`}`<br>⚠️ **必须整块换** —— 只换第一行会留下 `err` 未定义 ⇒ **编译失败 = 假红** | T44.4 / T44.16 | 地址变成了 XFF 里的那个 ⇒ 地址断言失败 / 请求被放行 |
| P44-M7 | **网段条目恒真** | `internal/gateway/whitelist.go`:锚点 `return addr.IsValid() && e.prefix.Contains(addr)` ⇒ 改成 `return true` | T44.8 / T44.9 | 网段外的地址被放行 ⇒ 403 断言失败 |
| P44-M8 | **403 与限流的 429 混用** | `internal/gateway/whitelist.go`:锚点 `writeJSON(w, http.StatusForbidden, ErrorResponse{` ⇒ 改成 `http.StatusTooManyRequests` 并把 `kindIPNotAllowed` / `codeIPNotAllowed` 换成 `kindRateLimited` / `codeRateLimited` | T44.6（**连带其余期望 403 的用例**：实测 11 条一起红） | 状态码变成 429、`type` 变成 `rate_limit_error` ⇒ 断言失败 |
| P44-M9 | **认不出身份改成放行** | `internal/gateway/whitelist.go`:锚点 `addr, id, err := w.identity(r)\n\tif err != nil {\n\t\treturn false\n\t}` ⇒ 改成 `return true` | T44.17 | 认不出地址的请求被放行 ⇒ 403 断言失败 |
| P44-M10 | **去掉 v4-mapped 归一化** | `internal/gateway/clientaddr.go`:锚点 `return addr.Unmap(), nil` ⇒ 改成 `return addr, nil` | T44.3 / T44.18（**连带 T44.5**：限流的键也不归一化了） | 地址变成 `::ffff:192.0.2.7` ⇒ 地址断言失败 / 网段匹配不上 ⇒ 403 断言失败 |
| P44-M13 | **退化分支把源端口带上** | `internal/gateway/limiter.go`:锚点 `return clientHost(r)` ⇒ 改成 `return r.RemoteAddr` | T44.5 | 同一个主机的不同源端口拿到**不同的桶** ⇒ 键断言失败 |
| P44-M14 | **不退掉 IPv6 zone** | `internal/gateway/clientaddr.go`:锚点 `addr = addr.WithZone("")` ⇒ 改成 `addr = addr.WithZone(addr.Zone())`（= 原样保留 zone） | T44.1 | 带 zone 的地址原样返回 ⇒ `fe80::1` 断言失败 |

| P44-M15 | **精确 IP 条目不剥 zone**(名单侧与客户端侧口径不对称) | `internal/gateway/whitelist.go`:锚点 `addr = addr.WithZone("")` ⇒ 删掉这一行 | T44.21 | 名单写 `fe80::1%eth0`、客户端是 `fe80::1` ⇒ 匹配不上 ⇒ 403 断言失败 |
| P44-M16 | **空名单告警的状态翻转失效**(空名单时**每次请求都告警**) | `internal/gateway/whitelist.go`:锚点 **整块**<br>`already := w.emptyWarned`<br>`w.emptyWarned = true`<br>`w.mu.Unlock()`<br>`if already \|\| w.logger == nil {`<br>`\treturn`<br>`}`<br>⇒ **整块**换成<br>`w.mu.Unlock()`<br>`if w.logger == nil {`<br>`\treturn`<br>`}`<br>⚠️ **必须整块换** —— 只把 `if already \|\| w.logger == nil {` 改成 `if w.logger == nil {` 会留下 `already` 声明了却没用 ⇒ **编译失败 = 假红**(硬约束 #13) | T44.10 | 「一直为空 + 两次请求」告警打了 2 次 ⇒ 「只打一次」断言失败 |
| P44-M17 | **空名单告警不复查名单**(误报 + 吞掉下一次真告警) | `internal/gateway/whitelist.go`:锚点 = `warnEmpty` 里 **从 `w.mu.Lock()` 到 `already := w.emptyWarned` 的整段**（⚠️ **中间还有 4 行 `//` 注释**,锚点要**整段**取,别只按行首行尾挑）⇒ **整段**换成<br>`w.mu.Lock()`<br>`already := w.emptyWarned`<br>⚠️ **必须整段换** —— 只删 `if len(w.entries) != 0 {` 那几行会留下 `w.mu.Unlock()` 配对不上 ⇒ **编译失败 = 假红**(硬约束 #13) | T44.23 | 名单其实非空时也会告警 ⇒ 误报 ⇒ 置位 ⇒ 下一次真变空**不再告警** ⇒ 告警次数断言失败 |

⇒ **10 条,一条都不能少。** 每条都要在报告里留下：**锚点命中次数 / 变异后的真实失败输出 / 还原后的 md5**。
（**修复轮 1（Task 2）** 新增 **P44-M15 / P44-M16** ⇒ Task 2 的八条变 **10 条**。）

---

## 七、交给下游的义务（本卡只拍板，落地在别的卡）

- **P4-5（对外访问 token）** —— 本卡留了**三个**接入口：
  ① `WhitelistOptions.Key` 换成「按 token id」的 `WhitelistKeyFunc`；
  ② 白名单条目支持**非 IP 的精确身份**（T44.20 已证）；
  ③ 名字里**带斜杠**的条目一律当网段 ⇒ **P4-5 生成的 token id 不许带斜杠**；
  ④ token id **不许长得像 IP**（否则会被当成精确 IP 条目）⇒ id 要带固定前缀（如 `tok_`）。
- **P4-7（对外错误码定稿）** —— 本卡给的是 **403 / `type=ip_not_allowed` / `code=ip_not_allowed`**；
  限流那组是 **429 / `rate_limit_error` / `rate_limit_exceeded`** ⇒ **两组不许混**（P44-M8 就在盯这个）。
- **P5-2（配置下发 / 多 VPS）** —— `SetWhitelist` 是**单节点**热更新 ⇒ 多节点下发时各节点名单**可能短暂不一致**（L14）⇒
  跨节点一致性是 P5-2 的活，本卡**不提供**。
- **P5-1（共享存储）** —— 白名单的持久化 / 跨节点共享**不在本卡**。
- **将来要在已知反向代理后面部署** —— 只改 `internal/gateway/clientaddr.go` 的 `clientAddr` **一个函数** ⇒
  白名单与限流**同时**生效（L2/L3）—— 这正是 P4-3 §七 那句「两边必须一起改」被**结构化**掉的地方。

---

## 八、Task 划分

⚠️ **本卡有 2 个 Task。** 理由：Task 1（抽出 `clientaddr.go`）是**独立可验收**的重构，
Task 2（白名单本体 + 接线）依赖它 —— 但两者**都能单独过一遍评审**。

### Task 1: 抽出「客户端地址」的解析

**Files:**
- Create: `internal/gateway/clientaddr.go`
- Create: `internal/gateway/clientaddr_test.go`
- Modify: `internal/gateway/limiter.go`（`defaultRateLimitKey` 一个函数 + **删掉 `"net"` 导入**）

**Interfaces:**
- Consumes: `net/http` / `net` / `net/netip`（标准库）；`http.Request.RemoteAddr`。
- Produces:
  - `var errNoClientAddr = errors.New("认不出客户端地址")`（`clientaddr.go`，包内用）。
  - `func clientAddr(r *http.Request) (netip.Addr, error)`（`clientaddr.go`）—— **Task 2 用它**。
  - `defaultRateLimitKey` 的返回值语义**变了一处**：v4-mapped 地址**归一化**了（`::ffff:1.2.3.4` ⇒ `1.2.3.4`）；
    解析失败时**仍是** `r.RemoteAddr`（与 P4-3 一致）。

**Steps:**

- [ ] **Step 0: 基线** —— 跑 `go build ./... && go vet ./... && go test ./... -count=1`，**必须全绿**才开始改。
  ⚠️ 测试前**剥掉 `OPENAI_*` 环境变量**（否则 `go test` 会真的去 `auth.openai.com` 换 token，把运营的号轮换掉）。

- [ ] **Step 1: 先写 T44.1~T44.5** —— 新建 `clientaddr_test.go`，照抄 §5.4 全文。

- [ ] **Step 2: 跑测试确认红** —— `go test ./internal/gateway/ -run 'TestClientAddr|TestDefaultRateLimitKey' -count=1`
  **期望**：**编译失败**（`clientAddr` 还不存在）⇒ 这是**预期**的
  （这一步的红是「还没有实现」，**不是**变异自证里说的那种假红）。

- [ ] **Step 3: 实现 `clientaddr.go`** —— 照抄 §三·3.1 全文。

- [ ] **Step 4: 改 `limiter.go`** —— 照抄 §三·3.3（换掉 `defaultRateLimitKey` + **删掉 `"net"` 导入**）。
  ⚠️ 删不干净会**编译不过**（`imported and not used`）。

- [ ] **Step 5: 跑测试确认绿** —— `go test ./internal/gateway/ -count=1`
  **期望**：全绿，**包括 P4-1 / P4-2 / P4-3 的全部既有用例**。

- [ ] **Step 6: 全量** —— `go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿。

- [ ] **Step 7: 索引版 gofmt** ——
  ```bash
  git show :internal/gateway/clientaddr.go      | gofmt -d   # 空 = 干净
  git show :internal/gateway/clientaddr_test.go | gofmt -d
  git show :internal/gateway/limiter.go          | gofmt -d
  ```
  ⚠️ **不要对全仓库跑 `gofmt -w`**。

- [ ] **Step 8: 变异自证（本 Task 的两条）** —— 按 §六 跑 **P44-M6 / P44-M10**：
  每条先打印锚点命中次数（≠ 1 立即中止）⇒ 打上变异 ⇒ 跑 `go test ./internal/gateway/ -count=1` ⇒
  确认是**断言失败**（不是编译失败、不是 panic）⇒ **用 pristine 副本 `cp` 回去 + md5 比对** ⇒ 还原后仍全绿。
  ⚠️ **全程不用 `git checkout --`**；副本放**仓库外**且**不在 `%TEMP%` 底下**。

- [ ] **Step 9: 提交** —— 用**显式路径**：
  ```bash
  git commit -F <msgfile> -- internal/gateway/clientaddr.go internal/gateway/clientaddr_test.go internal/gateway/limiter.go
  ```
  ⚠️ **绝不 `git add -A` / `git add .`**；提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`；
  ⚠️ **不要**改 `docs/orchestration/tasks/P4-4.md` 的状态字段、**不要**改 `docs/orchestration/status.json` / `README.md`。

- [ ] **Step 10: 写报告** —— 完整实施报告写进 `docs/orchestration/reports/P4-4-task1-report.md`
  （含：改了什么 / T44.1~T44.5 逐条 / **红→绿的真实输出** / **P44-M6、P44-M10 的真实输出**（含锚点命中次数与还原后的 md5）/
  build·vet·test 的真实输出 / 索引版 gofmt 的真实输出 / 约束自查 / **顾虑清单**），
  然后**只回传**：状态（DONE / DONE_WITH_CONCERNS / NEEDS_CONTEXT / BLOCKED）、commit SHA、**一行**测试摘要、顾虑要点。

---

### 修复轮 1（Task 1 的任务评审 + 协调方独立验收：**Important 2 + Minor 3**）

**背景**：Task 1 的实施者交回 **DONE**；协调方独立验收（不信报告，信命令）全绿，
但**协调方自曝一条 Important**（探针实测），任务评审另报 **Critical 0 / Important 0 / Minor 4**。
**两个必修项的根因都在本方案 §三 的参考实现里**（实施者是照抄的，不是走样）
⇒ **先订正方案，再修代码**。

- [ ] **Step R1: 照抄订正后的 §三·3.1** —— `clientaddr.go` 两处：
  ① `clientAddr` 返回前加 `addr = addr.WithZone("")`（**去掉 IPv6 zone**）；
  ② 新增 `clientHost(r)`（**认不出 IP 时给「不带端口的 host」**）。

- [ ] **Step R2: 照抄订正后的 §三·3.3** —— `limiter.go` 的 `defaultRateLimitKey`：
  退化分支从 `return r.RemoteAddr` 改成 `return clientHost(r)`。

- [ ] **Step R3: 照抄订正后的 §5.4** —— `clientaddr_test.go` 三处加严：
  ① **T44.1** 加纯 IPv6 与**带 zone**两条；② **T44.2** 加 `errors.Is(err, errNoClientAddr)` 断言；
  ③ **T44.5** 加**主机名 RemoteAddr ⇒ 键不带端口**两条断言。

- [ ] **Step R4: 跑测试确认绿** —— `go test ./internal/gateway/ -count=1` ⇒ T44.1~T44.5 全绿，
  **且 P4-1 / P4-2 / P4-3 的既有用例原样绿**。

- [ ] **Step R5: 变异自证（本轮新增两条）** —— 按 §六 跑 **P44-M13 / P44-M14**：
  锚点命中次数必须 = 1；红的原因必须是**断言失败**（不是编译失败、不是 panic）；
  **pristine 副本 `cp` 回去 + md5 比对**；还原后仍全绿。
  ⚠️ **P44-M6 的锚点已订正成「整块四行」** —— 只换第一行会留下 `err` 未定义 ⇒ **编译失败 = 假红**
  ⇒ 一并按订正后的锚点跑。

- [ ] **Step R6: 全量** —— `go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿。

- [ ] **Step R7: 索引版 gofmt** ——
  ```bash
  git show :internal/gateway/clientaddr.go      | gofmt -d   # 空 = 干净
  git show :internal/gateway/clientaddr_test.go | gofmt -d
  git show :internal/gateway/limiter.go          | gofmt -d
  ```

- [ ] **Step R8: 提交** —— 用**显式路径**：
  ```bash
  git commit -F <msgfile> -- internal/gateway/clientaddr.go internal/gateway/clientaddr_test.go internal/gateway/limiter.go
  ```
  ⚠️ **绝不 `git add -A`**；提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。

- [ ] **Step R9: 写报告** —— 把修复轮 1 的过程**追加**进 `docs/orchestration/reports/P4-4-task1-report.md`
  （改了什么 / 三条加严的用例 / **P44-M13、P44-M14 的真实输出**（含锚点命中次数与还原后的 md5）/
  build·vet·test 的真实输出 / 索引版 gofmt 的真实输出 / 顾虑），
  然后**只回传**：状态、commit SHA、**一行**测试摘要、顾虑要点。

---

### Task 2: 白名单本体 + 网关接线

**Files:**
- Create: `internal/gateway/whitelist.go`
- Create: `internal/gateway/whitelist_test.go`
- Modify: `internal/gateway/server.go`（四处，见 §三·3.4）

**Interfaces:**
- Consumes: `clientAddr`（Task 1）、`Server` / `ServerOptions` / `NewServer` / `handleImages`（`server.go`）、
  `writeJSON` / `ErrorResponse` / `ErrorDetail`（`openai.go`）、`Limiter`（`limiter.go`，
  **同包可见**：`global` / `buckets` / `cfg`）、`okFactory` / `okClient` / `fakePool` / `fixedNow` /
  `fakeClock` / `newFakeClock` / `testLimitCfg`（测试用，同包已有）。
- Produces:
  - `const kindIPNotAllowed = "ip_not_allowed"` / `const codeIPNotAllowed = "ip_not_allowed"`（`whitelist.go`）。
  - `type WhitelistKeyFunc func(r *http.Request) (netip.Addr, string, error)`（`whitelist.go`）—— **P4-5 的接入口**。
  - `type WhitelistOptions struct { Key WhitelistKeyFunc; Logger *log.Logger }`（`whitelist.go`）。
  - `func NewWhitelist(items []string, opts WhitelistOptions) (*Whitelist, error)`（`whitelist.go`）。
  - `func (w *Whitelist) SetWhitelist(items []string) error`（`whitelist.go`）—— **P5-2 热更新的接入口**。
  - `func (w *Whitelist) Allowed(r *http.Request) bool`（`whitelist.go`）。
  - `func writeIPNotAllowed(w http.ResponseWriter)`（`whitelist.go`）。
  - `ServerOptions.Whitelist *Whitelist`（`server.go`）。

**Steps:**

- [ ] **Step 0: 基线** —— `go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿。⚠️ 剥掉 `OPENAI_*`。

- [ ] **Step 1: 先写 T44.6~T44.20** —— 新建 `whitelist_test.go`，照抄 §5.5 全文。

- [ ] **Step 2: 跑测试确认红** —— `go test ./internal/gateway/ -run 'TestWhitelist' -count=1`
  **期望**：**编译失败**（`Whitelist` 还不存在）⇒ 预期。

- [ ] **Step 3: 实现 `whitelist.go` + 接上「字段」** —— 照抄 §三·3.2 全文；
  **同时**按 §三·3.4 的 ①②③ 改 `server.go`（`Server` 字段 / `ServerOptions` 字段 / `NewServer`），
  ⚠️ **`handleImages` 这一处先不加** —— 留着好看到断言级的红。

- [ ] **Step 4: 跑测试确认红** —— `go test ./internal/gateway/ -run 'TestWhitelist' -count=1`
  **期望**：T44.6~T44.20 **红**（网关压根没拦 ⇒ 该 403 的全是 200）。

- [ ] **Step 5: 接线 `handleImages`** —— 按 §三·3.4 的 ④ 插入白名单判定（**在读 body 之前**）。

- [ ] **Step 6: 跑测试确认绿** —— `go test ./internal/gateway/ -count=1`
  **期望**：全绿，**包括 P4-1 / P4-2 / P4-3 的全部既有用例**。

- [ ] **Step 7: 全量** —— `go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿。

- [ ] **Step 8: 索引版 gofmt** ——
  ```bash
  git show :internal/gateway/whitelist.go      | gofmt -d   # 空 = 干净
  git show :internal/gateway/whitelist_test.go | gofmt -d
  git show :internal/gateway/server.go         | gofmt -d
  ```

- [ ] **Step 9: 变异自证（本 Task 的八条）** —— 按 §六 跑 **P44-M1~P44-M5、P44-M7~P44-M9**：
  每条先打印锚点命中次数（≠ 1 立即中止）⇒ 打上变异 ⇒ 跑 `go test ./internal/gateway/ -count=1` ⇒
  确认是**断言失败**（不是编译失败、不是 panic）⇒ **pristine 副本 `cp` 回去 + md5 比对** ⇒ 还原后仍全绿。
  ⚠️ **P44-M1 / P44-M2 是「移动代码」** ⇒ 移动前后**两处**都要能编译过（否则是假红），
  移动完记得**把限流/取号那一段完整地放回原位**。

- [ ] **Step 10: 提交** —— 用**显式路径**：
  ```bash
  git commit -F <msgfile> -- internal/gateway/whitelist.go internal/gateway/whitelist_test.go internal/gateway/server.go
  ```
  ⚠️ 同 Task 1 的两条约束。

- [ ] **Step 11: 写报告** —— 完整实施报告写进 `docs/orchestration/reports/P4-4-task2-report.md`
  （含：改了什么 / T44.6~T44.20 逐条 / **红→绿的真实输出** /
  **P44-M1~P44-M5、P44-M7~P44-M9 每条变异的真实输出**（含锚点命中次数与还原后的 md5）/
  build·vet·test 的真实输出 / 索引版 gofmt 的真实输出 / 约束自查 / **顾虑清单**），
  然后**只回传**：状态、commit SHA、**一行**测试摘要、顾虑要点。

---

### 修复轮 1（Task 2 的任务评审 + 协调方独立验收：**Important 2 + Minor 4**）

**必修 1（评审 I-1 · Important）—— 名单条目侧没剥 IPv6 zone ⇒ 两边口径不对称**

客户端侧 `clientAddr` 已在 **Task 1 的修复轮 1** 里 `WithZone("")`；名单侧 `parseWhitelistEntries`
**没有** ⇒ 运维写 `fe80::1%eth0` ⇒ 客户端侧是 `fe80::1` ⇒ **永不相等** ⇒ 该客户端被**永久 403**，
而 403 文案固定、名单里也没日志 ⇒ 运维无从定位。
（**失败方向是 fail-closed，不是安全绕过**；影响面仅 link-local v6 的精确条目 ——
CIDR 条目根本不能带 zone，`netip.ParsePrefix` 直接报错。）

⇒ 修法：`parseWhitelistEntries` 的精确 IP 分支加 `addr = addr.WithZone("")`
（`WithZone` 对 v4 是 **no-op** ⇒ 安全）；**加 T44.21**；**加 P44-M15**。

**必修 2（评审 I-2 · Important）—— 空名单告警是 `sync.Once` ⇒ 第二次变空不告警 ⇒ 白名单静默 fail-open**

⚠️ **触发条件要说准**（评审订正了实施者与协调方的措辞）：
「**从未为空**直接清空 ⇒ **告警照样会打**（1 次）」；
真正的缺口是「**曾经为空过**（`Once` 已烧掉）**再变回空** ⇒ **不再告警**」。

⇒ 修法：把 `sync.Once` 换成「**上次观测到的空/非空状态**」比较 ——
空状态**首次被观测到**时告警、之后**只在状态翻转**时告警；
`SetWhitelist` 在**名单非空**时把「已经告警过空」清掉。
⇒ **T44.10 仍然绿**（「一直为空 + 两次请求 ⇒ 只打一次」不变）；
**加 T44.22**（「空 → 有 → 空 ⇒ 第二次变空**再**告警一次」）；**加 P44-M16**。

**次要项（M-1 ~ M-4）—— 不进修复循环**，记进 `docs/orchestration/deferred-minors.md`：

- **M-1** 非 IP 条目静默变成「精确身份」条目 ⇒ 一份格式错的名单会**全站锁死且毫无提示**
  ⇒ **P5-2 定文件格式时明确「无表头 / 无注释行」**，或给白名单加一条
  「解析出 N 条 IP 条目 / M 条身份条目」的日志。
- **M-2** 白名单的告警日志与 `Server.Logger` 是**两条独立通道** ⇒ 接线卡强制「同一个 logger」。
- **M-3** T44.10 把「只打一次」钉进了断言 ⇒ 按必修 2 的修法**不用改它**。
- **M-4** 变异 P44-M4 的等价写法比字面更「狠」（`entries, _ := …` ⇒ 整份被清空）⇒ **可接受**。

**本轮范围**：§三·3.2（zone + 告警状态翻转）、§二 L6 / L7、§五.1 两行、§5.5 两条用例、
§六（P44-M4 锚点订正 + 新增 P44-M15 / P44-M16）、§八 本小节。

---

### 修复轮 2（Task 2 的**范围化复评**：**Important 1 + Minor 2**）

**必修 1（复评 N-1 · Important）—— `Allowed` 的空名单判定用过期快照 + `warnEmpty` 无条件置位
⇒ 误报告警并吞掉下一次真告警（静默 fail-open 复现）**

**机制**：`Allowed` 在 `RLock` 下快照 `entries` 后放锁，再调 `warnEmpty()`（取写锁）。
若这中间 `SetWhitelist(非空)` 插进来并把 `emptyWarned` 清成 false，
那次**迟到**的 `warnEmpty` 会**无条件**把 `emptyWarned` 置回 true 并打出一条「白名单为空」
——此时名单其实非空（**误报**）；而下一个**真变空**的轮次因为 `emptyWarned==true`
⇒ **不再告警** ⇒ 正是 I-2 要消灭的「静默 fail-open」。

**复评者的证据**：探针 P8（确定性复刻该交错）⇒「真变空的那一轮没有新告警」；
探针 P10（4 个读者并发 + 20 万次「推名单⇒清空」）⇒ 63,363 条告警中
**22,932 条是「名单其实非空时写下的误报」（≈36%）**。

⇒ 修法：`warnEmpty` **在写锁内复查 `len(w.entries) == 0`** —— 名单已非空 ⇒ 直接返回
（**不告警、也不置位**）⇒ 误报与「吞掉下一次真告警」两个后果一起消掉。
⇒ **加 T44.23**（**白盒、确定性**：同包测试直接驱动内部状态把那个窄窗口复现出来 ——
压测式的并发用例会 flaky，钉不住）；**加 P44-M17**。

**次要项（N-2 / N-3）—— 不进修复循环**，记进 `docs/orchestration/deferred-minors.md`：

- **N-2** 同一快照过期 ⇒ **1 个请求**的 fail-open 窗口（快照时名单为空、判定时已非空）。
  **非本轮引入**（Task 2 原实现就有的结构）⇒ 消除它要改 L10 的实现口径。
- **N-3** 空名单热路径取**写锁** ⇒ 空名单期间请求串行化（量级可忽略；实施者顾虑 R1-C-3 同源）。

**本轮范围**：§三·3.2（`warnEmpty` 锁内复查）、§二 L6、§五.1 一行、§5.5 一条用例、§六 新增 **P44-M17**、
§八 本小节。

---

## 明确**不做**的事（本卡范围外）

- ❌ **per-token 白名单** —— P4-5 的活；本卡只留接入口（`WhitelistOptions.Key` + 非 IP 的身份条目）。
- ❌ **集中式 / 共享白名单存储**、跨节点一致性 —— P5-1 / P5-2 的活。
- ❌ **认 `X-Forwarded-For` / `X-Real-IP`** —— 可伪造；接入口留在 `clientaddr.go`（将来在已知代理后面部署时再开）。
- ❌ **UA / 地理库 / 设备指纹识别**、自动加白、端口或协议级过滤。
- ❌ **IPv4-mapped CIDR 的兼容**（`::ffff:1.2.3.0/120` 直接报错，让人改写成 v4）。
- ❌ **白名单的持久化**、名单文件的解析（那是 P5-2 配置下发的一部分）。
- ❌ **改网关的对外协议形状**（`openai.go` 一个字不动）。
- ❌ **任何真实凭据**（token / 邮箱 / 密码 / 代理口令）出现在代码、测试、文档、提交里。

---

## 协调方订正与验证记录

（**本节由协调方在验收时追加** —— 记录协调方**亲自跑过**的每一步与真实输出。
实施者与评审者**不许写这一节**。）

### 首轮（2026-12-03 06:4x）：协调方独立验证 —— **本方案的代码与断言已被实跑验证**

**背景**：本卡原是「设计级卡片」（「执行细则」一节只有占位）⇒ 按 `loop-prompt` 第 3 步
「**设计级的卡不许直接派发**」⇒ 协调方先把方案写完并**亲自实跑验证**，
再把方案**逐字内联**回卡片的「执行细则」；**本轮不派发**。

**协调方做了什么**（全部在**仓库外的副本** `D:\tmp\p44check` 上，**工作区一个字节都没碰**）：

1. 用脚本**从本方案文件里原样抽取** §三·3.1 / §三·3.2 / §三·3.3 / §三·3.4 / §5.4 / §5.5 的代码块，
   拼成 `clientaddr.go` / `whitelist.go` / `clientaddr_test.go` / `whitelist_test.go`，
   并按 §三·3.3 / §三·3.4 改 `limiter.go` / `server.go`
   ⇒ **验证的是「方案里的代码」，不是「手抄一遍的代码」**；
2. `gofmt -l ./internal/gateway/` ⇒ **无输出**（干净）；
   `go build ./...` ⇒ **无输出**（通过）；`go vet ./internal/gateway/` ⇒ **无输出**（通过）；
   `go test ./internal/gateway/ -count=1` ⇒ **ok**（**P4-1 / P4-2 / P4-3 的既有用例原样绿**），
   且 **T44.1~T44.20 二十条新用例逐条 PASS**（`-v` 逐条核对过）；
3. 逐条跑 §六 的 **P44-M1~P44-M10 十条变异**
   （**pristine 副本 `cp` 回去 + md5 比对**，**全程没用 `git checkout --`**）。

**实测结果**（**锚点命中次数全部 = 1**；**没有一条是编译失败，也没有一条是 panic** ⇒ 硬约束 #13 满足）：

| 变异 | 锚点命中 | 红的方式 | 实测红了的用例 | 还原后 |
|---|---|---|---|---|
| P44-M1 | 1 | 断言失败 | T44.14 | md5 一致,全绿 |
| P44-M2 | 1 | 断言失败 | T44.15（连带 T44.14） | md5 一致,全绿 |
| P44-M3 | 1 | 断言失败 | T44.10 | md5 一致,全绿 |
| P44-M4 | 1 | 断言失败 | T44.13 | md5 一致,全绿 |
| P44-M5 | 1 | 断言失败 | T44.20 | md5 一致,全绿 |
| P44-M6 | 1 | 断言失败 | T44.4 / T44.16 | md5 一致,全绿 |
| P44-M7 | 1 | 断言失败 | T44.8 / T44.9 | md5 一致,全绿 |
| P44-M8 | 1 | 断言失败 | T44.6（连带 11 条） | md5 一致,全绿 |
| P44-M9 | 1 | 断言失败 | T44.17 | md5 一致,全绿 |
| P44-M10 | 1 | 断言失败 | T44.3 / T44.18（连带 T44.5） | md5 一致,全绿 |

⇒ **10/10 真红** ⇒ §六 的锚点与用例**自洽**，实施者照着跑就能交出同样的证据。

**协调方据此订正了 §六 的三处「期望红的用例」**（把实测**连带**打红的那几条补进去）⇒ 见上表。

**副本与临时脚本已全部删除**（`D:\tmp\p44check`、pristine 副本、抽取脚本、变异脚本、日志），
**未向仓库提交任何临时文件**。

### 第二轮（2026-12-03 06:5x）：Task 1 实施者交回 ⇒ 协调方独立验收 + 任务评审 ⇒ **修复轮 1**

### 第三轮（2026-12-03 07:2x）：Task 2 实施者交回 ⇒ 协调方独立验收 + 任务评审 ⇒ **修复轮 1（Task 2）**

### 第四轮（2026-12-03 08:0x）：Task 2 修复轮 1 交回 ⇒ 协调方独立验收 + 范围化复评 ⇒ **修复轮 2（Task 2）**

- **修复轮 1 交回**：**DONE**；代码 `b573a42`（只含 `whitelist.go` / `whitelist_test.go`）、报告 `d58ed2d`。
- **协调方独立验收全绿**：build / vet / test **rc=0**；`whitelist.go` 与订正后方案 §3.2 **逐字一致**、
  `whitelist_test.go` 与 §5.5 **逐字一致**；索引版 gofmt 三处**干净**；越权文件**一个没动**；
  **十条变异 10/10 真红**（在**已提交的真实代码**上独立复跑）。
- **范围化复评**：**通过**；I-1 / I-2 / m-4 **逐条「已修复」**；
  十条变异复评者**独立复跑 10/10 真红**。
  ⚠️ **新发现 N-1（Important · 残余）**：`Allowed` 的空名单判定用**过期快照** +
  `warnEmpty` **无条件置位** ⇒ **误报** + **吞掉下一次真告警** ⇒ **静默 fail-open 复现**
  ⇒ 进**修复轮 2**。
  ⚠️ 复评者的两条 ⚠️：① 本机无 gcc ⇒ **`-race` 跑不了**（数据竞争只能静态论证 + 并发压测）；
  ② brief 对 **P44-M4 字面写法**的说明不准确（只删 `return err` **能编译**）⇒ 订正后的写法本身没问题。

- **实施者交回**：**DONE_WITH_CONCERNS**，代码 `c06447f`（**只含** `whitelist.go` / `whitelist_test.go` /
  `server.go` 三个文件）、报告 `5917d67`。
- **协调方独立验收**（不信报告，信命令）：build / vet / test **全 rc=0**（22 包全绿）；
  `whitelist.go` 与 §3.2 **逐字一致**、`whitelist_test.go` 与 §5.5 **逐字一致**、
  `server.go` 的**四处**与 §3.4 **逐字一致**；索引版 gofmt 三处**干净**；越权文件**一个没动**。
- **协调方在「已提交的真实代码」上按 §六 的原锚点复跑八条变异 ⇒ 8/8 真红**（锚点命中全 1、
  **全是断言失败**、无编译失败、无 panic、md5 还原一致、还原后全绿）。
  ⚠️ **第一遍**复跑时 M1/M2/M8/M9 的锚点是协调方**自己猜的**（不是 §六 的原锚点）
  ⇒ M1/M2 编译失败、M8 没红 ⇒ **重跑**才得到上面的结果 ⇒ **教训：变异锚点必须用 §六 的原文**。
- **任务评审**：**规格符合性 ✅**；质量 **Critical 0 / Important 2 / Minor 4**。
- **两条 Important 的根因都在方案的参考实现里**（不是实施者写错）⇒ 按 P4-3 的先例：
  **先订正方案，再修代码**。
- **本轮订正**：§二 L6 / L7、§三·3.2（zone + 告警状态翻转）、§五.1 两行、§5.5 两条用例、
  §六（P44-M4 锚点订正 + 新增 P44-M15 / P44-M16）、§八 新增「修复轮 1（Task 2）」。

**实施者交回**：**DONE**，代码 `0eb1bce`（`clientaddr.go` + `clientaddr_test.go` + `limiter.go`）／报告 `2f87a23`。

**协调方独立验收（不信报告，信命令）**：
`go build ./...` / `go vet ./...` / `go test ./... -count=1` **全部 exit=0**（22 个包全绿）；
索引版 gofmt 三处**干净**；
`clientaddr.go` 与 §3.1 **逐字一致**、`clientaddr_test.go` 与 §5.4 **逐字一致**、`limiter.go` 含 §3.3 且已删 `"net"` 导入；
`server.go` / `openai.go` / 三个既有测试文件 / `go.mod` / `go.sum` **均未被改动**；
提交范围 = 3 个允许文件 + 1 个报告文件。

**协调方独立探针（仓库外副本，跑完即删）—— 自曝一条 Important**：

| 输入 | 落地前的键（P4-3 口径） | 落地后的键 | 结论 |
|---|---|---|---|
| `example.com:1234` | `example.com` | `example.com:1234` | **变了** ⇒ 同主机不同源端口 ⇒ **不同的桶** ⇒ per-key 限流退化成 per-(host,port) |
| `example.com:5678` | `example.com` | `example.com:5678` | **键相同? false** |
| `192.0.2.7:1234` | `192.0.2.7` | `192.0.2.7` | 不变 |
| `[::ffff:192.0.2.7]:1234` | `::ffff:192.0.2.7` | `192.0.2.7` | 变了（**有意的归一化**） |

⇒ **根因在 §三·3.3 的参考实现里**（退化分支返回了带端口的整串）
⇒ 顺带查出 **§二 L11 写的「限流的既有行为不变」对这一路输入是假的**
⇒ 也查出 §六 **P44-M6 的锚点写成了「一行」**：只换那一行会留下 `err` 未定义 ⇒ **编译失败 = 假红**（硬约束 #13）
⇒ **三处都先订正方案，再让实施者对齐**（订正 A / E / F）。

**任务评审**（评审者 `subagent(a2f090d372b3e0e12)`）：**规格符合性 ✅**，
质量 **Critical 0 / Important 0 / Minor 4**，任务质量**通过**。
⚠️ **评审的 Minor 4 （「退化分支带端口」是「非本次引入」）与实测不符** ——
那只对「`net.SplitHostPort` **失败**」那一路成立；对「**切得开但 host 不是 IP**」这一路（如 `example.com:1234`），
落地前返回的是**不带端口的 host**，落地后返回**带端口的整串** ⇒ **是本次引入的**
⇒ 该条**按协调方的实测裁定为 Important**，进修复轮 1。

**评审的另外三条 Minor 的处置**：
① **IPv6 zone 没被去掉**（`netip.Prefix.Contains` 对带 zone 的地址**恒为 false**）
⇒ **升级为 Important**：它会让 Task 2 的白名单把走 link-local 的 v6 客户端**误判成 403**，
而修法必须落在 **Task 1 的 `clientaddr.go`** 里（Task 2 的 brief 明写不许改那个文件）⇒ 只能在修复轮 1 里做。
② **`errNoClientAddr` 没有第二个使用者、没有测试钉住身份** ⇒ 在修复轮 1 里给 **T44.2** 加 `errors.Is` 断言。
③ **缺纯 IPv6 用例** ⇒ 与 ① 一起在 **T44.1** 里补。

**评审的三个 ⚠️ 项的处置**：
① 「全量 `go test ./...` 全绿」⇒ **协调方已亲自跑过**（22 包全绿）⇒ 已解决；
② 「变异 P44-M6 / P44-M10 确实跑过」⇒ **协调方在已提交的真实实现上独立复跑**：
P44-M10 锚点命中 1、**断言失败**、还原后 md5 一致、全绿；
P44-M6 用**订正后的整块锚点**复跑 ⇒ 锚点命中 1、**断言失败**（`TestClientAddrIgnoresForwardedFor`）、
还原后 md5 = `acd6063e15ea8c5e464e64df58f323a3`、全绿 ⇒ 已解决；
③ 「Task 2 是否真的复用 `clientAddr`」⇒ **Task 2 的 T44.19**（白名单 key ≡ 限流 key）就是这条的钉子。

**修复轮 1 的范围**：§三·3.1（zone + `clientHost`）、§三·3.3（退化分支）、
§5.4（T44.1 / T44.2 / T44.5 三处加严）、§六（P44-M6 锚点订正 + 新增 P44-M13 / P44-M14）。

**协调方在「订正后的参考实现」上实跑验证**（仓库外副本 `D:\tmp\p44check`，
代码**从订正后的方案里原样抽取** —— 验的是方案，不是手抄）：
`gofmt -l` **无输出**、`go build ./...` 与 `go vet` 均通过、
`go test ./internal/gateway/ -count=1` **全绿**（T44.1~T44.5 逐条 PASS）；
**四条变异 4/4 全部真红**（锚点命中数**全 1**、**无编译失败、无 panic**、md5 还原一致、还原后全绿）：

| 变异 | 锚点命中 | 实测红了的用例 |
|---|---|---|
| P44-M6（**整块锚点**） | 1 | T44.4 / T44.16 |
| P44-M10 | 1 | T44.3 / T44.5 / T44.18 |
| P44-M13 | 1 | T44.5 |
| P44-M14 | 1 | T44.1 |

⇒ **订正后的方案自洽**，实施者照抄即可交出同样的证据。

