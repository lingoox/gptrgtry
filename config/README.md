# 代理配置模板

这里放的是**模板**:拿到代理源之后,复制一份、把值填上就能用。
仓库里只提交 `*.example` / `*.service` 这类不含凭据的模板;
填好之后的文件**不要提交**(口令、代理密码都在里面)。

| 文件 | 用途 |
|---|---|
| [`regtest.example.conf`](regtest.example.conf) | CLI 的配置文件(一行一个开关,含三种代理来源的写法) |
| [`gateway.example.conf`](gateway.example.conf) | 网关的配置文件模板(一行一个开关,含鉴权/限流/白名单的写法) |
| [`proxies.example.txt`](proxies.example.txt) | 代理池文件(每行一个代理,列了所有支持的写法) |
| [`resin/`](resin/) | 粘性会话网关 [Resinat/Resin](https://github.com/Resinat/Resin) 的部署配置 |
| [`v6-proxy/`](v6-proxy/) | IPv6 段代理 [learnLi/v6-proxy](https://github.com/learnLi/v6-proxy) 的 systemd 配置 |

## 三条路,选一条

代理源有三种形态,对应 CLI 的三组开关。**一个池子一个来源,别混着给**
(混了会报错,见 `validate()`)。

| 形态 | 长相 | 用哪组开关 |
|---|---|---|
| 代理池文件 | 一堆 `ip:port[:user:pass]` | `-proxy-file` |
| 代理池 API | HTTP 拉一个列表 | `-proxy-api` (+ `-proxy-api-path/-fields/-template/-format/-token`) |
| 粘性网关 | 一个入口,**身份决定出口**(resin 这类) | `-proxy-sticky` (+ `-proxy-identity/-platform/-account/-token`) |
| IPv6 段代理 | 本机一个 HTTP 代理端口,后端是 IPv6 段 | 同上(粘性网关那一组) |

## 上手三步

```bash
# 1. 复制模板并填值
cp config/regtest.example.conf config/local.conf
$EDITOR config/local.conf

# 2. 验收:只列池子与出口 IP,不碰 openai.com 的账号接口
go run ./cmd/regtest -config config/local.conf -list-proxies

# 3. 跑号(拿号池里的第 7 个及以后)
go run ./cmd/regtest -config config/local.conf -register -mail-file outlook.txt -mail-index 7
```

第 2 步一定要先做:它把「出口在哪个国家」「哪些出口已经跑过号」
一次看全,不用拿真实账号去试。

详细的操作手册(含排错)在 [`docs/proxy-setup.md`](../docs/proxy-setup.md),
代理机制的说明在 [`docs/proxy-pool.md`](../docs/proxy-pool.md)。
