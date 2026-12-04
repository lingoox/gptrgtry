// Package cliconf 是「一行一个开关」的配置文件读取器。
//
// ⚠️ **为什么单独一个包**:cmd/regtest 与 cmd/gateway 都要读配置文件,
// 而配置文件的**格式规则**只有一份 ——
// 抄成两份,规则一改就只改一处 ⇒ 迟早漂。
// (这份实现原本住在 cmd/regtest/config.go 里,是 package main,别的命令 import 不了。)
//
// ⚠️ **本包只做解析,不懂任何具体的开关名** ——
// 开关有哪些、默认值是什么,归各自的命令管。
//
// ⚠️ **配置文件的格式规则只写在这一处**(下面各函数的注释里**不重复**):
// 写两遍,改规则时就只改了一处 ⇒ 文档自己先漂起来。
//
// 配置文件支持。
//
// 为什么要有:代理那几套配置(池文件、池 API、粘性网关、探活地址、状态文件)
// 每次敲一遍又长又容易错;而它们又都是**不常变**的东西
// (货源换得少,换来换去就那几个值)。
// 所以让它们能写进一个文件,命令行只管当次的动作(邮箱、验证码、跑第几个号)。
//
// 格式:**一行一个开关**,与命令行**用同一个开关名**:
//
//	-proxy-file=proxies.txt
//	-proxy-token=${RESIN_PROXY_TOKEN}
//
// ⚠️ **只认 `-开关=值` 这一种写法** ——
// flag 包还支持 `-开关 值`(空格分隔),**配置文件里不支持**:
// 写成 `-proxy-file proxies.txt` 会被当成一个整体的开关名,
// flag 那边报「flag provided but not defined」,报错完全不指向真正原因。
//
// 规则:
//   - `#` 开头是注释,空行忽略;
//   - 开关名以 `-` 开头(也接受 `--`);
//   - 值里可以写 `${NAME}`,解析时换成环境变量的值 ——
//     口令/token 用这个写法,文件里就不留明文凭据了;
//   - 命令行里给的开关**覆盖**配置文件里的同名开关 ——
//     **这条由调用方保证**:文件读出来的参数必须排在命令行参数**前面**
//     (flag 包是后者覆盖前者)。
//     `cmd/regtest` 的做法:`parseArgs = append(fileArgs, rest...)`。
//
// 注意:配置文件**不能**引用环境变量的默认值以外的 shell 展开
// (没有 `$(...)`、没有 `~`),要复杂的东西自己在外面处理好再写进来。
package cliconf

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"gptrgtry/internal/pgdsn"
	"gptrgtry/internal/util"
)

// envVarRe 匹配 ${NAME} 形式的环境变量引用。
var envVarRe = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*\}`)

// SplitConfigArg 从参数里摘出 -config,返回配置文件路径与剩下的参数。
//
// 单独摘出来而不是交给 flag 包:配置文件的内容必须在解析**之前**读出来,
// 才能排在命令行参数前面(让命令行覆盖它)。
func SplitConfigArg(args []string) (path string, rest []string, err error) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-config" || a == "--config":
			if i+1 >= len(args) {
				return "", nil, errors.New("-config 后面要跟配置文件路径")
			}
			path = args[i+1]
			i++
		case strings.HasPrefix(a, "-config="), strings.HasPrefix(a, "--config="):
			path = strings.SplitN(a, "=", 2)[1]
		default:
			rest = append(rest, a)
		}
	}
	return path, rest, nil
}

// ConfigFileArgs 读配置文件,返回可以喂给 flag 包的参数列表。
//
// ⚠️ **配置文件的格式规则只写一遍** —— 在**包文档**里(见本文件顶部)。
// 这里**不重复**那几条规则:写两遍,改规则时就只改了一处 ⇒ 文档自己先漂起来。
//
// ⚠️ 本函数**只返回文件里的参数**,不负责合并 ——
// 「命令行覆盖文件」的顺序由**调用方**保证(文件参数要排在前面)。
func ConfigFileArgs(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读配置文件 %s 失败: %w", path, err)
	}
	var out []string
	for i, line := range strings.Split(string(raw), "\n") {
		lineNo := i + 1
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.HasPrefix(line, "-") {
			// ⚠️ **不许原样回显整行** —— 配置文件里可能写着带口令的 DSN
			//   (运维把 `-accounts-dsn=postgres://u:口令@…` 里的 `-` 漏掉时最常见)
			//   ⇒ 原样回显 = **口令进错误文本** ⇒ 一路走到 stderr ⇒ 进日志/告警/工单。
			// ⇒ 只回显**脱敏后**的行(行号照旧,诊断价值留住)。
			return nil, fmt.Errorf("配置文件 %s 第 %d 行不是开关(要以 - 开头): %q", path, lineNo, redactLine(line))
		}
		// `--flag` 和 `-flag` 都认。
		line = strings.TrimPrefix(strings.TrimPrefix(line, "-"), "-")
		if line == "" {
			return nil, fmt.Errorf("配置文件 %s 第 %d 行是个空的开关", path, lineNo)
		}
		expanded, err := ExpandEnv(line)
		if err != nil {
			return nil, fmt.Errorf("配置文件 %s 第 %d 行: %w", path, lineNo, err)
		}
		out = append(out, "-"+expanded)
	}
	return out, nil
}

// redactedMarker 是脱敏后替换凭据用的标记。
const redactedMarker = "[口令已隐藏]"

// fullyRedacted 是「**整段抹掉**」的标记（值本身就是凭据时用）。
const fullyRedacted = "***"

// redactLine 抹掉一行里可能出现的凭据。
//
// ⚠️ **为什么需要它** —— 配置文件里可能写着带口令的 DSN、代理地址、节点注册密钥
// (运维把 `-accounts-dsn=postgres://u:口令@…` 里的 `-` 漏掉时最常见)
// ⇒ 这一行若被**原样回显**进错误文本 ⇒ 口令一路走到 stderr ⇒ 进日志/告警/工单。
//
// ⚠️ **两步,顺序不能反** ——
//
//	① **逐个片段**:规则 A(键名含凭据词)与规则 B(值是带凭据的代理地址),
//	   见 redactFragments;片段里的 URL 形态(`scheme://…@host`)也在这一步
//	   **按片段**把整段 userinfo 抹掉,只留 `scheme://[口令已隐藏]@host`;
//	   ⚠️ **为什么整段抹** —— 口令里带 '@'(没做 percent 编码)时,
//	   「第一个 '@' 之前的那一截」**不是**完整的口令 ⇒ 只抹口令会漏掉后半截。
//	② 其余形态:复用 internal/pgdsn 认出的口令形态
//	   (keyword=value 形态 / URI query 形态 / percent 编码形态)逐字替换。
//
// ⚠️ **① 要在 ② 之前** —— 规则 B 认的是「带凭据的地址」,DSN 也是这种地址
//
//	⇒ ① 用的是「保住 query」的那一版抹法 ⇒ query 不丢;② 再收尾。
//
// ⚠️ **「什么算口令」只有一份实现** —— internal/pgdsn 是全仓唯一的 DSN 脱敏器,
// internal/util 是全仓唯一的代理脱敏实现 ⇒ 这里**只做替换**,不自己另认形态
// ⇒ 抄一份迟早漂。
//
// ⚠️ **不成环** —— internal/pgdsn 只依赖标准库(errors / net/url / strings)；
// internal/util 也是 stdlib-only 的叶子包(只多依赖一个外部 tokenizer 库)
// ⇒ 两者都不依赖本包 ⇒ 引这两个依赖没有环。
func redactLine(line string) string {
	line = redactFragments(line)
	for _, pw := range pgdsn.Passwords(line) {
		if pw == "" {
			continue
		}
		line = strings.ReplaceAll(line, pw, redactedMarker)
	}
	return line
}

// credentialKeyWords 是「**键名里含它 ⇒ 值就是凭据**」的词表（**规则 A**）。
//
// ⚠️ **要加词往这儿加** —— 表 + isSensitiveKey 里的匹配函数,加一行即可。
//
// ⚠️ **为什么是「含凭据词」而不是「具体开关名」** ——
//
//	① **与本包自己的设计原则冲突**:internal/cliconf 的包文档写着
//	   「⚠️ **本包只做解析,不懂任何具体的开关名**」——
//	   表里出现 `control-secret` 这种具体开关名就破了这条;
//	② **具体开关名永远列不全** ⇒ 将来新造一个凭据开关 = 开一个泄漏口
//	   (`credential` / `auth` / `-passphrase` 这类新名字都会漏)。
//
// ⚠️ **误抹面与 internal/imgapi 的 secretLabelPattern 同款** ——
// `monkey=` / `valid=` 之类也会被抹 ⇒ 卡片方向是「**宁可多抹一点散文,
// 也不能漏凭据**」⇒ **认**,不必缩小。
var credentialKeyWords = []string{
	"secret",
	"token",
	"password",
	"passwd",
	"passphrase",
	"apikey",
	"api-key",
	"key",
	"credential",
	"auth",
}

// isSensitiveKey 判断键名是不是「含凭据词」（**规则 A**）。
func isSensitiveKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	// ⚠️ **前缀的 `-` 不参与判断** —— 这一行本来就该以 `-` 开头，
	//   而「漏了 `-`」正是这里被回显的原因 ⇒ 两种形态要一样对待。
	k = strings.TrimLeft(k, "-")
	for _, w := range credentialKeyWords {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

// redactFragments 扫**整行**的每一个片段，把该脱敏的片段脱敏。
//
// ⚠️ **为什么必须扫全行** —— 之前只切了**第一个** `=`
// ⇒ `foo=bar control-secret=…` 这种「一行里挤了多个开关」的写法
//
//	后面的凭据会**原样**出去 ⇒ 节点注册密钥泄漏。
//
// ⚠️ **一个片段 = 「键 + 值」** —— 值的取法见 scanFragments
// （`key = value` / `key =value` / `key= value` / `key=value` 一样处理，
// 以及**根本没有 `=`** 的写法）。
//
// ⚠️ **为什么不能「按空白切 token」** —— 那样 `key = value` 会被切成
// `key` / `=` / `value` **三个** token ⇒ 键名与值都认不出来
// ⇒ 凭据**原样**回显（上一轮引入的回归）。
//
// ⚠️ **三条规则** ——
//
//	① **规则 A（键名含凭据词）**：值整段抹成 `***`（键名照旧回显 ⇒ 诊断价值）；
//	② **规则 B（值是带凭据的代理地址）**：只抹口令，host:port 留住；
//	③ **URL 形态**：整段 userinfo 抹掉（**按片段**处理 ⇒ 不跨片段吞内容）。
func redactFragments(line string) string {
	var b strings.Builder
	prev := 0
	for _, f := range scanFragments(line) {
		// 片段之间的空白：原样保留（诊断价值：行里的结构看得出来）。
		b.WriteString(line[prev:f.start])
		prev = f.end
		switch {
		case f.maskAll:
			// 孤零零的一个含凭据词的片段：它自己更可能是**那个值**
			//（键不会单独成行）⇒ 宁可多抹，也不能把凭据原文留着。
			b.WriteString(fullyRedacted)
		case f.hasEq && isSensitiveKey(f.key):
			// 规则 A：键名含凭据词 ⇒ 值整段抹掉（键名照旧回显）。
			b.WriteString(line[f.start:f.valStart])
			b.WriteString(fullyRedacted)
		case f.hasEq && util.HasProxyCredentials(f.val):
			// 规则 B：值是带凭据的代理地址 ⇒ 只抹口令，host:port 留住。
			masked, _ := util.RedactProxyCredentials(f.val)
			b.WriteString(line[f.start:f.valStart])
			b.WriteString(redactUserinfo(masked))
		case f.hasEq:
			b.WriteString(line[f.start:f.valStart])
			b.WriteString(redactUserinfo(f.val))
		case !f.hasEq && f.val != "" && isSensitiveKey(f.key):
			// 规则 A **不依赖 `=`** —— `control-secret placeholder-secret`
			// 这种写法也得认出来 ⇒ 值整段抹掉。
			b.WriteString(line[f.start:f.valStart])
			b.WriteString(fullyRedacted)
		default:
			// 裸片段：没有键值对 ⇒ 它自己就是值
			// ⇒ 规则 B 与 URL 兜底照旧适用。
			b.WriteString(redactUserinfo(maskedProxy(line[f.start:f.end])))
		}
	}
	b.WriteString(line[prev:])
	return b.String()
}

// fragment 是「**键 + 值**」的一个片段。
//
// ⚠️ **为什么要有这个结构** —— 「按空白切 token」会把 `key = value` 切成三个 token
// ⇒ 键名与值都认不出来 ⇒ 凭据原样回显 ⇒ 必须按**结构**切。
type fragment struct {
	start    int    // 片段在原行里的起点
	end      int    // 片段在原行里的终点
	valStart int    // 值的起点（没有值时 = end）
	key      string // 键名
	val      string // 值（没有值时是空串）
	hasEq    bool   // 键与值之间有没有 `=`
	maskAll  bool   // 整个片段都要抹掉（孤零零的含凭据词的片段）
}

// scanFragments 把整行切成「键 + 值」的片段。
//
// ⚠️ **值的取法** ——
//
//	① **有 `=`**（`=` 可以在键后，也可以隔着空白）：值 = `=` 之后的下一个非空白片段；
//	② **没有 `=` 但键名含凭据词**：值 = 下一个非空白片段
//	   （`control-secret placeholder-secret` 这种写法 ⇒ 规则 A 不依赖 `=`）；
//	③ **两者都不是**：这是一个**裸片段** —— 它自己就是一个值。
//
// ⚠️ **一个片段只切键与值之间那一个 `=`** —— 值里可以带 `=`
// (base64 尾部 `==`)⇒ 后面的 `=` 属于**值**。
//
// ⚠️ **含凭据词的键，值一直吃到行尾** —— 凭据值里可能有空格
// (`control-secret=my secret` 的 `secret` 落在另一个片段里)
// ⇒ 只抹第一个片段会漏掉后半截 ⇒ 宁可多抹一点散文，也不能漏凭据。
func scanFragments(line string) []fragment {
	var out []fragment
	i := 0
	for i < len(line) {
		// 跳过片段之间的空白。
		for i < len(line) && isSpaceByte(line[i]) {
			i++
		}
		if i >= len(line) {
			break
		}
		// 键：到空白或 `=` 为止（`=` 只切键与值之间那一个）。
		keyStart := i
		for i < len(line) && !isSpaceByte(line[i]) && line[i] != '=' {
			i++
		}
		f := fragment{start: keyStart, end: i, valStart: i, key: line[keyStart:i]}
		// 键后面（可能隔着空白）是不是 `=`？
		eqAt := -1
		if i < len(line) && line[i] == '=' {
			eqAt = i
		} else {
			j := i
			for j < len(line) && isSpaceByte(line[j]) {
				j++
			}
			if j < len(line) && line[j] == '=' {
				eqAt = j
			}
		}
		if eqAt >= 0 {
			f.hasEq = true
			// 值：`=` 之后的下一个非空白片段。
			v := eqAt + 1
			for v < len(line) && isSpaceByte(line[v]) {
				v++
			}
			valStart := v
			for v < len(line) && !isSpaceByte(line[v]) {
				v++
			}
			f.valStart = valStart
			f.val = line[valStart:v]
			f.end = v
			// ⚠️ **含凭据词的键，值一直吃到行尾**（见函数注释）。
			if isSensitiveKey(f.key) {
				f.val = line[valStart:]
				f.end = len(line)
			}
			out = append(out, f)
			i = f.end
			continue
		}
		// 没有 `=`：
		if isSensitiveKey(f.key) {
			// ⚠️ **规则 A 不依赖 `=`**（见函数注释的 ②）。
			v := i
			for v < len(line) && isSpaceByte(line[v]) {
				v++
			}
			valStart := v
			for v < len(line) && !isSpaceByte(line[v]) {
				v++
			}
			if valStart < v {
				f.valStart = valStart
				f.val = line[valStart:]
				f.end = len(line)
			} else {
				// 孤零零的一个含凭据词的片段 ⇒ 整段抹掉（见 redactFragments）。
				f.maskAll = true
			}
			out = append(out, f)
			i = f.end
			continue
		}
		// 裸片段：没有键值对。
		out = append(out, f)
		i = f.end
	}
	return out
}

// maskedProxy 抹掉裸片段里的代理口令（规则 B）。
//
// ⚠️ **裸片段也要走规则 B** —— 一行里可能只有一个代理地址
// (`1.2.3.4:8080:bob:pw`)⇒ 它自己就是值 ⇒ 口令不许原样出去。
func maskedProxy(s string) string {
	if util.HasProxyCredentials(s) {
		masked, _ := util.RedactProxyCredentials(s)
		return masked
	}
	return s
}

// isSpaceByte 判断是不是空白字符。
//
// ⚠️ **按字节判** —— 只认 ASCII 空白 ⇒ 多字节字符(中文)的字节都 >= 0x80
// ⇒ 不会被误当成空白。
func isSpaceByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

// redactUserinfo 把 URL 形态里的整段 userinfo 抹掉。
//
// ⚠️ **只认 `://` 之后、第一个 '@' 之前的那一段** ——
//
//	没有 '@' 就没有 userinfo(例如 `postgres://host/db` 这种无凭据的写法)⇒ 原样返回。
//
// ⚠️ **按片段调用,不按整行** —— 在整行上找 `://` 与 `@` 会**跨片段**吞内容
// (`foo=http://h -x=a@b` ⇒ `-x=a` 被一起抹掉)
// ⇒ 只在**一个片段内部**找 ⇒ 跨片段的散文保住(诊断价值)。
func redactUserinfo(fragmentText string) string {
	i := strings.Index(fragmentText, "://")
	if i < 0 {
		return fragmentText
	}
	rest := fragmentText[i+3:]
	at := strings.Index(rest, "@")
	if at < 0 {
		return fragmentText
	}
	return fragmentText[:i+3] + redactedMarker + rest[at:]
}

// ExpandEnv 把 ${NAME} 换成环境变量的值。
//
// 为什么支持:配置文件里经常有网关口令、代理密码、API token。
// 写成明文就等于把凭据存盘(还得担心误提交),引用环境变量就只剩名字。
func ExpandEnv(s string) (string, error) {
	var missing []string
	out := envVarRe.ReplaceAllStringFunc(s, func(m string) string {
		name := strings.TrimSuffix(strings.TrimPrefix(m, "${"), "}")
		v, ok := os.LookupEnv(name)
		if !ok {
			missing = append(missing, name)
			return ""
		}
		return v
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("引用了没设置的环境变量: %s", strings.Join(missing, ", "))
	}
	return out, nil
}
