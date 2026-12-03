# 网关运维手册

`cmd/gateway` 是本仓的对外网关:对外暴露一个 OpenAI 兼容的生图端点,
对内从账号池取号、续期、巡检额度。

这份手册的目标:**照着它就能把网关跑起来** —— 写配置、建令牌、导账号、
调限流与白名单、读懂报错。

> 全文的命令与开关名都取自 `cmd/gateway/main.go` 的 `registerFlags` 与子命令表
> (唯一事实源)。照着敲不会遇到 `flag provided but not defined`。
>
> 全文只用占位符(`alice@example.invalid` / `placeholder-access-token`),
> **不要**把真实邮箱 / 真实 token / 真实代理口令写进来。

---

## 目录

| 节 | 内容 |
|---|---|
| [§1 快速上手](#1-快速上手) | 五分钟把网关跑起来 |
| [§2 配置文件怎么写](#2-配置文件怎么写) | 格式、`${NAME}` 展开、哪些开关适合放文件 |
| [§3 对外访问令牌](#3-对外访问令牌token) | `token create` / `list` / `revoke`,明文只出现一次 |
| [§4 账号导入文件格式(JSONL)](#4-账号导入文件格式jsonl) | **每行一个账号**,字段表 + 硬提醒 |
| [§5 起网关(serve)](#5-起网关serve) | 监听、鉴权、日志、冒烟测试 |
| [§6 限流与白名单](#6-限流与白名单) | `-rate` / `-burst` / `-global-*` / `-whitelist*` 的实际含义 |
| [§7 后台 worker 与 `-worker-drain` 不变量](#7-后台-worker-与--worker-drain-不变量) | 续期 / 额度 / 到期,以及**调小 drain 会吃号** |
| [§8 用量查询(usage)](#8-用量查询usage) | 三条口径:只认 `-apikey`、四行输出、退出码 |
| [§9 停机是怎么发生的](#9-停机是怎么发生的) | 信号、drain、端口被占时为什么半天不退出 |
| [§10 故障排查](#10-故障排查) | 报错文案 → 处置动作 |
| [附录 A 开关对照表](#附录-a开关对照表) | `registerFlags` 里全部 31 个开关 |
| [附录 B 子命令对照表](#附录-b子命令对照表) | 4 个子命令 + 3 个二级动作 |

---

## 1 快速上手

### 1.1 命令的形态

```
gateway [-config path] <子命令> [开关]
```

(这是常用写法;`-config` 写在子命令后面也一样 —— 见下面的两条。)

- **`-config` 放哪都行** —— 子命令前面、后面都可以:
  `gateway -config local.conf serve` 与 `gateway serve -config local.conf` 等价。
  它由 `internal/cliconf` 单独摘出来(遍历整条 argv 找 `-config`),摘出来之后
  才知道文件里的参数排在哪。
- ⚠️ **但除 `-config` 以外的开关必须写在子命令之后。**
  `parseCommand` 把第一个参数当**子命令名** ⇒ 开关写在前面会被当成子命令:

  ```bash
  gateway -addr=1.2.3.4 serve
  # error: 未知子命令 "-addr=1.2.3.4"(可用:serve / token / import / usage)   ← 退出码 1
  ```

  正确写法:`gateway serve -addr=1.2.3.4`。
- **所有子命令共用同一张开关表** —— 配置文件也是一份。
  跑 `usage` 时配置里那些 `serve` 的开关不生效(那不是错误)。
- 子命令:`serve` / `token` / `import` / `usage`;
  `token` 还要再给一个动作:`create` / `list` / `revoke`。

### 1.2 五步跑起来

```bash
# ① 构建
go build -o bin/gateway ./cmd/gateway

# ② 写配置(从模板复制;填好的文件不要提交)
cp config/gateway.example.conf config/local.conf
$EDITOR config/local.conf

# ③ 建一个对外访问令牌 —— 明文只出现这一次,立刻留档
bin/gateway -config config/local.conf token create -name ops > ops.token
cat ops.token          # id: tok_xxx / secret: ... / created_at: ...

# ④ 导一批账号(文件格式见 §4;导完把文件删掉)
bin/gateway -config config/local.conf import -file accounts.jsonl

# ⑤ 起网关
bin/gateway -config config/local.conf serve
```

起来之后日志里会有一行:

```
网关已启动: 127.0.0.1:8080
```

冒烟测试(端点固定是 `POST /v1/images/generations`):

```bash
curl -sS -X POST http://127.0.0.1:8080/v1/images/generations \
  -H "Authorization: Bearer $(sed -n 's/^secret: //p' ops.token)" \
  -H "Content-Type: application/json" \
  -d '{"model":"gpt-image-2","prompt":"a red cube","n":1}'
```

> ⚠️ 默认 `-addr=127.0.0.1:8080` **只听回环**。对外监听要显式写
> `-addr=0.0.0.0:8080`,并且确认前面有白名单或限流兜着。

### 1.3 进程退出码

| 退出码 | 含义 | 例子 |
|---|---|---|
| `0` | 成功 | `token create` / `token list` / `import` / `usage` 查到数据 |
| `1` | 运行期错误 | 库打不开、令牌不存在、查不到用量;**以及 flag 包自己报的错**(未知开关、未知子命令) |
| `2` | 解析期用法错 | 没给子命令、`token` 没给动作、`serve -h` |

> ⚠️ **「未知开关」是 `1`,不是 `2`。** flag 包自己把用法也打一遍(stderr),
> 然后进程以 `1` 退出。真正走 `2` 的是「用法不对」那几条:
> `error: 用法不对:要给子命令 serve / token / import / usage`、
> `error: 用法不对:token 子命令要给动作 create / list / revoke`、
> 以及 `-h`(`flag.ErrHelp`)。

---

## 2 配置文件怎么写

模板:[`config/gateway.example.conf`](../config/gateway.example.conf)(连同
[`config/README.md`](../config/README.md) 一起看)。

### 2.1 格式

**一行一个开关**,与命令行用**同一个开关名**:

```
# 注释
-addr=0.0.0.0:8080
--require-token=true          # --开关=值 也认
-proxy-token=${RESIN_PROXY_TOKEN}
```

规则(由 `internal/cliconf` 定的,全仓只有这一份):

- `#` 开头是注释,空行忽略;
- **只认 `-开关=值`** —— 写成 `-开关 值`(空格分隔)会被当成一整个开关名,
  报出来的错完全不指向真正原因;
- 值里可以写 `${NAME}`,解析时换成环境变量的值;
- **命令行里给的开关覆盖配置文件里的同名开关**(文件参数排在前面);
- 任何一行不是开关 ⇒ 启动就报错:`配置文件 X 第 N 行不是开关(要以 - 开头): "..."`。

### 2.2 `${NAME}` 展开:口令/token 只能走这一条路

值里写 `${NAME}`,解析时从**环境变量**取值。环境变量没设 ⇒ 启动就报错:

```
error: 配置文件 config/local.conf 第 12 行: 引用了没设置的环境变量: RESIN_PROXY_TOKEN
```

⚠️ **不要把手令 / token 写在命令行上。** 命令行参数对同机的任何进程可见
(`ps` 一眼就看见),配置文件里的 `${NAME}` 展开发生在进程内部,不经过 argv。

```bash
# ✅ 推荐:口令在环境变量里,文件里只有名字
export RESIN_PROXY_TOKEN='...'
# config/local.conf:  -proxy-token=${RESIN_PROXY_TOKEN}

# ❌ 不要这样:ps 看得见
bin/gateway import -file accounts.jsonl -proxy-token=明文口令
```

> `${NAME}` 只认 `[A-Za-z_][A-Za-z0-9_]*` 这种名字;
> **没有** `$(...)`、没有 `~`、没有别的 shell 展开。

### 2.3 哪些开关适合放配置文件

| 适合放文件 | 理由 |
|---|---|
| `-addr` `-require-token` `-whitelist` `-whitelist-by` | 不常变,且是「安全边界」,写在一处不容易漏 |
| `-rate` `-burst` `-global-rate` `-global-burst` | 限流参数常调,但命令行每次敲容易漏 |
| `-concurrency` `-max-attempts` `-forbidden-threshold` `-suspect-window` | 账号池策略 |
| `-refresh-*` `-quota-*` `-expiry-*` `-worker-timeout` `-worker-drain` | 后台 worker 的节奏(§7) |
| `-accounts-db` `-tokens-db` `-usage-db` | 库路径,定了就不改 |
| `-proxy-sticky` `-proxy-identity` `-proxy-platform` `-proxy-token` | 代理来源;`-proxy-token` **必须**用 `${NAME}` |
| `-apikey` | `usage` 用;**必须**用 `${NAME}`(§8) |

| 不适合放文件 | 理由 |
|---|---|
| `-name` `-id` `-file` | 每次动作不同,写进文件会一直生效 |
| `-apikey` 的明文 | 只写 `${NAME}` 展开,**绝不**写明文 |

⚠️ 填好的 `config/local.conf` **不要提交**(里面有口令);仓库里只提交
`*.example` 模板。

---

## 3 对外访问令牌(token)

对外访问令牌是**调用方**拿在手里的那把钥匙:请求头里给
`Authorization: Bearer <secret>`。它和「账号池里的号」是两回事 ——
号是网关自己的,令牌是发给调用方的。

三个动作,都在 `token` 子命令下:

```bash
gateway [-config path] token create -name <名字>
gateway [-config path] token list
gateway [-config path] token revoke -id <令牌 id>
```

### 3.1 `token create`:明文只出现一次

```bash
gateway -config config/local.conf token create -name ops > ops.token
```

输出(stdout,三行):

```
id: tok_0123456789abcdef
secret: <明文 secret>
created_at: 2026-12-03T10:00:00Z
```

⚠️⚠️ **明文 secret 只在这一刻、只在 stdout 上出现一次。**
之后库里只剩哈希 —— **没有第二次找回**。
所以:

1. **建完立刻重定向留档**(`> ops.token`),这是唯一的补救手段;
2. 留档文件按凭据对待(权限 600、别提交、别贴群里);
3. 忘了留档 ⇒ 只能 `token revoke` 掉旧的,重新建一个。

`-name` 只是个**人类可读的标签**(如 `ops` / `billing`),不参与鉴权。
白名单里写的是**令牌 id**(`tok_xxx`),不是 secret(见 §6.3)。

### 3.2 `token list`

```
tok_0123456789abcdef	ops	2026-12-03T10:00:00Z	有效
tok_89abcdef01234567	old	2026-11-01T08:00:00Z	已吊销 2026-11-20T09:30:00Z
```

四列:**id / 名字 / 创建时刻 / 状态**。输出里**没有** secret、也没有哈希。

### 3.3 `token revoke`

```bash
gateway -config config/local.conf token revoke -id tok_0123456789abcdef
# 已吊销: tok_0123456789abcdef
```

- **吊销是即时的** —— 之后用这个令牌来请求,网关一律回 401(§10)。
- 吊销一个不存在的 id ⇒ `error: 令牌不存在`,退出码 `1`。
- 忘了 `-id` ⇒ `error: token revoke 需要 -id`,退出码 `1`。
- 吊销**不影响**用量历史 —— `usage` 走的是按哈希查,
  已吊销的令牌照样查得到历史用量(§8)。

---

## 4 账号导入文件格式(JSONL)

> **这一节是本手册存在的头号理由。** 导入文件里有哪些字段、怎么写,
> 仓库里**只有这一处**说明。

### 4.1 文件形态

- **一行一条 JSON**(JSONL / NDJSON)—— 不是 JSON 数组;
- **空行跳过**(不算一条记录);
- **首行允许带 UTF-8 BOM** —— Windows 侧工具导出的 JSONL 经常带,
  网关会把首行的 BOM 去掉;
- 单行**严格小于 1 MB**(超了报「读取导入文件失败(第 N 行)」);
- 解析失败时**错误里只有行号,没有原始行内容**(行里可能有 token)。

### 4.2 字段表

字段名就是 `internal/pool` 的 `ImportRecord` 的 JSON 标签:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `email` | string | ✅ | 账号邮箱。留空 ⇒ `第 N 条记录缺少邮箱` |
| `access_token` | string | 否 | 上游 access token。留空允许(后面由续期流程补) |
| `refresh_token` | string | 否 | 上游 refresh token。**留空 ⇒ 这个号续不了期,续期时会判死** |
| `device_id` | string | 否 | **注册时用过**的设备 id。留空 ⇒ 导入时新生成一个(自动生成) |
| `fingerprint_id` | number | 否 | 指纹模板 id。`0` / 省略 ⇒ 按**批次内序号轮询**分配;写了必须是模板库里存在的 id,否则 `第 N 条记录的指纹模板 X 不存在` |
| `proxy_url` | string | 否 | 手工指定的代理地址。留空 ⇒ 向代理分配器要一个(见下) |
| `proxy_identity` | string | 否 | 手工指定的粘性身份(同号 ⇒ 同出口)。留空 ⇒ 同上 |

未知字段一律忽略(不报错),但**别依赖这一点** —— 写错了名字不会被提醒。

### 4.3 样例(占位符)

一行一个账号:

```jsonl
{"email":"alice@example.invalid","access_token":"placeholder-access-token","refresh_token":"placeholder-refresh-token","device_id":"placeholder-device-id","fingerprint_id":0,"proxy_url":"","proxy_identity":""}
{"email":"bob@example.invalid","access_token":"placeholder-access-token","refresh_token":"placeholder-refresh-token","device_id":"placeholder-device-id","fingerprint_id":0,"proxy_url":"","proxy_identity":""}
```

字段全空的写法(不指定设备 id、不指定指纹、不指定代理):

```jsonl
{"email":"alice@example.invalid","access_token":"placeholder-access-token","refresh_token":"placeholder-refresh-token"}
```

### 4.4 代理绑定:两条路,二选一

| 做法 | 效果 |
|---|---|
| 记录里写 `proxy_url`(+ 可选 `proxy_identity`) | 手工指定这条账号走哪个代理 |
| 记录里**不写** `proxy_url`,但给命令 `-proxy-sticky` | 网关按**邮箱**派生一个粘性身份 ⇒ 同一个邮箱永远同一个出口 |

两条路都走不通(既没写 `proxy_url`,又没给 `-proxy-sticky`)⇒
导入直接失败:`第 N 条记录没有代理绑定`。

`-proxy-sticky` 的配套开关见 §6.4。

### 4.5 导入是**整批一个事务**

**任一条失败 ⇒ 整批回滚,不留半批状态。** 所以报错里给的是行号,
修好那一条重新导整批即可。

常见导入错误:

| 报错 | 原因 |
|---|---|
| `error: 第 3 行不是合法的 JSON` | 第 3 行不是一行一个 JSON(常见原因:整份文件写成了 JSON 数组) |
| `error: 第 2 条记录缺少邮箱` | `email` 为空/只有空白 |
| `error: 第 2 条记录没有代理绑定` | 没写 `proxy_url`,也没给 `-proxy-sticky` |
| `error: 第 2 条记录的指纹模板 99 不存在` | `fingerprint_id` 写了模板库里没有的 id |
| `error: 第 4 条与第 2 条的设备 id 相同` | 批内 `device_id` 撞了(唯一性预检) |
| `error: 导入文件里没有记录` | 文件是空的 / 全是空行 |
| `error: 打开导入文件: ...` | 路径不对 |

成功时 stdout 打印一行:

```
已导入账号数: 12
```

### 4.6 ⚠️ 导入文件是**凭据文件**

里面有 `access_token` / `refresh_token`。

- **导入完把文件删掉**(`rm accounts.jsonl`),或者至少挪到只有属主可读的目录;
- **不要提交进 git**(`.jsonl` 里带 token);
- 手册里只有占位符 —— 真实凭据**只走环境变量 / 命令行参数**。

```bash
# 导完就删
bin/gateway -config config/local.conf import -file accounts.jsonl && rm -f accounts.jsonl
```

---

## 5 起网关(serve)

```bash
gateway [-config path] serve [开关]
```

### 5.1 它做了什么(按顺序)

1. 打开三个库:账号库(`-accounts-db`)、令牌库(`-tokens-db`)、用量库(`-usage-db`);
2. 装调度器(候选源按 `-concurrency` 有界加载)、令牌鉴权器(`-require-token`),
   限流器(`-rate` / `-global-rate` 给了才装),白名单(`-whitelist` 给了才装);
3. **起三个后台 worker**(§7)—— 起不来整个进程起不来(fail-fast);
4. `net.Listen` 监听 `-addr`;
5. 打印 `网关已启动: <地址>` 到 stderr;
6. 收到 SIGINT/SIGTERM ⇒ 优雅关(见 §9)。

⚠️ **worker 的第一轮是立刻跑的**,而且 worker 起在 `net.Listen` **之前**
⇒ 所以 `网关已启动` 那一行之前会先打三行巡检日志(`续期巡检` / `额度巡检` /
`到期扫描`)。这是正常的。

同样地,**端口被占时那三行巡检日志照样会出现**,然后才报监听失败 ——
别把巡检日志当成「网关已经起来了」的证据,要看 `网关已启动:` 那一行。

### 5.2 几个要点

- **默认只听回环**(`127.0.0.1:8080`)。对外监听要显式 `-addr=0.0.0.0:8080`。
- **`-require-token` 默认 `true`**(fail-closed)。
  写成 `-require-token=false` 关掉 = 网关对所有能连上的人开放 ——
  除非你另有白名单与限流兜底,否则别关。
- 三个库的默认路径(`accounts.db` / `tokens.db` / `usage.db`)是**相对路径**
  ⇒ `serve`、`token`、`import`、`usage` 要在**同一个工作目录**跑,
  否则 `usage` 会查到一个空库、报「查不到这个令牌」。
- 请求体上限 1 MiB;读请求头超时 10 秒。

### 5.3 日志长什么样

日志走 stderr,前缀 `gateway `,时间戳是 UTC:

```
gateway 2026/12/03 10:00:01 续期巡检: 候选 3 续回 2 判死 1 跳过 0 失败 0
gateway 2026/12/03 10:00:02 额度巡检: 查了 10 跳过 2 失败 0
gateway 2026/12/03 10:00:03 到期扫描: 候选 1 恢复 1 跳过 0 失败 0
gateway 2026/12/03 10:05:11 生图失败: id=12 unauthorized/401
```

- 巡检日志**只记计数**,失败明细里只有账号 id 和短分类,
  **绝不出现**邮箱 / token / 代理口令;
- `判死 N` 是要看的数字 —— 它表示有号**不可逆地**退池了(§7.3)。

---

## 6 限流与白名单

### 6.1 两层限流

限流是**令牌桶**,**1 个令牌 = 1 张图**。
`n=3` 的请求要扣 3 个令牌。

| 开关 | 默认 | 实际含义 | 取值口径 |
|---|---|---|---|
| `-rate` | `0` | **每个调用方**每秒几个令牌 | `0` = 不限流(限流器整体没装时);见下方「只装一个限流器」。调用方 = 令牌 id(开了鉴权时);没开鉴权时退化成来源 IP |
| `-burst` | `0` | **每个调用方**的桶容量(允许的突发张数) | `0` = 用默认值 **10**。⚠️ **必须 ≥ 10**(`MaxImages`),否则网关**启动就报错** |
| `-global-rate` | `0` | **全网关**每秒几个令牌 | `0` = 不限流(同上) |
| `-global-burst` | `0` | **全网关**的桶容量 | `0` = 用默认值 **50**。⚠️ **必须 ≥ 10** |

⚠️⚠️ **桶容量不能小于 10。** 网关一次请求最多出 10 张图(`n` 的上限),
桶比 10 小 ⇒ `n=10` 的请求永远进不来。启动时会直接失败:

```
error: 限流: 每桶容量 4 < MaxImages(10) => n=10 的请求永远进不来
```

> ⚠️ `config/gateway.example.conf` 里那行注释掉的 `-burst=4` **别直接取消注释** ——
> 它会启动失败。要限流就写 `-burst=10`(或更大)。

其它两条口径:

- **两层都要放行才放行**(per-key AND global);**被拒时不扣任何令牌**;
- 拒了会带 `Retry-After` 头(秒),上限 3600 秒;
- **只装一个限流器**: `-rate` 与 `-global-rate` **都为 0** ⇒ 完全不限流;
  给了任一个 ⇒ 限流器就装上了,没给的那一层用默认值
  (per-key 速率 1/s、全局速率 5/s)。

### 6.2 白名单:两种判定主体

| 开关 | 默认 | 说明 |
|---|---|---|
| `-whitelist` | `""` | 名单条目,**逗号分隔**。留空 = 不启用白名单 |
| `-whitelist-by` | `auto` | 判定主体:`auto` / `ip` / `token` |

- `auto`(默认):**开了令牌鉴权就按令牌 id 判,没开就按来源 IP 判**;
- `ip`:名单里写 IP 或网段,例如 `203.0.113.0/24`、`198.51.100.7`;
- `token`:名单里写**令牌 id**(`tok_xxx`,**不是 secret**),
  且**必须**同时满足 `-require-token=true`,否则启动就报错:
  `error: -whitelist-by=token 需要 -require-token=true`。

⚠️ 名单里三种形态互斥(网段 / 精确 IP / 精确身份),一条只能是一种。
**任一条非法 ⇒ 整份名单不生效**(旧名单保留),启动报
`白名单第 N 条不是合法网段`。

⚠️ **`-whitelist` 留空 ⇒ 根本不装白名单 ⇒ 放行一切,而且**不会**有任何告警。**
白名单对象只在名单非空时才装得上,所以「配了 `-whitelist=`(留空)」= 没有这道门。

> 告警那行 `⚠️ 白名单为空 ⇒ 白名单不生效(放行一切);请确认名单是否已下发`
> 只在「名单被**热更新**成空」时才会出现(当前 CLI 没有热更新入口,
> 所以命令行起的网关**看不到**这行告警)。看到它 ⇒ 那道门是开着的。

### 6.3 白名单按令牌判时,名单里写 id

```bash
# 名单里是令牌 id,不是 secret
-whitelist=tok_0123456789abcdef,tok_89abcdef01234567
```

`token create` 的输出里 `id:` 那行就是往名单里填的东西。

### 6.4 代理(粘性会话网关)

`import` 子命令用的四个开关:

| 开关 | 默认 | 说明 |
|---|---|---|
| `-proxy-sticky` | `""` | 粘性会话网关地址:`http://host:port` 或 `socks5://host:port` |
| `-proxy-identity` | `""` | 身份模板,占位符 `{account}` / `{platform}` / `{email}`;**默认 `{account}`** |
| `-proxy-platform` | `""` | 粘性网关的 Platform(resin 这类) |
| `-proxy-token` | `""` | 粘性网关的口令(代理密码)—— ⚠️ **必须走 `${NAME}`** |

- 给了 `-proxy-sticky` ⇒ 记录里没写 `proxy_url` 的账号会**按邮箱派生一个身份**,
  同一个邮箱 ⇒ 同一个出口;
- `-proxy-identity` 的模板里写 `{platform}` 时,`-proxy-platform` 才有意义;
  模板里写了没被替换的占位符 ⇒ 构造时报错。

---

## 7 后台 worker 与 `-worker-drain` 不变量

`serve` 起来时**同时**起三个后台 worker(账号池自己在维护,
不需要你手动触发):

| worker | 干什么 | 周期 | 一轮批量 |
|---|---|---|---|
| 续期巡检 | 把 `need_refresh` 的号用 `refresh_token` 续回池子 | `-refresh-interval`(默认 `1m`) | `-refresh-batch`(默认 `20`) |
| 额度巡检 | 查各号的生图额度,更新「额度用尽」状态 | `-quota-interval`(默认 `30m`) | 全池;账号之间间隔 `-quota-delay`(默认 `1s`) |
| 到期扫描 | 把到期的号(冷却 / 额度 / 嫌疑到期)放回池子 | `-expiry-interval`(默认 `1m`) | `-expiry-batch`(默认 `100`) |

其它两个开关:

| 开关 | 默认 | 说明 |
|---|---|---|
| `-worker-timeout` | `10m` | **一轮**巡检的最长时长 |
| `-worker-drain` | `30s` | 停机时最多等 worker 收尾多久 —— ⚠️ **见 §7.2** |

三条口径:

- **第一轮立刻跑**,不等一个周期(上次进程崩掉留下的 `need_refresh` 号,起来就续);
- `-quota-interval` **同时是**「同一个账号两次巡检的最小间隔」
  (靠上次巡检成功时刻判断,不靠自觉);
- 一轮巡检的上限是 `-worker-timeout`。**账号多的时候要调大它** ——
  额度那一轮要跑「账号数 × `-quota-delay`」那么久,超时了排在后面的号一直轮不到。

### 7.1 账号的状态机(看懂日志与报错的基础)

| 上游结果 | 账号状态 | 恢复方式 |
|---|---|---|
| 成功 | `fresh` | — |
| **401** | `need_refresh` | 后台续期 worker 续回池子 |
| **429** | `cooldown`(默认 60 秒;上游给了 `Retry-After` 就用它) | 到期扫描放回 |
| **403** | 次数 +1:没到阈值 ⇒ `suspect`(`-suspect-window`,默认 30m);**到阈值 ⇒ `banned`(封号)** | 嫌疑到期回池;**封号没有自动回池这条路** |
| **额度用尽** | `quota_exhausted`(恢复时刻 = 上游给的 `reset_at`;取不到 ⇒ 6 小时) | 到期扫描放回 |
| 内容策略拒绝 | `fresh`(号**无罪**) | — |
| 5xx / 网络错 | `fresh`(号**无罪**,只是换号重试) | — |

`-forbidden-threshold` 默认 `3` ⇒ **前两次 403 只进嫌疑窗口,第三次封号**。
写 `0` = **只累计不封号**(这时嫌疑窗口到了就回池,次数仍保留)。

### 7.2 ⚠️⚠️ `-worker-drain` 的不变量

> **`-worker-drain` 必须 ≥ 一轮续期的最长时间。**

**为什么**(这是不可逆的损失):

1. 续期是**轮换操作** —— 上游一发新的 `refresh_token`,旧的那个**立刻失效**;
2. 停机时,worker 正在飞的那一轮**跑在 `context.WithoutCancel` 上**
   ⇒ cancel **打断不了**它;
3. drain 等不到它 ⇒ 那一轮被**截断** ⇒
   **上游已经轮换的 `refresh_token` 落不了库** ⇒
   库里那份已作废 ⇒ 下一轮续期必然 `invalid_grant` ⇒
   **号被判死(`dead`)⇒ 要人工重新导入,不可逆**。

**默认配置就有这个风险**:默认 `drain = 30s` **小于**默认 `timeout = 10m`
⇒ 停机时完全可能截断在飞的那一轮。

**可操作的建议值**:

```
一轮续期的最长时间 = -refresh-batch 个号 × 单号续期耗时
```

- 最小可用值:`-refresh-batch` × 单号续期耗时,再乘 1.5 做余量。
  例:`-refresh-batch=20`、单号续期约 2 秒 ⇒ 40 秒 ⇒ **至少给 `-worker-drain=1m`**;
- **保守值(推荐)**:让 drain **≥ `-worker-timeout`**,这样在飞的**任何**一轮
  都能跑完。默认 timeout 是 10 分钟 ⇒ 建议:

```bash
-worker-timeout=10m
-worker-drain=15m      # ≥ worker-timeout,留 5 分钟余量
```

- ⚠️ **调小它会吃号。** 宁可停机多等几分钟,也不要为了「重启快」把 drain 调到
  续期轮次之下。drain 超时后进程会打这一行日志:

```
后台 worker 没在 30s 内收尾,继续关库(在飞的那一轮可能被截断)
```

看到这行 ⇒ **有号的 token 可能已经轮换过而没落库** ⇒ 下一轮续期会出现 `invalid_grant`、
号被判死 ⇒ 人工重新导入。

### 7.3 续期失败的后果

| 失败原因 | 账号下场 |
|---|---|
| `refresh_token` 被上游作废(`invalid_grant`) | **判死**(`dead`)⇒ 人工重新导入 |
| 压根没带 `refresh_token` | **判死**(`dead`,`no_refresh_token`)⇒ 人工重新导入 |
| 网络错 / 5xx / 解析错 | **状态不变**,下一轮再来(不会误杀好号) |

日志里看 `续期巡检: 候选 N 续回 M 判死 K` 的 **K** —— 它非 0 就有号退池了。

---

## 8 用量查询(usage)

```bash
gateway [-config path] usage -apikey <明文 apikey>
```

### 8.1 三条口径(必须知道,不然会查错)

**① 只认 `-apikey`(明文),没有 `-id`。**

查询键只有**明文 apikey**一个 —— 库里只有哈希,网关先哈希再解析。
**没有 `-id` 这个用法**(`-id` 是 `token revoke` 的开关,不是查询用的)。
`-apikey` 的明文可以用 `${NAME}` 展开,但**别把手令明文敲在命令行上**
(`ps` 看得见):

```bash
# ✅ 推荐:手令在环境变量里,配置文件里写展开
# config/local.conf:
#   -apikey=${GATEWAY_APIKEY}
export GATEWAY_APIKEY='<明文 secret>'
bin/gateway -config config/local.conf usage

# ❌ 不要这样
bin/gateway usage -apikey=明文secret
```

**② 输出固定四行。**

```
requests: 128
successes: 120
failures: 8
images: 137
```

| 字段 | 含义 |
|---|---|
| `requests` | 进到生图的请求数 |
| `successes` | 成功交付的请求数 |
| `failures` | 失败的请求数(**单列** —— 只记成功会让「成功率」恒等于 100%) |
| `images` | **出的图张数**,**不是**请求数 —— 一个 `n=3` 的请求算 3 张 |

**③ 退出码。**

| 情况 | 退出码 |
|---|---|
| 查到了 | `0` |
| 没给 `-apikey` | `1` |
| **查不到这个令牌** | `1`(**不是 `2`**) |
| 解析期用法错(`serve -h`、没给子命令) | `2` |
| 解析期 flag 报错(比如写了个不存在的开关) | `1`(flag 包自己报的错) |

### 8.2 查不到时的排查顺序

`error: 查不到这个令牌` ⇒ 按这个顺序查:

1. **明文打错了**(尾部多了个空格/换行 —— 明文首尾空白会被去掉,但中间的不会);
2. **令牌库路径不对** —— `-tokens-db` 指向的库与 `serve` 用的不是同一个
   (默认是相对路径 ⇒ **工作目录不一样**就会查不到);
3. 这个 secret **根本不是网关签发的**。

### 8.3 吊销的令牌也能查

用量按**令牌 id**归集,而 `usage` 是按**哈希**反查令牌 id ⇒
**已经吊销的令牌,历史用量照样查得到**(这正是运维需要的)。

---

## 9 停机是怎么发生的

停机(`Ctrl-C` / `kill -TERM`)不是「立刻就没了」,它有明确的阶段:

```
收到 SIGINT/SIGTERM
   ↓
srv.Shutdown(最多 10 秒)      ← 停止接新请求,等在途请求做完
   ↓
defer workers.Stop()           ← cancel worker,最多等 -worker-drain
   ↓
关库、进程退出
```

### 9.1 ⚠️ 信号**不会立刻**取消 worker 的 ctx

worker 是在 `signal.NotifyContext` **之前**起的 ⇒ 它们的 ctx 跟信号无关。

后果:

- **停机窗口里(Shutdown 那 10 秒)worker 还活着,可能再开一轮**;
- 那一轮正好可能被后面的 drain 截断 ⇒ 就是 §7.2 那个「上游轮换了 token
  但落不了库」的不可逆损失;
- ⇒ **`-worker-drain` 不是一个「收尾时间」的装饰,是保命的**(§7.2)。

### 9.2 端口被占时,进程退出会**等 drain**

`net.Listen` 失败(端口被占)发生在 worker 起好之后 ⇒
`runServe` 返回错误 ⇒ **deferred 的 `workers.Stop()` 照样执行**
⇒ 进程要**先等 worker 收尾,最多等 `-worker-drain`(默认 30 秒)再退出**。

⇒ **「端口冲突,但进程半天不退出」不是卡死,是在等 drain。**

(等多久取决于 worker 有没有在飞的那一轮:池子空、worker 空闲时是**秒退**;
有一轮巡检正在跑(额度那一轮要跑「账号数 × `-quota-delay`」)就会等到
drain 上限,日志里还会打出「后台 worker 没在 30s 内收尾…」那一行。)

处置:

1. 换端口:`-addr=127.0.0.1:8081`;
2. 或者停掉占用端口的进程;
3. **别为了「让它快点退」把 `-worker-drain` 调到很小** —— 那是在拿号换速度。

---

## 10 故障排查

### 10.1 命令行自己的报错(退出码 1 / 2)

| 报错文案 | 意思 | 处置 |
|---|---|---|
| `error: 用法不对:要给子命令 serve / token / import / usage` | 没给子命令 | 补子命令;退出码 `2` |
| `error: 用法不对:token 子命令要给动作 create / list / revoke` | `token` 少了动作 | 补动作;退出码 `2` |
| `error: 未知子命令 "xxx"(可用:serve / token / import / usage)` | 子命令名错 | 对照附录 B;退出码 `1` |
| `error: 未知子命令 "-addr=1.2.3.4"(可用:serve / token / import / usage)` | **开关写在了子命令前面** —— 第一个参数被当成了子命令名 | 改成 `gateway serve -addr=1.2.3.4`;退出码 `1`(§1.1) |
| `flag provided but not defined: -xxx` | **开关名错**(flag 包会把整份用法也打一遍) | 对照附录 A;退出码 `1` |
| `flag provided but not defined: -addr 127.0.0.1:8080` | 配置文件里写成了 **`-开关 值`**(空格分隔) | 配置文件只认 `-开关=值`;整行会被当成一个开关名 |
| `error: -config 后面要跟配置文件路径` | `-config` 缺值 | 补路径 |
| `error: 读配置文件 X 失败: ...` | 配置文件不存在/读不了 | 检查路径 |
| `error: 配置文件 X 第 N 行不是开关(要以 - 开头): "..."` | 有一行不是 `-开关=值` | 多半是写了 `-开关 值`(空格分隔) |
| `error: 配置文件 X 第 N 行: 引用了没设置的环境变量: NAME` | `${NAME}` 对应的环境变量没设 | `export NAME=...` |
| `error: 监听 127.0.0.1:8080: listen tcp ...: bind: address already in use` | **端口被占**(Windows 上的文案是 `bind: Only one usage of each socket address (protocol/network address/port) is normally permitted.`;共同前缀是 `error: 监听 <地址>: listen tcp ...`) | 换 `-addr` 或停占用进程;**进程还会等 `-worker-drain`(默认 30s)才退出,不是卡死**(§9.2) |
| `error: -whitelist-by 只能是 auto / ip / token` | `-whitelist-by` 写错 | 只能用这三个 |
| `error: -whitelist-by=token 需要 -require-token=true` | 按令牌判白名单但没开鉴权 | 加 `-require-token=true`,或改按 IP |
| `error: 限流: 每桶容量 4 < MaxImages(10) => n=10 的请求永远进不来` | `-burst` 小于 10 | `-burst` 改成 ≥ 10 |
| `error: 限流: 全局容量 4 < MaxImages(10) => n=10 的请求永远进不来` | `-global-burst` 小于 10 | 改成 ≥ 10 |
| `error: token create 需要 -name` | 忘了 `-name` | 补 `-name` |
| `error: token revoke 需要 -id` | 忘了 `-id` | 补 `-id` |
| `error: 令牌不存在` | `revoke` 了一个不存在的 id | 用 `token list` 核对 id |
| `error: usage 需要 -apikey` | 没给 `-apikey` | 用 `-apikey=${NAME}` |
| `error: 查不到这个令牌` | 明文打错 / 令牌库路径不对 | §8.2 |
| `error: import 需要 -file` | 忘了 `-file` | 补 `-file` |
| `error: 打开导入文件: ...` | 路径不对 | 检查 `-file` |
| `error: 导入文件里没有记录` | 文件空 / 全是空行 | 检查文件 |
| `error: 第 N 行不是合法的 JSON` | 那行不是一行一个 JSON | 检查行号那一行 |
| `error: 第 N 条记录缺少邮箱` | `email` 空 | 检查 |
| `error: 第 N 条记录没有代理绑定` | 没写 `proxy_url` 又没给 `-proxy-sticky` | 二选一(§4.4) |
| `error: 第 N 条记录的指纹模板 X 不存在` | `fingerprint_id` 不在模板库里 | 省略该字段让它自动轮询 |
| `error: 第 N 条与第 M 条的设备 id 相同` | 批内 `device_id` 撞了 | 去掉重复的 `device_id` 让它自动生成 |
| `error: 打开账号库: ...` / `打开令牌库: ...` | 库打不开(路径/权限/锁) | 检查路径;别让两个进程同时写同一个库 |

### 10.2 调用方看到的响应(网关对外的错误体)

响应体是 OpenAI 形状:`{"error":{"message":...,"type":...,"param":null,"code":...}}`。

| 状态码 | `type` | `code` | 典型 `message` | 意思与处置 |
|---|---|---|---|---|
| `401` | `invalid_request_error` | `invalid_api_key` | `访问令牌无效` | **令牌不存在 / 已吊销 / 写错 / 没带 `Authorization` 头**。网关**不区分**这几种(不给攻击者做探测器)⇒ 先用 `token list` 核对令牌还在不在、请求头对不对 |
| `403` | `ip_not_allowed` | `ip_not_allowed` | `来源不在白名单内` | **不在白名单里**(按 IP 或按令牌 id 判)。按令牌判时名单里要写 `tok_xxx`;另外看一眼有没有那条「白名单为空」的告警 |
| `429` | `rate_limit_error` | `rate_limit_exceeded` | `请求过于频繁,请稍后再试` | **网关自己限流**了(不是上游)。带 `Retry-After` 头。调 `-rate` / `-burst` / `-global-*` |
| `429` | `rate_limit_error` | `upstream_quota_exhausted` | `上游账号额度已用尽` | **账号的生图额度用完了**。该号进 `quota_exhausted`,到期扫描会放回。上游给了重置时刻才有 `Retry-After`(上限 1 小时) |
| `400` | `invalid_request_error` | `content_policy_rejected` | `请求被内容策略拒绝` | **提示词本身被拒** —— 调用方的锅,不是号的锅。网关**不换号重试**(重试只是白烧额度) |
| `400` | `invalid_request_error` | `null` | `n=11 超出上限(最多 10 张)` | `n` 超上限(最多 10 张)。⚠️ **`code` 实际是 `null`** —— `BadRequest.Code`(`unsupported_n`)在这条路径上**没被写出去**:`server.go` 走 `writeError`,它只填 `Message` 与 `Type` ⇒ 写匹配逻辑时**不能**指望这个 code |
| `400` | `invalid_request_error` | `null` | `prompt 不能为空` / `请求体不是合法的 JSON` / `不支持的 model: "xxx"` / `不支持的 response_format: "url"(只支持 b64_json)` | 请求本身不合法。同上,走 `writeError` ⇒ **`code` 是 `null`**(`BadRequest.Code` 没被写出去) |
| `502` | `upstream_error` | `null` | 上游的脱敏正文(或 `上游请求失败` / `上游没有返回图片`) | **上游故障**:上游的 401 / 403 / 429 / 5xx / 网络错**都走这条**。看网关日志里的 `生图失败: id=N unauthorized/401` 那一行定位到具体是哪类 |
| `503` | `no_account_available` | `null` | `当前没有可用的账号` | **池里没有可领的号** —— 全在冷却 / 待续期 / 额度用尽 / 被封。等一会儿再来;查 `续期巡检` / `额度巡检` 日志 |
| `500` | `internal_error` | `null` | `网关内部错误` / `生图客户端构造失败` | 网关自己的问题(取号失败、建客户端失败) |

> ⚠️ **`code` 列有两种来源,别混。**
>
> - **走 `writeError` 的**(请求参数类 `400`)**一律是 `null`** ——
>   `BadRequest.Code`(`unsupported_n` / `unsupported_response_format`)
>   在这条路径上**没被写出去**(`server.go` 走 `writeError`,它只填 `Message` 与 `Type`),
>   `Code` 是 `any` 的零值 `nil` ⇒ 序列化成 `"code":null`。
> - **走 `writeOutward` / `writeJSON` 的**才可能带**真实的 code**:
>   401 / 403 / 429(网关自己限流)走 `writeJSON` ⇒ code 是真的;
>   429(额度用尽)走 `writeOutward` ⇒ code 是 `upstream_quota_exhausted`;
>   而 502 / 503 / 500 也走 `writeOutward`,但那三行的 code 本来就是空串
>   ⇒ 同样序列化成 `null`。
>
> ⇒ **写客户端的匹配逻辑时:只认 `type` + 状态码最稳**;`code` 只有
> `invalid_api_key` / `ip_not_allowed` / `rate_limit_exceeded` /
> `upstream_quota_exhausted` / `content_policy_rejected` 这五个是真会出现的。

> ⚠️ **`502` 不代表「上游账号的锅」,也不代表「调用方的锅」。**
> 网关**故意**把上游的 401/403/429 统一成 502 ——
> 甩一个 401 给调用方会误导(那是**账号**的 token 失效,不是调用方的令牌失效)。
> 要分辨是哪一类,看**网关日志**:`生图失败: id=<账号id> <分类>/<状态码>`
> (`unauthorized/401`、`forbidden/403`、`rate_limited/429`、`quota_exhausted/...`)。

### 10.3 按现象查

| 现象 | 先看哪里 |
|---|---|
| 调用方一直 401 | `token list` 看令牌还在不在;核对请求头是不是 `Authorization: Bearer <secret>`;`token revoke` 是**即时**的 |
| 调用方一直 503 | 网关日志里 `续期巡检` 的 `判死` 数、`额度巡检` 的失败数;池可能全在冷却 |
| 偶发 502 | 网关日志 `生图失败: id=N <分类>/<码>`;分类决定处置(401→续期、403→封号、429→冷却) |
| 429 太多 | 是网关限流(`code=rate_limit_exceeded`)还是上游额度用尽(`code=upstream_quota_exhausted`)?两者处置完全不同 |
| 账号莫名少了 | `续期巡检: ... 判死 N` —— 判死是**不可逆**的,要人工重新导入(§4) |
| 端口冲突但进程不退出 | 在等 `-worker-drain`(§9.2) |
| 停机后有号判死 | drain 截断了在飞的那一轮 ⇒ 调大 `-worker-drain`(§7.2) |
| 白名单不生效 | `-whitelist` 留空 = **根本没装白名单**(放行一切,且无告警);按令牌判时名单里要写 `tok_xxx`(§6.2) |
| `usage` 说查不到 | 工作目录 / `-tokens-db` 路径与 `serve` 不是同一个(§8.2) |

---

## 附录 A:开关对照表

本表 = `cmd/gateway/main.go` 的 `registerFlags` 里**全部 31 个开关**,逐个抄出。
默认值的写法:`0` / `""` 是「开关本身的默认值」;括号里是那个 `0`/`""` **实际落到**的行为。

| # | 开关 | 默认值 | 一句话作用 | 在本手册哪一节 |
|---|---|---|---|---|
| 1 | `-accounts-db` | `accounts.db` | 账号库文件路径 | §1.2 / §5.1 |
| 2 | `-tokens-db` | `tokens.db` | 令牌库文件路径 | §1.2 / §5.1 |
| 3 | `-usage-db` | `usage.db` | 用量库文件路径 | §1.2 / §5.1 |
| 4 | `-addr` | `127.0.0.1:8080` | 网关监听地址(默认只听回环) | §1.2 / §5.2 |
| 5 | `-require-token` | `true` | 要求请求带有效的对外访问令牌;`-require-token=false` 关闭 | §5.2 |
| 6 | `-whitelist` | `""`(空 = 不启用白名单) | 白名单条目(逗号分隔) | §6.2 |
| 7 | `-whitelist-by` | `auto` | 白名单按什么判定:`auto` / `ip` / `token` | §6.2 |
| 8 | `-rate` | `0`(0 = 不限流) | 每个调用方每秒的令牌数 | §6.1 |
| 9 | `-burst` | `0`(0 = 用默认值 **10**) | 每个调用方的桶容量(必须 ≥ 10) | §6.1 |
| 10 | `-global-rate` | `0`(0 = 不限流) | 全网关每秒的令牌数 | §6.1 |
| 11 | `-global-burst` | `0`(0 = 用默认值 **50**) | 全网关的桶容量(必须 ≥ 10) | §6.1 |
| 12 | `-concurrency` | `8` | 并发上界(决定每次取号加载多少账号) | §5.1 / §7 |
| 13 | `-max-attempts` | `0`(0 = 用默认值 **3**) | 每个子请求最多试几次(含第一次) | §6.1 |
| 14 | `-forbidden-threshold` | `3` | 403 次数阈值;`0` = 只累计不封号 | §7.1 |
| 15 | `-suspect-window` | `30m` | 403 嫌疑窗口 | §7.1 |
| 16 | `-refresh-interval` | `1m` | 续期巡检周期 | §7 |
| 17 | `-refresh-batch` | `20` | 一轮最多续期多少个账号 | §7 / §7.2 |
| 18 | `-quota-interval` | `30m` | 额度巡检周期(也是同一个账号两次巡检的最小间隔) | §7 |
| 19 | `-quota-delay` | `1s` | 一轮里两个额度探测之间的间隔 | §7 |
| 20 | `-expiry-interval` | `1m` | 到期扫描周期 | §7 |
| 21 | `-expiry-batch` | `100` | 一轮最多恢复多少个账号 | §7 |
| 22 | `-worker-timeout` | `10m` | 一轮巡检的最长时长 | §7 / §7.2 |
| 23 | `-worker-drain` | `30s` | 停机时最多等后台 worker 收尾多久(必须 ≥ 一轮续期的最长时间) | §7.2 / §9 |
| 24 | `-name` | `""` | 令牌的名字(`token create` 用) | §3.1 |
| 25 | `-id` | `""` | 令牌 id(**`token revoke` 用**) | §3.3 |
| 26 | `-apikey` | `""` | 对外访问令牌的**明文** apikey(`usage` 用);建议 `-apikey=${NAME}` | §8.1 |
| 27 | `-file` | `""` | 账号导入文件(JSONL) | §4 |
| 28 | `-proxy-sticky` | `""` | 粘性会话网关地址(`http://host:port` 或 `socks5://host:port`) | §6.4 |
| 29 | `-proxy-identity` | `""`(实际默认 `{account}`) | 粘性身份模板(占位符 `{account}` `{platform}` `{email}`) | §6.4 |
| 30 | `-proxy-platform` | `""` | 粘性网关的 Platform(resin 用) | §6.4 |
| 31 | `-proxy-token` | `""` | 粘性网关的口令(代理密码)—— **必须走 `${NAME}`** | §2.2 / §6.4 |

> `-config` **不在** `registerFlags` 里 —— 它由 `internal/cliconf` 单独摘出来处理
> (遍历整条 argv 找 `-config` ⇒ **放在子命令前 / 后都可以**)。
> 但**别的开关必须写在子命令之后**(§1.1)。用法见 §1.1 / §2.1。

---

## 附录 B:子命令对照表

| 子命令 | 二级动作 | 形态 | 一句话作用 | 在本手册哪一节 |
|---|---|---|---|---|
| `serve` | — | `gateway [-config path] serve [开关]` | 起网关:装库、起 worker、监听 `-addr` | §5 |
| `token` | `create` | `gateway [-config path] token create -name <名字>` | 建令牌,**明文只在 stdout 出现一次** | §3.1 |
| `token` | `list` | `gateway [-config path] token list` | 列出令牌(id / 名字 / 创建时刻 / 状态) | §3.2 |
| `token` | `revoke` | `gateway [-config path] token revoke -id <令牌 id>` | 吊销令牌(**即时生效**) | §3.3 |
| `import` | — | `gateway [-config path] import -file <JSONL 文件>` | 批量导入账号(整批一个事务) | §4 |
| `usage` | — | `gateway [-config path] usage -apikey <明文 apikey>` | 查某个令牌的历史用量(固定四行输出) | §8 |

**没有 `-id` 形式的 usage 查询** —— `usage` 的查询键只有**明文 `-apikey`** 一个(§8.1)。
`-id` 是 `token revoke` 的开关。

---

## 附:安全红线(每条都别破)

1. **真实凭据只走环境变量 / 命令行参数。** 手册、代码、提交里不出现真实邮箱、
   密码、token、代理口令 —— 一律用占位符。
2. **口令/token 不写在命令行上** —— `ps` 看得见。用配置文件的 `${NAME}` 展开。
3. **导入文件是凭据文件** —— 导完就删,不提交。
4. **令牌明文只在 `token create` 的 stdout 上出现一次** —— 建完立刻重定向留档,
   没有第二次找回。
5. **日志与错误里不回显凭据** —— 网关日志只有账号 id 与短分类,没有邮箱/token/口令。
6. **填好的配置文件不提交** —— 只提交 `*.example` 模板。
