# gptrgtry

纯协议(不走浏览器)的 ChatGPT / OpenAI 账号注册与登录。

- 库:`internal/`(`auth` `register` `sentinel` `proxy` `mailbox` `turnstile` `pkce` `prooftoken` `totp` `httpclient` …)
- 命令行:`cmd/regtest`

```bash
go build ./... && go test ./...
go run ./cmd/regtest -h
```

## 从哪儿看起

| 想知道 | 看 |
|---|---|
| 整体设计与证据 | [设计文档](docs/superpowers/specs/2026-11-30-chatgpt-pure-protocol-registration-design.md) |
| 协议流程(抓包结论) | [抓包报告](docs/capture/2026-11-30-auth-openai-registration-flow.md) |
| 代理池机制 | [proxy-pool.md](docs/proxy-pool.md) |
| **代理源怎么接、怎么跑号、怎么排错** | [proxy-setup.md](docs/proxy-setup.md) |
| 配置模板(代理池文件 / 粘性网关 / IPv6) | [config/](config/README.md) |

## 两条硬规矩

1. **凭据只从命令行、环境变量、邮箱清单来**。代码、测试、文档、提交里不出现真实邮箱 / 密码 / token;
   真实清单(`outlook.txt`、代理池文件、本地配置)都在 `.gitignore` 里。
2. **一个账号一个出口 IP**。同一出口连着注册的号会被批量回溯停用
   (实测存活 2 分钟 ~ 6 小时)—— 代理池的探活与跨进程去重就是为这条服务的。
