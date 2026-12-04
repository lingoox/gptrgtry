package imgapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"gptrgtry/internal/httpclient"
	"gptrgtry/internal/util"
)

// downloadAsset 下载一个图片资产。
//
// **两跳**:第一个端点只返回 JSON(里面有 download_url),
// 再拿 download_url 去 estuary 取字节才是图。
//
// ⚠️ estuary 不能带 Origin / Sec-Fetch-* 头 —— 带了上游返回 404。
// 所以这里单独组装一份只带 User-Agent 的头,不要复用 c.headers()。
func (c *Client) downloadAsset(ctx context.Context, conversationID string, a assetPointer) (Image, error) {
	if err := ctx.Err(); err != nil {
		return Image{}, err
	}
	path := c.assetPath(conversationID, a)

	h := c.headers("application/json")
	status, header, raw, err := c.getJSON(ctx, path, h)
	if err != nil {
		return Image{}, err
	}
	if status != http.StatusOK {
		return Image{}, c.httpError(path, status, header, raw)
	}

	var meta struct {
		DownloadURL string `json:"download_url"`
		URL         string `json:"url"`
		FileName    string `json:"file_name"`
		MimeType    string `json:"mime_type"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return Image{}, fmt.Errorf("imgapi: parse asset meta: %w", err)
	}
	u := meta.DownloadURL
	if u == "" {
		u = meta.URL
	}
	if u == "" {
		return Image{}, fmt.Errorf("imgapi: %s 没返回 download_url", path)
	}

	// estuary 的头单独组装:只带 User-Agent。
	estuaryHeaders := httpclient.AuroraHeaders{"User-Agent": c.userAgent}
	resp, err := c.HTTP.Request(httpclient.GET, u, estuaryHeaders, nil, nil)
	if err != nil {
		// ⚠️ 这一跳的 URL 里有 sig=(上游签发的一次性下载签名,等同资产级
		// bearer capability)—— 绝不能让它进错误文本。诊断信息(host、
		// dial tcp、连接被拒)必须留着,否则这条错误就没法排查了。
		return Image{}, fmt.Errorf("imgapi: fetch estuary: %w", safeTransportError(u, err))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		// ⚠️ 同一包规则:凡是把 transport 错误拼进文本的地方,一律走 safeTransportError。
		// 这一处的错误本身不含 URL,但规则要**统一** —— 下一个改这里的人
		// 不用再猜「这里要不要套」。
		return Image{}, fmt.Errorf("imgapi: read estuary: %w", safeTransportError(u, err))
	}
	if resp.StatusCode != http.StatusOK {
		return Image{}, fmt.Errorf("imgapi: estuary HTTP %d (%d bytes)", resp.StatusCode, len(data))
	}

	mime := meta.MimeType
	if mime == "" {
		mime = resp.Header.Get("Content-Type")
	}
	return Image{
		FileID:   a.ID,
		Filename: meta.FileName,
		MIME:     mime,
		Data:     data,
	}, nil
}

// assetPath 按资产类型选定位端点。
func (c *Client) assetPath(conversationID string, a assetPointer) string {
	if a.Scheme == "sediment" && conversationID != "" {
		return "/backend-api/conversation/" + conversationID + "/attachment/" + a.ID + "/download"
	}
	return "/backend-api/files/" + a.ID + "/download"
}

// getJSON 发一个 GET,返回状态码、响应头和原始响应体。
//
// 响应头要一起带出来:429 的 Retry-After 只在头里,
// 丢了它 Error.RetryAfter 就永远是 0(账号池拿不到冷却时长)。
func (c *Client) getJSON(ctx context.Context, path string, h httpclient.AuroraHeaders) (int, http.Header, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, nil, err
	}
	h = cloneHeaders(h)
	h.Set("Accept", "application/json")
	resp, err := c.HTTP.Request(httpclient.GET, c.BaseURL+path, h, nil, nil)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("imgapi: get %s: %w", path, safeTransportError(c.BaseURL+path, err))
	}
	defer resp.Body.Close()
	raw, err := readLimited(resp.Body)
	if err != nil {
		// ⚠️ 响应体超上限 ⇒ 内容一律丢掉,**状态码分类必须留着**
		// (429 → 限流;账号池靠它算冷却时长)——
		// 退化成一句普通的 fmt.Errorf ⇒ errmap 判成 transient
		// ⇒ **限流账号不被冷却,直接换号再打**。
		//
		// ⚠️ **两个 %w**:"超限"这个事实与分类**同时**留在错误链里
		// (与 postJSON 同一个形状)。
		if errors.Is(err, errResponseTooLarge) {
			return resp.StatusCode, resp.Header, nil, fmt.Errorf("imgapi: read %s: %w: %w", path,
				errResponseTooLarge,
				c.httpErrorNoBody(path, resp.StatusCode, resp.Header,
					fmt.Sprintf("响应体超过 %d 字节上限(内容已丢弃)", maxResponseBytes)))
		}
		// ⚠️ 同一包规则:transport 错误一律走 safeTransportError(见包级注释)。
		return 0, nil, nil, fmt.Errorf("imgapi: read %s: %w", path, safeTransportError(c.BaseURL+path, err))
	}
	return resp.StatusCode, resp.Header, raw, nil
}

// safeTransportError 把 transport 层错误包成一个**文本里没有地址**的错误。
//
// 为什么必须做:Go 的 http 客户端(fhttp 也是)返回的是 *url.Error,
// 它的 Error() 形如
//
//	Get "http://host/backend-api/estuary/content?id=file_x&sig=SECRET": dial tcp ...
//
// 整条 URL 被带了出来。estuary 的 download_url 里带 sig= —— 那是上游签发的
// 一次性下载签名(等同资产级 bearer capability),进了错误文本就等于进了
// 账号池日志。
//
// 而**诊断信息必须留着**:host、dial tcp、连接被拒 —— 抹成 "***" 等于
// 把排查线索也毁掉。所以这里只抹 URL 的 query 与 userinfo。
func safeTransportError(rawURL string, err error) error {
	return &safeErr{err: err, text: transportErrText(rawURL, err)}
}

// safeErr 是「文本安全、语义不变」的错误包装:
// Error() 给出去的是抹掉地址后的文本,
// Unwrap() 交回原错误 —— errors.Is/As 仍然可用
// (context.Canceled 之类不能因为包一层就丢掉)。
type safeErr struct {
	err  error
	text string
}

func (e *safeErr) Error() string { return e.text }

// Timeout / Temporary 透传内层错误的判定。
//
// 为什么要有:Unwrap 交回的是 *url.Error 的**脱敏副本**,而
// url.Error.Timeout() 的实现是「看 e.Err 是不是 net.Error」——
// 内层错误一旦被包成 safeErr 而 safeErr 自己不实现这两个方法,
// Timeout() / Temporary() 就恒为 false ⇒ 语义被改掉了。
func (e *safeErr) Timeout() bool {
	t, ok := e.err.(interface{ Timeout() bool })
	return ok && t.Timeout()
}

func (e *safeErr) Temporary() bool {
	t, ok := e.err.(interface{ Temporary() bool })
	return ok && t.Temporary()
}

// Unwrap 交回原始错误,保住 errors.Is / errors.As 的语义。
//
// ⚠️ **但交回去的不是原样的那一份** —— 若是 *url.Error,交回的是一份
// **脱敏副本**:URL 字段里的 query(estuary 的 `sig=` 就在那儿)与 userinfo
// 已经被抹掉,内层错误的文本也一并脱敏。
//
// 为什么:调用方若写 `var ue *url.Error; errors.As(err, &ue)`,
// 再打印 ue.Error() 或 ue.URL,**签名又出来了** ——
// safeErr.Error() 给的文本是干净的,可错误链里还留着脏的那一份。
//
// ⚠️ errors.Is(context.Canceled) 必须仍然成立 ——
// 副本的 Err 字段指向**同一个**内层错误(只是文本被脱敏),
// 语义链没断;Timeout() / Temporary() 也照样透传(见上面两个方法)。
func (e *safeErr) Unwrap() error {
	var ue *url.Error
	if !errors.As(e.err, &ue) || ue == nil {
		return e.err
	}
	ue2 := *ue
	ue2.URL = redactURL(ue.URL)
	if ue.Err != nil {
		// 内层错误的文本里也可能带 URL / 裸键值对 ⇒ 一并脱敏。
		// (safeErr 的 Unwrap 仍交回原错误 ⇒ errors.Is / errors.As 不受影响。)
		ue2.Err = &safeErr{err: ue.Err, text: transportErrText("", ue.Err)}
	}
	return &ue2
}

// transportErrText 从 transport 错误里取出**不带地址**的文本。
//
// 做法参照 internal/proxy/normalize.go 的 parseReason:只取内层的错误理由
// (ue.Err)与 Op。**不 import internal/proxy** —— imgapi 是纯协议库。
func transportErrText(rawURL string, err error) string {
	text := err.Error()
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		text = strings.TrimSpace(ue.Op + " " + ue.Err.Error())
	}
	// 双保险:万一内层错误自己也提到了这条 URL(或别的带 query 的 URL),
	// 照样把 query 与 userinfo 抹掉。
	if rawURL != "" {
		text = strings.ReplaceAll(text, rawURL, redactURL(rawURL))
	}
	text = urlInTextRe.ReplaceAllStringFunc(text, redactURL)
	// 兜底:按**键名**抹键值对(见 secretKVRe 的注释)。
	text = secretKVRe.ReplaceAllString(text, "${1}=***")
	// 最后再过一遍凭据词脱敏:cookie / Bearer / JWT / 邮箱 / `token: xxx`
	// 这些形态**不是「键=值」**,上面的规则一条都认不出来。
	// (凭据词脱敏原来只在「构造上游错误消息」时被调用 ⇒ transport 文本
	//  一条都没过 ⇒ 与「邮箱一律不进错误文本」这条硬约束擦边。)
	//
	// ⚠️ **实现已下沉到 internal/util.RedactSecrets**(全仓唯一的一份,
	// internal/auth 与 internal/proxy 现在也用它,账本 **M728**)。
	//
	// ⚠️ **幂等**:已经是 "***" 的值不会被二次破坏
	// (labelledSecretRe 的值字符集不含 "*" ⇒ "sig=***" 匹配不上)。
	text = util.RedactSecrets(text)
	return strings.TrimSpace(text)
}

// urlInTextRe 认出错误文本里夹带的 URL。
var urlInTextRe = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.\-]*://[^\s"'<>]+`)

// secretKVRe 是「按键名」的兜底替换:裸 `sig=xxx` / `token=xxx` 之类。
//
// 为什么需要它:上面的规则只认**完整 URL**(scheme://…)——
// 上游自己在错误文本里回显**裸** `sig=xxx` 时,那段文本匹配不到任何 URL 规则
// ⇒ 原样留在错误文本里。P2-4 的复审实测出**两条**这样的漏网路径:
//
//	① 不走 *url.Error 的路径(`upstream said: sig=SUPERSECRET is invalid`);
//	② 走 *url.Error 分支时**内层**错误里的裸 `sig=`(该分支只丢外层 URL)。
//
// ⚠️ 取舍:宁可多抹、不能漏抹 —— 所以键名表给得宽,
// 且键名前面允许有别的词(`mysig=` 也要挡)。
//
// ⚠️ 只抹**键值对**,其余文本一个字都不动 ——
// 「upstream said: sig=*** is invalid」里的诊断信息必须留着。
var secretKVRe = regexp.MustCompile(`(?i)\b([a-z0-9_\-]*(?:sig|signature|token|key|secret|password|passwd|authorization|auth|bearer)[a-z0-9_\-]*)\s*=\s*([^\s"'&;]+)`)

// redactURL 抹掉 URL 的 query 与 userinfo,保留 scheme/host/path。
//
// 保留 host 与 path 是刻意的:排查时要看得见「连的是哪个主机、哪条路径」,
// 要看不见的是 query 里的一次性签名和 userinfo 里的口令。
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "***"
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	return u.String()
}
