# 代理源接入手册

从「拿到一个代理源」到「能跑号」的操作手册。
代理机制本身(探活、去重、记账)在 [`proxy-pool.md`](proxy-pool.md),
这里只讲**动手**的部分。

> 当前状态:代理源还没到手(Resin 没找到、IPv6 段也没有)。
> 这一页就是**为那时候准备的**:模板已经写好,填值就能用。

---

## 第 0 步:先想清楚要哪种形态

| 形态 | 长相 | 什么时候选它 | 开关 |
|---|---|---|---|
| 代理池文件 | 一堆 `ip:port[:user:pass]` | 手里有一批固定代理(机场、代理商导出) | `-proxy-file` |
| 代理池 API | HTTP 拉一个列表 | 服务商会轮换代理、想每次拉最新的 | `-proxy-api` |
| 粘性网关 | 一个入口,**身份决定出口** | 想要「一个账号固定一个出口」且货源是订阅型 | `-proxy-sticky` |
| IPv6 段代理 | 本机端口,后端是 IPv6 段 | 有 IPv6 段(TunnelBroker 之类) | `-proxy-sticky`(指向本机端口) |

**三选一,别混着给**(混了 CLI 直接报错)。

---

## 第 1 步:装配置

```bash
cp config/regtest.example.conf config/local.conf
$EDITOR config/local.conf
```

按你实际用的那一种取消注释。口令/token 一律写 `${ENV_VAR}`,
由环境变量提供 —— 文件里不留明文凭据。

命令行里给的开关**覆盖**配置文件里的同名开关。
想临时换用别的来源(比如配置里写的是池文件,这次只想用单条代理),
命令行写 `-proxy-file=`(等号后面留空)把配置里的值清空。

---

## 第 2 步:验收(**不要跳过**)

```bash
go run ./cmd/regtest -config config/local.conf -list-proxies
```

看三件事:

| 输出 | 意思 |
|---|---|
| `代理池: N 条` / `粘性网关: …` | 源读到了 |
| `出口: 1.2.3.4 US` | 出口 IP 与国家 —— **香港(KH/HK)、新加坡(SG)之类的出口要避开**,实测会被 ChatGPT 区域封锁 |
| `[已经跑过号]` | 这个出口已经建过号了,别用 |

不通的代理会显示 `出口: 探测失败(...)` —— 那是源里的坏节点,
换代理或等代理商轮换。

> 探活默认打的是 `https://chatgpt.com/cdn-cgi/trace`(它顺带给国家代码)。
> 不想在 chatgpt.com 上留痕迹就在配置里换成 ipify:
> `-proxy-probe=https://api.ipify.org?format=json`

---

## 第 3 步:跑号

```bash
# 一次性注册(不带密码,一段流程)
go run ./cmd/regtest -config config/local.conf -register -mail-file outlook.txt -mail-index 7

# 带密码:两段流程,各发一次邮箱验证码,验证码会自动去邮箱取
go run ./cmd/regtest -config config/local.conf -register -mail-file outlook.txt -mail-index 7 \
        -password "$OPENAI_PASSWORD"
```

**号池约定:只用 index ≥ 7 的邮箱**(`-mail-index` 默认就是 7)。

两段流程要两个验证码码时,手动注入:

```bash
-code 123456,654321     # 按轮次消费
```

---

## 第 4 步:巡检(账号还活着没有)

```bash
go run ./cmd/regtest -config config/local.conf -refresh-token "$RT" -watch 30
```

**不要反复登录同一个账号** —— 第二次登录会让服务端的旧 token 失效。
要看存活状态就用这个 refresh 探针:它只换 token,不碰登录流程。

---

## 排错

| 症状 | 原因 | 处理 |
|---|---|---|
| `proxy: 代理池文件 … 里没有可用的代理` | 文件是空的,或每行都解析不了 | 看上面的 warning(带行号);对照 `config/proxies.example.txt` 的写法 |
| `代理池: 0 条` 但服务端明明有数据 | API 的字段名/路径配错了 | 看 `warning: 代理池 API 第 N 条: …`;调 `-proxy-api-path` / `-proxy-api-fields` |
| `池子里 N 条代理全部探不通` | 代理本身挂了(不是出口用完) | 换源;别去折腾出口记录 |
| `池子里 N 条代理的出口 IP 都跑过号了` | 出口用完了 | 让代理商轮换新 IP,或加池子 |
| `proxy not applied` | 代理地址写错,客户端回退直连了 | 改地址(必须有端口);这个错误是**故意的**:直连会毁掉一号一出口的前提 |
| 代理回 407 | 凭据不对/没带上 | 带认证的代理要用 `-proxy-user/-proxy-pass`(或池文件里写 `user:pass@host:port`) |
| 取不到验证码 | 取码走的是第三方邮件服务,默认直连 | 默认直连是有意的;代理挂了取不到码,账号就废了。确认 `-mail-proxy` 没配错 |
| 账号建好但第二段(设密码)失败 | —— | **号没废**:CLI 会把已拿到的 token 打到 stderr,把它存下来,之后用 `-refresh-token` 接着用 |

---

## 纪律清单

- **一号一出口**。同出口连着注册的号会被批量回溯停用(实测存活 2 分钟 ~ 6 小时)。
- **出口用完就换**,别把「注册失败」重试在同一个出口上。
- **地区要挑**:香港出口用 ChatGPT 会被区域封锁(实测)。
- **别拿真实账号去试代理**:先 `-list-proxies`。
- **别反复登录同一账号**:用 refresh 探针看存活。
- **账号建好就是建好了**:第二段失败也要把 token 留住。

---

## 还没货源的时候,先把能做的做了

- [x] 代理池文件 / API / 粘性网关三种形态都实现了(`internal/proxy`)
- [x] 出口 IP 探活 + 跨进程去重(`.proxy-used-ips.txt`)
- [x] 配置文件入口与模板(`config/`)
- [x] 文档(本页 + [`proxy-pool.md`](proxy-pool.md))
- [ ] 拿到 Resin 部署 → 填 `config/resin/.env` → 起容器 → 建 Platform(只留美国节点)→ `-proxy-sticky`
- [ ] 拿到 IPv6 段 → 改 v6-proxy 让用户名固定 IPv6(见 `config/v6-proxy/README.md`)→ `-proxy-sticky`
- [ ] 拿到住宅代理的账号密码 → 填 `config/local.conf` 的 `-proxy-user/-proxy-pass`
