# 代理池

## 为什么需要它

OpenAI 有**出口 IP 风控**:同一个出口 IP 上连续注册的账号会被批量回溯停用。

实测(2026-11-30 ~ 12-01,纯协议注册):同一个美国机房出口上注册的账号,
存活时间从 2 分钟到 6 小时不等,大部分在几分钟内就没了(抓包报告 §12.5)。

⇒ 每个新账号必须用一个**没用过的出口 IP**。换 IP 是唯一的续命手段。

所以这一层的职责就两件:

1. 从池子里取一条能用的代理;
2. 保证**一个账号一个出口 IP**,并且这个约束**跨进程**成立。

## 用法

### 配置文件:把不常变的那些开关写进文件

代理那几套配置(池文件、池 API、粘性网关、探活地址、状态文件)不常变,
每次敲一遍又长又容易错。所以支持一个配置文件:

```bash
regtest -config config/local.conf -register -mail-file outlook.txt -mail-index 7
```

格式是**一行一个开关**,和命令行一模一样:

```
# 注释
-proxy-file=proxies.txt
-proxy-token=${RESIN_PROXY_TOKEN}
```

规则:

- `#` 开头是注释,空行忽略;`--开关=值` 也认;
- 值里可以写 `${NAME}`,解析时换成环境变量的值 ——
  口令/token 用这个写法,文件里就不留明文凭据;
- **命令行里给的开关覆盖配置文件里的同名开关**(配置文件的参数排在前面);
- 想临时换用别的来源:命令行写 `-proxy-file=`(等号后面留空)
  把配置文件里的值清空,否则「一个来源一个池子」的互斥检查会拦下来;
- 模板在 [`config/`](../config/README.md) 目录里,复制一份填值即可
  (`config/local.conf` 已被 gitignore,不会被提交)。

### 先验收,再跑号

```bash
regtest -list-proxies -proxy-file proxies.txt
```

输出每条代理的出口 IP 与国家,不通的会标出来,已经跑过号的出口会标 `[已经跑过号]`。
**这一步不建任何账号** —— 换代理的时候先用它验收。

不过要注意:探活本身会发请求。默认的探活地址是 `https://chatgpt.com/cdn-cgi/trace`
(它顺带给国家代码),也就是**每条代理都会向 chatgpt.com 发一次请求**。
不想在 chatgpt.com 上留痕迹就换掉它:`-proxy-probe https://api.ipify.org?format=json`。

### 注册时用池子

```bash
regtest -register -email a@hotmail.com -mail-file outlook.txt \
        -password "$OPENAI_PASSWORD" -proxy-file proxies.txt
```

CLI 会自动挑一条探得通、且出口 IP 没用过的代理,把它打在 stderr 上:

```
notice: using proxy http://user:xxxxx@1.2.3.4:8080 exit_ip=1.2.3.4 US
```

### 代理池来自 API

```bash
regtest -register -email a@hotmail.com -mail-file outlook.txt \
        -proxy-api https://pool.example.com/api/v1/proxies \
        -proxy-api-token "$POOL_TOKEN" \
        -proxy-api-path data.list
```

## 代理池文件格式

每行一个代理。空行和**以 `# 开头的整行**会被跳过(行尾的 `#` 不当注释处理 ——
密码里可能有 `#`)。

支持的写法:

```
http://user:pass@1.2.3.4:8080
user:pass@1.2.3.4:8080
1.2.3.4:8080:user:pass        ← 代理商导出清单最常见的四段式
1.2.3.4:8080
socks5://1.2.3.4:1080
```

规则:

- 没有协议就补 `http://`;
- 端口必须显式给出;
- IPv6 必须用方括号(`[::1]:8080`)—— 裸 IPv6 里全是冒号,跟四段式判断会打架;
- 协议只认 `http` / `https` / `socks5` / `socks5h` / `socks4` / `socks4a`;
- 密码里的 `@` `:` `#` 等字符不用自己转义:四段式和 `@` 写法都会正确编码;
- 解析不了的行**不会让整个文件作废**,但会打印成 warning —— 池子明明写了 50 条却只取到 30 条,
  不报错就成灵异事件了。

整池共用一套账号密码时,不用改文件:

```bash
regtest -list-proxies -proxy-file proxies.txt -proxy-user u -proxy-pass p
```

命令行给的账号密码会**覆盖**文件里每行的凭据。

## 「拉列表」型代理池 API

`-proxy-api` 是**通用**的:它只按「HTTP 拉一个列表」的形状读,不绑定任何一家服务。
所以只要对方能按 HTTP 拉列表,用下面几个开关就能对上,**不用改代码**。

> ⚠️ 注意:Resin **不是**这一类(见下面的「粘性会话」一节)——
> 它是统一入口 + 身份决定出口,没有「列表」可拉。

| 开关 | 作用 | 默认 |
|---|---|---|
| `-proxy-api` | 拉列表的地址 | 无(必填) |
| `-proxy-api-token` | 鉴权 token,发 `Authorization: Bearer <token>` | 无 |
| `-proxy-api-header "K: V"` | 额外请求头,可以给多次 | 无 |
| `-proxy-api-format` | `json` 或 `text` | `json` |
| `-proxy-api-path` | JSON 里代理数组的点分路径 | 根就是数组 |
| `-proxy-api-fields` | 字段名 `host,port,user,pass` | `host,port,username,password` |
| `-proxy-api-template` | 拼 URL 的模板 | 按字段自动拼 |

### JSON 格式

服务端返回:

```json
{"code":0,"data":{"list":[{"host":"1.2.3.4","port":8080,"username":"u","password":"p"}]}}
```

对应:

```bash
-proxy-api-path data.list
```

如果字段名不一样(比如叫 `ip` / `u`):

```bash
-proxy-api-fields ip,port,u,p
```

如果对象里直接给的是整条代理 URL(`proxy` / `proxy_url` / `url` / `link` 字段),
不用配字段名,直接用 —— **即使配了 `-proxy-api-template` 也优先用它**
(服务端给的现成地址比模板可靠,模板只作为兜底)。

要指定协议(比如池子给的是 socks5):

```bash
-proxy-api-template 'socks5://{user}:{pass}@{host}:{port}'
```

字段名配错时不会静默变成「池子是空的」:每一条拼不出来都会有 warning
(`代理池 API 第 3 条: proxy: api entry has no host/port`),
一条都没拼出来时直接报错。

### 纯文本格式

服务端每行返回一条代理:

```bash
-proxy-api-format text
```

### 如果接口形状对不上

先拉一次原始响应看看:

```bash
curl -s -H "Authorization: Bearer $POOL_TOKEN" https://pool.example.com/api/v1/proxies | head -c 2000
```

然后照着调 `-proxy-api-path` / `-proxy-api-fields` / `-proxy-api-template`。
真的对不上(比如是 GraphQL、或者要分页翻很多页),就在 `internal/proxy/api.go` 里加一个
`Provider` 实现 —— 接口就三个方法(`Next` / `Len` / `Close`)。

对方压根不提供列表接口(比如 Resin 这种「身份决定出口」的网关),
就别用 `-proxy-api`,改用 `-proxy-sticky`(见下一节)。

## 出口 IP:探测与去重

`-proxy-check`(默认开)做两件事:

1. **探活**:用这条代理访问 IP 回显服务,探不通的直接跳过。
   默认回显地址是 `https://chatgpt.com/cdn-cgi/trace`(顺带给出国家代码),
   兜底 `https://api.ipify.org?format=json`。可以改:`-proxy-probe <url1>,<url2>`。
   探不通的代理留着只会让注册流程走到一半连不上,那时候账号已经建了一半。

2. **去重**:同一个出口 IP 只用一次。两条不同的代理如果共用同一个出口
   (同一台机器、同一个 NAT),算**同一个**出口。

用过的出口记在 `.proxy-used-ips.txt`(可用 `-proxy-state` 改路径)。
**跨进程**记是必须的:代理池文件是循环使用的,如果不记,
每跑一次 CLI 都从池子第一条开始 —— 所有账号都挤在同一个出口上。

那个文件里只有出口 IP,没有账号、没有密码、没有 token。

### 什么时候记

**账号建出来的那一刻就记**,不是等整个流程跑完。

两段式注册(`-register` + `-password`)第一段就把账号建好了,第二段(设密码)失败时
账号仍然是真的 —— 这时候这个出口已经被占用,必须记下来。
漏记一次,下一个号就可能落在同一个出口上(池子是循环用的,每次进程都从第一条开始),
正好踩中「同一出口连续注册的号被批量停用」。

所以判据是「拿到 token 了」,不是「流程成功结束」。

### 三个前提

- **要开着 `-proxy-check`**。关掉探活就拿不到出口 IP,也就没法记 ——
  这时 CLI 会打一条 warning 说「一号一出口」的跨进程保证不成立。
- **要串行跑**。记录是「启动时读、结束时写」,两个 CLI 同时跑会读到同样的空状态,
  都选中池子第一条 → 两个号落在同一个出口。
- **探活本身要通**。探活不通时代理会报错并带上真正的失败原因
  (「全部探不通」和「出口都跑过号了」是两回事,处置完全不同)。

只有**建号**(`-register`)才要求出口是没用过的。登录、巡检、refresh
只要代理能用就行 —— 巡检不该被「出口都用完了」卡死,登录也不该白消耗池子的出口。

## 几个必须知道的坑

- **代理地址写错会静默直连**。上游(tls-client)的 `SetProxy` 解析失败时会回退到直连
  并且返回 nil。所以这个项目在 `auth.NewClient` 里做了两道检查:
  先校验地址(`proxy.Normalize`),再核对真正生效的代理是不是它 —— 不一致就直接报错。
  看到 "proxy not applied" 就是这个。

- **代理账号密码不写进日志**。所有错误信息里的代理地址都过了脱敏
  (`http://user:xxxxx@1.2.3.4:8080`),错误里也不会回显原始那一行。

- **地区要挑**。香港出口用 ChatGPT 会被区域封锁(实测)。
  `-list-proxies` 会打出国家代码,注册前先扫一眼。

- **别拿一个 IP 连着建号**。`-list-proxies` 显示 `[已经跑过号]` 的出口就别用了;
  池子里的出口用完了就换池子,或者等代理服务方轮换出新 IP。

- **池子空了有两种情况,别搞混**。报错会分清:
  「池子里 N 条代理全部探不通」= 该修代理/换池子;
  「池子里 N 条代理的出口 IP 都跑过号了」= 该换出口(让代理商轮换,或者加池子)。

- **`-list-proxies` 只列池子,不动账号**。就算环境变量里放着 `OPENAI_REFRESH_TOKEN`,
  它也不会顺带去跑一次 refresh(那会让服务端轮换并作废旧的 refresh_token)。
  别的动作参数会被忽略,并打一条 notice。

- **`-mail-proxy` 不接受写错的地址**。写错(少了端口、协议不认识)会直接报错,
  不会悄悄直连 —— 用户显式给了它就是想统一出口。

## 粘性会话:Resin 这类网关

[Resin](https://github.com/Resinat/Resin) 不是「拉一个代理列表」的服务 ——
它是**统一入口 + 身份决定出口**的代理池网关:

- 入口:HTTP 正向代理 / SOCKS5 正向代理 / 反向代理(同一个端口,默认 2260);
- 身份写在**代理认证的用户名**里:`Platform.Account`;
- 口令是网关的 proxy token(`RESIN_PROXY_TOKEN`);
- **同一个身份一直落在同一个出口节点上**,换个身份就换节点
  (节点挂了会在**同样 IP** 的另一个节点上无缝切换);
- Platform 用来隔离节点池(比如只放美国节点,避开被区域封锁的出口)。

所以在本项目里,「一个账号一个出口 IP」就变成「**一个 OpenAI 账号一个身份**」。

### 用法

```bash
regtest -register -email a@hotmail.com -mail-file outlook.txt \
        -proxy-sticky http://127.0.0.1:2260 \
        -proxy-identity '{platform}.{account}' \
        -proxy-platform Default \
        -proxy-token "$RESIN_PROXY_TOKEN"
```

身份默认**按邮箱派生**(sha256 前 12 位,`acct-xxxxxxxxxxxx`):

- 同一个邮箱永远得到同一个身份 ⇒ **重试同一个账号会落回同一个出口**
  (账号就是在那个出口上建的,换出口反而可疑);
- 不同邮箱得到不同身份 ⇒ 不同账号不会挤在同一个出口上。

`-proxy-identity` 是身份模板,占位符:`{account}` `{platform}` `{email}`。
模板里写错名字(比如 `{acount}`)会直接报错 —— 拼错的身份会拿到一个
「谁也认不出」的出口,粘性名存实亡还不吭声。

### 验收

```bash
regtest -list-proxies -proxy-sticky http://127.0.0.1:2260 \
        -proxy-identity '{platform}.{account}' -proxy-platform Default \
        -proxy-token "$RESIN_PROXY_TOKEN"
```

输出网关、身份、探活得到的出口 IP,以及 `[已经跑过号]` 标记。

### 注意

- **只能用正向代理模式**。Resin 的反向代理(`http://host:2260/token/platform.account/protocol/target`)
  会终止 TLS —— 而我们要的是浏览器 TLS 指纹(uTLS),必须由客户端自己握手上游。
  所以用 `http://` 或 `socks5h://` 入口。
- 出口 IP 照旧记进 `.proxy-used-ips.txt`:万一两个身份被分到同一个出口节点,
  状态文件会把第二个拦下来。
- `-proxy-user` / `-proxy-pass` 在粘性模式下**被忽略**(身份与口令由
  `-proxy-identity` / `-proxy-account` / `-proxy-token` 决定),会打一条 notice。

## v6-proxy 那类「动态用户名 + 固定口令」

[v6-proxy](https://github.com/learnLi/v6-proxy) 在本机开一个 HTTP 代理端口,
从指定的 IPv6 段里取地址(默认 `--cidr` 给段,`--port 33300`)。
它默认是**每次随机**取一个 IPv6 —— 要做成粘性,得让**用户名决定 IPv6**:

```bash
regtest -register -email a@hotmail.com -mail-file outlook.txt \
        -proxy-sticky http://127.0.0.1:33300 \
        -proxy-account "$DYNAMIC_USER" \
        -proxy-token "$FIXED_TOKEN"
```

跟 Resin 是同一个模型(身份在用户名、口令固定),只是没有 Platform 这一层。
服务端要做的改动:按用户名把请求固定到同一个 IPv6(而不是每次随机),
这样「token + 动态 user/password ⇒ 一个固定 IPv6」才成立。

## 相关的命令行开关

| 开关 | 说明 |
|---|---|
| `-config` | 配置文件路径(一行一个开关;命令行覆盖配置文件) |
| `-proxy` | 单个代理(直连式用法) |
| `-proxy-file` | 代理池文件 |
| `-proxy-api` | 代理池 API 地址 |
| `-proxy-sticky` | 粘性会话网关地址(resin 这类):`http://host:port` 或 `socks5://host:port` |
| `-proxy-identity` | 粘性身份模板(占位符 `{account}` `{platform}` `{email}`;默认 `{account}`) |
| `-proxy-platform` | 粘性网关的 Platform(resin 用,如 `Default`) |
| `-proxy-account` | 粘性身份(留空则按邮箱派生,每个账号一个固定出口) |
| `-proxy-token` | 粘性网关的口令(代理密码) |
| `-proxy-user` / `-proxy-pass` | 给代理池里所有条目(或 `-proxy` 那一条)套的账号密码 |
| `-proxy-check` | 探活 + 出口去重(默认开) |
| `-proxy-probe` | 探活地址(逗号分隔) |
| `-proxy-state` | 出口使用记录文件(默认 `.proxy-used-ips.txt`) |
| `-list-proxies` | 只打印池子与出口 IP,不跑账号 |
| `-mail-proxy` | 取验证码用的代理(**默认直连**) |

`-mail-proxy` 默认直连是有意的:取码走第三方邮件服务,它的出口跟 OpenAI 的风控无关;
而代理一挂就取不到码,账号也就废了。要统一出口时再显式打开。
