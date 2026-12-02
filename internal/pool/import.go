package pool

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/util"
)

// sessionIDRetryLimit 是会话 id 的重试上限。
//
// ⚠️ 为什么要有重试:会话 id 必须与设备 id 不同(P3-2/D3),
// 而 uuid 生成器理论上可能连续吐出同一个值 ——
// 极端情况下(测试替身就是这样)第一次就撞上,所以给它几次机会。
const sessionIDRetryLimit = 5

// ImportRecord 是导入文件里的一行。
//
// ⚠️ 这些字段里有**凭据**(access_token / refresh_token)——
// 解析失败时**绝不能**把原始行内容拼进错误文本。
type ImportRecord struct {
	// Email 是必填项。
	Email string `json:"email"`
	// AccessToken / RefreshToken 是上游凭据;留空也允许(后面由续期流程补)。
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	// DeviceID 是**注册时用过**的设备 id;留空则导入时新生成一个。
	DeviceID string `json:"device_id"`
	// FingerprintID 是指纹模板 id;留空(0)则按批次内序号轮询分配。
	FingerprintID int `json:"fingerprint_id"`
	// ProxyURL / ProxyIdentity 是**手工指定**的代理绑定;
	// 留空则向 ProxyAllocator 要一个。
	ProxyURL      string `json:"proxy_url"`
	ProxyIdentity string `json:"proxy_identity"`
}

// ProxyAllocator 为一个账号分配代理绑定。
//
// ⚠️ **实现方必须保证返回的 error 里不含任何凭据** ——
// 口令、token、邮箱一律不许出现。
// ⚠️ **代理 URL 也不许以「带口令的形态」出现** —— 但**已脱敏**的 URL 是允许的:
// `internal/proxy` 的 `Redact()` 会把口令抹成 `xxxxx`(保留 host 与端口),
// 那样的文本不含凭据 ⇒ 不违反本契约。
// ⚠️ **拿不准就什么都别放**:错误文本里只留一句「为什么失败」就够了。
type ProxyAllocator interface {
	// Allocate 为 email 分配一条代理绑定。
	//
	// ⚠️ 这是一个**一次性**分配器:导入时每个账号调**一次**,
	// 绑定随账号落库 —— **之后由数据库保证稳定**,不是靠分配器的内存状态。
	//
	// ⚠️ EmailAllocator 额外保证「同一 email 多次调用给出同一身份」
	// (身份由邮箱哈希派生);PoolAllocator **不**保证跨调用稳定
	// (它是顺序发牌,「一号一未用出口」靠 Pool.Next 在分配那一刻的出口去重)。
	Allocate(ctx context.Context, email string) (proxyURL string, proxyIdentity string, err error)
}

// ImportOptions 是导入器的可调项;零值即可用。
type ImportOptions struct {
	// UUID 生成 device_id / session_id;nil = util.NewUUID。
	// 测试用替身注入。
	UUID func() string
	// Templates 是可选的模板候选;nil = browserfp.Templates()。
	//
	// ⚠️ **它只影响「轮询」的候选集**(记录没给 fingerprint_id 时用)。
	// 记录**指定**了 fingerprint_id 时,一律按**全局** browserfp.TemplateByID 校验 ——
	// 模板库是画像的唯一事实源,注入一份候选列表不该另起一套编号体系(账本 M177)。
	Templates []browserfp.Template
}

// ImportResult 是一次导入的结果。
type ImportResult struct {
	// Imported 是成功写入的账号数。
	Imported int
	// IDs 是写入的账号 id(按写入顺序)。
	IDs []int64
}

// Importer 是批量导入器。
type Importer struct {
	store     Store
	allocator ProxyAllocator
	opts      ImportOptions
}

// NewImporter 构造导入器。
func NewImporter(store Store, allocator ProxyAllocator, opts ImportOptions) *Importer {
	return &Importer{store: store, allocator: allocator, opts: opts}
}

// Import 从 r 读 JSONL 并批量导入。
//
// ⚠️ **整个批次是一个事务**:任一条失败 ⇒ 全批回滚,不留半批状态。
// ⚠️ **代理分配在事务之外**:探活要走网络,事务里绝不能有网络调用(账本 M91)。
func (im *Importer) Import(ctx context.Context, r io.Reader) (ImportResult, error) {
	if im.store == nil {
		return ImportResult{}, errors.New("导入器没有存储层")
	}
	parsed, err := parseRecords(r)
	if err != nil {
		return ImportResult{}, err
	}
	if len(parsed) == 0 {
		return ImportResult{}, errors.New("导入文件里没有记录")
	}

	// ① 先把身份与代理绑定全部算好(Allocate 可能探活 ⇒ 有网络)。
	// ⚠️ 这一整段**必须在事务之外** —— SQLite 的 DSN 带 _txlock=immediate,
	// 事务里放一次网络探活就是一次长时间写锁。
	items := make([]preparedAccount, 0, len(parsed))
	for i, p := range parsed {
		it, err := im.prepare(ctx, i, p)
		if err != nil {
			return ImportResult{}, err
		}
		items = append(items, it)
	}

	// ② 批内唯一性预检:设备 id / 会话 id 不能在批内撞。
	if err := checkBatchDuplicates(items); err != nil {
		return ImportResult{}, err
	}

	// ③ 一个事务写完。
	var res ImportResult
	if err := im.store.WithTx(ctx, func(tx Store) error {
		res = ImportResult{}
		for _, it := range items {
			id, err := tx.InsertAccount(ctx, it.account)
			if err != nil {
				// ⚠️ 错误文本里只有行号与底层错误 —— 邮箱/token 不在这里,
				// 底层错误也不带它们(存储层契约)。
				return fmt.Errorf("第 %d 条记录写入失败: %w", it.line, err)
			}
			res.IDs = append(res.IDs, id)
			res.Imported++
		}
		return nil
	}); err != nil {
		return ImportResult{}, err
	}
	return res, nil
}

// parsedRecord 是一行解析结果,带行号。
type parsedRecord struct {
	line int
	rec  ImportRecord
}

// parseRecords 读 JSONL。
//
// ⚠️ **错误文本里只有行号,没有原始行内容** —— 一行里可能有 access_token。
func parseRecords(r io.Reader) ([]parsedRecord, error) {
	if r == nil {
		return nil, errors.New("导入源是空的")
	}
	var out []parsedRecord
	sc := bufio.NewScanner(r)
	// 一行不到 1MB:够放一个账号,又不至于让恶意行吃光内存。
	// ⚠️ **bufio 要留判定边界的余量** ⇒ 恰好 1MB(1048576 字节)的那行**会被拒**,
	// 实际可用上限是**严格小于** 1MB(账本 M190)。
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	line := 0
	// firstContent 记「还没遇到第一个非空行」——
	// BOM 只可能出现在文件开头,给它一次机会就够了。
	firstContent := true
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" {
			// 空行跳过(不算一条记录)。
			continue
		}
		if firstContent {
			// ⚠️ **去掉首行的 UTF-8 BOM**:Windows 侧工具导出的 JSONL 很常见带 BOM,
			// 而 BOM **不是空白字符** ⇒ 不去掉的话首行解析直接失败、
			// **整批导入全废**(账本 M179)。
			// 用转义写 BOM:源码里放一个**看不见的字符**,迟早变成看不懂的乱码。
			text = strings.TrimPrefix(text, "\uFEFF")
			firstContent = false
			if text == "" {
				// 这一行只有 BOM ⇒ 同样当空行跳过。
				continue
			}
		}
		var rec ImportRecord
		if err := json.Unmarshal([]byte(text), &rec); err != nil {
			// ⚠️ 不用 err 的文本:json 的报错可能带上原始片段。
			return nil, fmt.Errorf("第 %d 行不是合法的 JSON", line)
		}
		out = append(out, parsedRecord{line: line, rec: rec})
	}
	if err := sc.Err(); err != nil {
		// ⚠️ **带上行号**:L1 的理由就是「一行坏掉能精确定位到**行号**」——
		// 超长行(单行超过 1MB 上限)也属于「一行坏掉」(账本 M178)。
		// 此时 line 是已读到的行数,出错的行是它的下一行。
		return nil, fmt.Errorf("读取导入文件失败(第 %d 行): %w", line+1, err)
	}
	return out, nil
}

// preparedAccount 是一条备好待写的账号。
type preparedAccount struct {
	line    int
	account Account
}

// prepare 备好一条账号:模板 id、设备 id、会话 id、代理绑定。
func (im *Importer) prepare(ctx context.Context, idx int, p parsedRecord) (preparedAccount, error) {
	line := p.line
	email := strings.TrimSpace(p.rec.Email)
	if email == "" {
		// ⚠️ 错误文本里**没有邮箱** —— 邮箱是凭据的一半。
		return preparedAccount{}, fmt.Errorf("第 %d 条记录缺少邮箱", line)
	}

	// 指纹模板:记录里指定了就用它(并校验存在);没指定就按批次内序号轮询。
	// ⚠️ 轮询比随机均衡,而且**可复现**:同一批文件每次导入得到同样的模板序列。
	fpID := p.rec.FingerprintID
	if fpID == 0 {
		tpls := im.opts.Templates
		if len(tpls) == 0 {
			tpls = browserfp.Templates()
		}
		if len(tpls) == 0 {
			return preparedAccount{}, errors.New("指纹模板库是空的")
		}
		fpID = tpls[idx%len(tpls)].ID
	} else if _, ok := browserfp.TemplateByID(fpID); !ok {
		// ⚠️ 模板 id 不是凭据,可以进错误文本(只有行号与 id)。
		return preparedAccount{}, fmt.Errorf("第 %d 条记录的指纹模板 %d 不存在", line, fpID)
	}

	// 设备 id:记录里指定了就用(注册时用过的那一个);没指定就生成。
	deviceID := strings.TrimSpace(p.rec.DeviceID)
	if deviceID == "" {
		deviceID = im.newUUID()
		if deviceID == "" {
			return preparedAccount{}, fmt.Errorf("第 %d 条记录:生成设备 id 失败", line)
		}
	}

	// 会话 id:永远新生成,且必须与设备 id 不同(P3-2/D3)。
	sessionID, err := im.newSessionID(deviceID)
	if err != nil {
		return preparedAccount{}, fmt.Errorf("第 %d 条记录: %w", line, err)
	}

	// 代理绑定:记录里手工指定了就用它;没指定就向分配器要一个。
	proxyURL := strings.TrimSpace(p.rec.ProxyURL)
	proxyIdentity := strings.TrimSpace(p.rec.ProxyIdentity)
	if proxyURL == "" {
		if im.allocator == nil {
			return preparedAccount{}, fmt.Errorf("第 %d 条记录没有代理绑定", line)
		}
		u, id, err := im.allocator.Allocate(ctx, email)
		if err != nil {
			// ⚠️ 分配器的 error 里不得含任何凭据,代理 URL 也不许带口令
			//   ——契约 L4 里写死了(已脱敏的 URL 是允许的)。
			return preparedAccount{}, fmt.Errorf("第 %d 条记录分配代理失败: %w", line, err)
		}
		proxyURL, proxyIdentity = u, id
	}

	return preparedAccount{
		line: line,
		account: Account{
			Email:         email,
			AccessToken:   p.rec.AccessToken,
			RefreshToken:  p.rec.RefreshToken,
			Status:        StatusFresh,
			FingerprintID: fpID,
			DeviceID:      deviceID,
			SessionID:     sessionID,
			ProxyURL:      proxyURL,
			ProxyIdentity: proxyIdentity,
		},
	}, nil
}

// newSessionID 生成一个与 deviceID 不同的会话 id。
//
// ⚠️ 「会话 id ≠ 设备 id」是硬约束(P3-2/D3):真浏览器里这两个是不同层级的值,
// 相同 ⇒ 上游一眼看出是模板农场。
func (im *Importer) newSessionID(deviceID string) (string, error) {
	for i := 0; i < sessionIDRetryLimit; i++ {
		s := im.newUUID()
		if s != "" && s != deviceID {
			return s, nil
		}
	}
	return "", fmt.Errorf("连续 %d 次生成的会话 id 都与设备 id 相同", sessionIDRetryLimit)
}

// newUUID 取一个 UUID。
func (im *Importer) newUUID() string {
	if im.opts.UUID != nil {
		return im.opts.UUID()
	}
	return util.NewUUID()
}

// checkBatchDuplicates 预检批内的设备 id / 会话 id 是否撞车。
//
// ⚠️ 数据库的 UNIQUE 约束也能兜住,但那只会告诉你「哪一列撞了」,
// 不会告诉你「和第几行撞的」—— 批量导入最需要后者。
func checkBatchDuplicates(items []preparedAccount) error {
	devSeen := map[string]int{}
	sessSeen := map[string]int{}
	for _, it := range items {
		d := it.account.DeviceID
		if prev, ok := devSeen[d]; ok {
			return fmt.Errorf("第 %d 条与第 %d 条的设备 id 相同", it.line, prev)
		}
		devSeen[d] = it.line
		s := it.account.SessionID
		if prev, ok := sessSeen[s]; ok {
			return fmt.Errorf("第 %d 条与第 %d 条的会话 id 相同", it.line, prev)
		}
		sessSeen[s] = it.line
	}
	return nil
}
