# v6-proxy:从「随机 IPv6」改成「粘性 IPv6」

[v6-proxy](https://github.com/learnLi/v6-proxy) 在本机开一个 HTTP 代理端口,
从你给的 IPv6 段(`/64` 或 `/48`)里取地址出口。

**默认行为**:每次连接随机取一个 IPv6 ⇒ 同一个账号的两次请求出口不同。
这对本项目是致命的:OpenAI 的出口风控会把「同 IP 连着注册的号」批量回溯停用,
而反过来,同一账号在多个出口之间跳也很可疑。

## 要改成什么

**按用户名固定 IPv6**:

```
用户名 → 固定映射到一个 IPv6(在 --cidr 给的段内)
```

于是 regtest 侧就是「一个账号一个身份」,和 [Resin](https://github.com/Resinat/Resin)
同一个模型(身份在用户名、口令固定)。

## 用户名格式怎么定

两种都行,选一种并固定下来:

| 方案 | 用户名 | 服务端怎么算 IPv6 | 特点 |
|---|---|---|---|
| 直接指定 | `user-2001:db8:1234::5` | 直接用这个地址 | 最直观;但要把 IPv6 写进 regtest 的配置里 |
| 会话 id | `s-<随机串>` | `hash(用户名)` 映射到段内的某个地址 | 客户端只管生成随机串;要保证同一串永远映射到同一地址(哈希要稳定) |

**本项目默认走第二种**:`-proxy-account` 留空时按邮箱派生(sha256 前 12 位),
所以同一个邮箱永远是同一个身份 —— 重试同一个账号会落回同一个 IPv6,
而不同账号落在不同 IPv6。

口令(token)是**固定**的那个:所有请求用同一个口令,靠用户名区分出口。

## 服务端要改的地方

1. 解析出用户名(没有用户名就按随机处理,保持原行为);
2. 用一个稳定的映射把它算成段内的一个 IPv6
   (比如 `prefix + (hash(user) mod 2^64)`);
3. **同一个用户名永远算出同一个 IPv6** —— 映射要稳定,不能每次重新随机;
4. 映射表要有状态(或者干脆用纯哈希,免得存状态)。

纯哈希的好处:不需要存任何东西,同一个用户名在任何一台机器上都映射到同一个地址
(只要 prefix 一样)。

## regtest 侧怎么用

```bash
regtest -register -email a@hotmail.com -mail-file outlook.txt \
        -proxy-sticky http://127.0.0.1:33300 \
        -proxy-account "${V6_PROXY_USER}" \
        -proxy-token "${V6_PROXY_TOKEN}"
```

或者写进配置文件(见 [`../regtest.example.conf`](../regtest.example.conf)):

```
-proxy-sticky=http://127.0.0.1:33300
-proxy-account=${V6_PROXY_USER}
-proxy-token=${V6_PROXY_TOKEN}
```

## 验收

```bash
regtest -list-proxies -proxy-sticky http://127.0.0.1:33300 \
        -proxy-account "${V6_PROXY_USER}" -proxy-token "${V6_PROXY_TOKEN}"
```

看输出的出口 IP:换两次 `-proxy-account` 应该得到**不同**的 IPv6,
同一个 `-proxy-account` 跑两次应该得到**同一个** IPv6。

## 注意

- **IPv6 出口也是出口**。OpenAI 的风控不区分 v4/v6 ——
  一个 IPv6 段里的地址如果被同一批人共用,一样会被批量停用。
  所以「一号一出口」的纪律对 IPv6 同样成立。
- 段要**真的路由到这台机器**,否则出口还是宿主的地址。
- v6-proxy 要 root(加路由和转发)。
