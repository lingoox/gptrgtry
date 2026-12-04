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
//	   把整段 userinfo 抹掉,只留 `scheme://[口令已隐藏]@host`;
//	   ⚠️ **为什么整段抹** —— 口令里带 '@'(没做 percent 编码)时,
//	   「第一个 '@' 之前的那一截」**不是**完整的口令 ⇒ 只抹口令会漏掉后半截。
//	   ⚠️ **这一层可能跨片段** —— 规则 B 脱敏的那一截是「凭据区域」
//	   (可能跨片段)⇒ 散文会被一起吞掉 ⇒ **方向安全**的取舍(已登记 M716)。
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
//	③ **URL 形态**：整段 userinfo 抹掉（**在凭据区域上**做 ⇒ 可能跨片段 ⇒ 见下面的说明）。
//
// ⚠️ **规则 B 的「凭据区域」要切边界** ——
//
//	**判定**看的是「值 → 行尾」整截（代理口令里可能有空格 ⇒ 形状必须能在整条尾巴上认），
//	**脱敏**却只作用于「凭据区域」= 值起点 → **下一个敏感键值片段之前**：
//
//	proxy=bob:pw@host:port control-secret=…
//	└───────── 凭据区域 ─────────┘└─ 这个片段仍要过规则 A ─┘
//
//	若把整条尾巴一起交出去（或者抹完就 `break`），
//	后面那个 `control-secret` 的值就**原样**进了错误文本（F9 · Critical 回退）。
//
// ⚠️ **区域之后不许 `break`** —— 区域之后的片段**继续**走规则 A / 规则 B；
// 被区域覆盖掉的片段**跳过**（它们的原文已经由区域那一截的脱敏结果带上了）。
//
// ⚠️ **安全网两处都要有** —— 判定说有凭据、却抹不动 ⇒ 整段抹掉（方向安全）。
func redactFragments(line string) string {
	frags := scanFragments(line)
	var b strings.Builder
	prev := 0
	// skipUntil：凭据区域已经吃到的位置 —— 这段里的片段**不再单独处理**
	//（它们的原文已经由区域那一截的脱敏结果带上了）。
	skipUntil := 0
	for i, f := range frags {
		if f.start < skipUntil {
			// 被凭据区域覆盖掉的片段 ⇒ 跳过。
			// ⚠️ **但不许把整个扫描停掉** —— 区域**之后**的片段还要继续走规则 A / 规则 B。
			continue
		}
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
		case f.hasEq && (hasProxyCredentialsIn(line[f.valStart:f.end]) || hasProxyCredentialsIn(line[f.valStart:])):
			// 规则 B：值是带凭据的代理地址 ⇒ 只抹口令，host:port 留住。
			//
			// ⚠️ **凭据区域 = 值 → 「下一个敏感键值片段之前」**（见 credentialRegionEnd）
			//   ⇒ 代理口令里的空格不会把口令切成两段 ⇒ 不会漏掉后半截（F7）；
			//   ⇒ 而**代理片段之后**的敏感键值**不在**区域里
			//   ⇒ 它仍要过规则 A（F9：它的值不许原样进错误文本）。
			//
			// ⚠️ **判据是「自己的值」∪「值 → 行尾」** ——
			//   ① 「自己的值」：形状在这一截上就认得出来（最常见）；
			//   ② 「值 → 行尾」：口令里可能有空格 ⇒ 形状要跨过空格才认得出（F7）。
			//   ⇒ 两条都要：**只看自己的值**会漏掉「口令带空格」的形态，
			//   **只看行尾**会漏掉「后面有 `://`（比如 DSN）时形状认不出」的那种。
			regionEnd := credentialRegionEnd(frags, i, line)
			masked, ok := maskProxyRegion(line, f.valStart, regionEnd)
			if !ok {
				// 判定说有凭据、却抹不掉 ⇒ 宁可整段抹掉（方向安全）。
				masked = fullyRedacted
			}
			b.WriteString(line[f.start:f.valStart])
			b.WriteString(redactUserinfo(masked))
			// 区域到此为止 ⇒ 后面的片段**继续**走规则 A / 规则 B（不许 `break`）。
			prev = regionEnd
			skipUntil = regionEnd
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
			//
			// ⚠️ **同样要看到行尾** —— 裸代理地址的口令里也可能有空格
			//   (`1.2.3.4:8080:bob:my pw`)⇒ 只抹片段 ⇒ 半个口令原样出去。
			//
			// ⚠️ **判据是「自己这一截」∪「自己 → 行尾」**（理由同上）。
			regionEnd := credentialRegionEnd(frags, i, line)
			hasCred := hasProxyCredentialsIn(line[f.start:f.end]) || hasProxyCredentialsIn(line[f.start:])
			masked, ok := maskProxyRegion(line, f.start, regionEnd)
			if !ok && hasCred {
				// 安全网（与「有 `=`」那一支**对称**）：判定说有凭据、却抹不掉
				// ⇒ 宁可整段抹掉，也不能把凭据原样留着（F10）。
				masked, ok = fullyRedacted, true
			}
			if ok {
				b.WriteString(redactUserinfo(masked))
				// 区域到此为止 ⇒ 后面的片段**继续**走规则 A / 规则 B（不许 `break`）。
				prev = regionEnd
				skipUntil = regionEnd
				continue
			}
			b.WriteString(redactUserinfo(line[f.start:f.end]))
		}
	}
	b.WriteString(line[prev:])
	return b.String()
}

// credentialRegionEnd 算「凭据区域」的终点（**不含**）。
//
// ⚠️ **为什么要切这个边界** —— 规则 B 命中时，若把「值 → 行尾」整截交出去，
//
//	那一截里**后面**的敏感键值（`proxy=… control-secret=…`）也会被原样带走
//	⇒ 那条凭据整条进错误文本（F9 · Critical 回退）。
//	⇒ 区域必须停在**下一个敏感键值片段**之前 ⇒ 那个片段仍要过规则 A。
//	⇒ 判据与规则 A **同一份**（键名含凭据词）⇒ 不会有第二套口径。
//
// ⚠️ **尾巴里没有敏感键值片段时** —— 区域 = **整条尾巴**
//
//	⇒ 代理口令里的空格被吃到（F7：半个口令不许漏出去）。
//
// ⚠️ **区域末尾的空白不算区域的一部分** —— 抹完之后空白还在原位
//
//	⇒ 行里的结构看得出来（诊断价值）。
func credentialRegionEnd(frags []fragment, idx int, line string) int {
	end := len(line)
	for j := idx + 1; j < len(frags); j++ {
		if isSensitiveKey(frags[j].key) {
			end = frags[j].start
			break
		}
	}
	for end > 0 && isSpaceByte(line[end-1]) {
		end--
	}
	return end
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

// maskProxyRegion 抹掉「凭据区域」里的代理口令（规则 B 的落地处）。
//
// ⚠️ **凭据区域 = 值起点 → 区域终点**（终点由 credentialRegionEnd 算）
//
//	代理口令里可能有空格（`1.2.3.4:8080:bob:my pw` ⇒ 口令其实是 "my pw"）
//	⇒ 交出去的那一截必须**跨过空格** ⇒ 口令的后半截才不会被漏出去（F7）。
//
// ⚠️ **整段抹完之后再逐片段抹一遍** —— 整段的形状判定在「区域里有多个凭据」时
//
//	可能挑了**后面**那个（`user:pass@host` 形态取的是**最后一个** '@'）
//	⇒ 前面的凭据就留在区域里没被抹 ⇒ 逐片段再抹一遍兜住
//	⇒ 覆盖面与旧版（逐片段抹）一致 ⇒ 不会比旧版露出更多。
//
// 返回（脱敏后的这一截, 有没有抹掉东西）。
//
// ⚠️ **「有没有抹掉东西」这个返回值是安全网** —— 判定说「有凭据」
// 而这一层却抹不动 ⇒ 调用方宁可整段抹掉，也不能把凭据原样留着。
func maskProxyRegion(line string, start, end int) (string, bool) {
	part := line[start:end]
	masked := maskedProxy(part)
	if masked == part {
		// 整段认不出形状 ⇒ 逐片段自己抹（保底：区域里可能有多个凭据）。
		masked = maskFragmentsIndividually(part)
		if masked == part {
			return part, false
		}
		return masked, true
	}
	return maskFragmentsIndividually(masked), true
}

// maskFragmentsIndividually 逐个片段抹掉凭据（**不切凭据区域**的那一层）。
//
// ⚠️ **为什么要有它** —— 整段（区域）的形状判定在「区域里有多个凭据」时
//
//	可能挑了**后面**那个 ⇒ 前面的凭据留在区域里没被抹
//	⇒ 抹完整段之后**再逐片段抹一遍** ⇒ 覆盖面与旧版（逐片段抹）一致。
//
// ⚠️ **这一层没有安全网** —— 它只是「再抹一遍」，
//
//	抹不动就原样留着（真正的安全网在 maskProxyRegion 那一层）。
func maskFragmentsIndividually(text string) string {
	var b strings.Builder
	prev := 0
	for _, f := range scanFragments(text) {
		b.WriteString(text[prev:f.start])
		switch {
		case f.maskAll:
			b.WriteString(fullyRedacted)
		case f.hasEq && isSensitiveKey(f.key):
			b.WriteString(text[f.start:f.valStart])
			b.WriteString(fullyRedacted)
		case f.hasEq:
			b.WriteString(text[f.start:f.valStart])
			b.WriteString(redactUserinfo(maskedProxy(f.val)))
		default:
			b.WriteString(redactUserinfo(maskedProxy(text[f.start:f.end])))
		}
		prev = f.end
	}
	b.WriteString(text[prev:])
	return b.String()
}

// maskedProxy 抹掉一截文本里的代理口令（规则 B）。
//
// ⚠️ **裸片段也要走规则 B** —— 一行里可能只有一个代理地址
// (`1.2.3.4:8080:bob:pw`)⇒ 它自己就是值 ⇒ 口令不许原样出去。
//
// ⚠️ **给进来的这一截要够长（能跨过空格）** —— 代理口令里可能有空格
// (`1.2.3.4:8080:bob:my pw` ⇒ 口令其实是 "my pw")
// ⇒ 只交**第一个空白之前**的那一截 ⇒ 只抹掉 "my"
// ⇒ "pw" 落在下一个片段里 ⇒ **半个口令**原样出去。
// ⇒ 交出去的那一截是「凭据区域」（见 credentialRegionEnd）：它够长才吃得到整个口令。
//
// ⚠️ **形状判定只走 internal/util** —— 这里**不**另写一份四段式判定
// ⇒ 抄一份迟早漂 ⇒ 将来 util 认出新写法时，这一处自动跟上。
//
// ⚠️ **util 认不出来时的兜底** —— util 吃不下带**裸空格**的 URL
// (`http://bob:my pw@1.2.3.4:8080` ⇒ url.Parse 报错)
// ⇒ 这种写法里**确实藏着口令** ⇒ 形态上像带 userinfo 就**整段抹掉**
// （方向安全：宁可多抹，也不能漏凭据）。
func maskedProxy(s string) string {
	if masked, ok := util.RedactProxyCredentials(s); ok {
		return masked
	}
	if masked, ok := userinfoURLMasked(s); ok {
		return masked
	}
	return s
}

// hasProxyCredentialsIn 判断「一截文本」里有没有代理凭据。
//
// ⚠️ **为什么不能只看第一个片段** —— 代理口令里可能有空格
// (`bob:my pw@1.2.3.4:8080` ⇒ 口令是 "my pw")
// ⇒ 只看 `bob:my` ⇒ util **认不出**有凭据 ⇒ 尾巴原样出去。
// ⇒ 判据交给**整条尾巴**。
//
// ⚠️ **util 认不出来时的兜底** —— 带裸空格的 URL 连 util 都吃不下
// ⇒ 里面却**确实藏着口令** ⇒ 形态上像带 userinfo 就当成「有凭据」。
//
// ⚠️ **判定与脱敏用同一份判据** —— util 那半边是
// `HasProxyCredentials` ↔ `RedactProxyCredentials`（internal/util 的契约），
// userinfo 那半边是 `userinfoURLMasked` 一个函数说了算
// ⇒ 「判出来有凭据」就一定抹得掉 ⇒ 两者不可能不一致。
//
// ⚠️ **判定看的是「值 → 行尾」，脱敏只作用于「凭据区域」** ——
//
//	这两者**故意**不是同一截：判定要看得够远（口令里可能有空格），
//	脱敏要切得够短（区域之后的敏感键值仍要过规则 A）。
//	⇒ 两截不一致时，「判定说有凭据、脱敏却抹不动」⇒ **安全网整段抹掉**。
func hasProxyCredentialsIn(s string) bool {
	if util.HasProxyCredentials(s) {
		return true
	}
	_, ok := userinfoURLMasked(s)
	return ok
}

// userinfoURLMasked 把「形态上像带 userinfo 的 URL」里的整段 userinfo 抹掉。
//
// ⚠️ **判据：userinfo 段里同时有 ':' 与 '@'** ——
// userinfo 段 = 「`://` 之后、第一个 `/` `?` `#` 之前」那一截
// （URL 的 userinfo 到那里就结束了）。
//   - 有 '@' ⇒ 里面有「用户名@」那一截；
//   - 又有 ':' ⇒ 用户名后面还跟着**口令** ⇒ 里面藏着凭据。
//
// ⚠️ **只有用户名没有口令 ⇒ 不算**（`bob@1.2.3.4:8080`、`http://bob@h`）
// ⇒ 用户名不是秘密（与 internal/util 的取舍一致）。
//
// ⚠️ **为什么用「最后一个 '@'」** —— 口令里可能带 '@'（没做 percent 编码）
// ⇒ 「第一个 '@' 之前的那一截」**不是**完整的口令 ⇒ 只抹它会漏掉后半截。
//
// ⚠️ **为什么整段抹（含用户名）** —— 这条路是 util 都认不出来时才走的
// ⇒ 宁可多抹，也不能漏凭据。
//
// ⚠️ **这一层工作在「凭据区域」上，不是「一个片段」上** ——
//
//	区域可能**跨片段**（区域 = 值起点 → 下一个敏感键值片段之前），
//	⇒ 在区域上找 `://` 与 `@` 会把区域里**后面**的散文一起吞掉
//	（`foo=http://h -x=a:b@c` ⇒ `http://h -x=a:b` 都被吞掉）。
//	⇒ **这是方向安全的取舍**：不这么做就会漏掉口令的后半截
//	（口令里带 '@' 时，「第一个 '@' 之前的那一截」不是完整的口令）
//	⇒ **宁可多抹一点散文，也不能漏凭据**。
//	⇒ 这条过度脱敏已登记为账本条目 **M716**（不阻塞本卡）。
func userinfoURLMasked(s string) (string, bool) {
	userinfo, at, ok := splitUserinfo(s)
	if !ok || !strings.Contains(userinfo, ":") {
		return s, false
	}
	i := strings.Index(s, "://")
	return s[:i+3] + redactedMarker + s[at:], true
}

// splitUserinfo 把 URL 形态的 userinfo 段抠出来。
//
// 返回（userinfo 段, '@' 在原文里的下标, 有没有 userinfo）。
//
// ⚠️ **userinfo 段到第一个 '/' '?' '#' 为止** —— URL 的 userinfo 到那里就结束
// ⇒ 后面的是 path / query / fragment，不是 userinfo。
//
// ⚠️ **取最后一个 '@'** —— 口令里可能带 '@'（没做 percent 编码）
// ⇒ 第一个 '@' 之前的那一截**不是**完整的 userinfo。
func splitUserinfo(s string) (string, int, bool) {
	i := strings.Index(s, "://")
	if i < 0 {
		return "", 0, false
	}
	rest := s[i+3:]
	seg := rest
	if j := strings.IndexAny(rest, "/?#"); j >= 0 {
		seg = rest[:j]
	}
	at := strings.LastIndex(seg, "@")
	if at < 0 {
		return "", 0, false
	}
	return seg[:at], i + 3 + at, true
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
// ⚠️ **拿到的这一截** ——
//
//	① **规则 B 命中时**：拿到的是「凭据区域」（可能**跨片段**）
//	   ⇒ 这一层会把区域里**后面**的散文一起吞掉
//	   （`foo=http://h -x=a:b@c` ⇒ `http://h -x=a:b` 都被吞掉）；
//	② **其它情形**：拿到的是**一个片段**的值 ⇒ 跨片段的散文保住（诊断价值）。
//
//	⇒ 跨片段吞内容是**方向安全**的取舍（不这么做就会漏口令的后半截），
//	已登记为账本条目 **M716**。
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
