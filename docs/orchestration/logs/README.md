# 运行日志 —— append-only

这里记录**每一轮 loop 执行**的轨迹，回答的问题是：「昨天那次到底做到哪了？」。

## 规则

- **按天一个文件**：`YYYY-MM-DD.md`，永不覆盖已有内容，只往后追加。
- **一轮两段**：`轮次开始` / `轮次结束`。
- **不许删改历史段落**。写错了就再追加一条更正，别动旧的。
- **不许记凭据**：不写 access token、refresh token、代理密码、邮箱密码、OTP。

## 格式

```markdown
## 09:14:02 轮次开始
- HEAD: 66376af
- next: P2-2
- doing 中: P2-1

## 09:52:37 轮次结束
- 处理: P2-2
- 结果: done
- commit: 1a2b3c4
- 状态变化: todo → done
- 下一步: P2-3
```

## 相关的落盘位置

| 内容 | 位置 |
|---|---|
| 卡片状态（唯一真源） | `docs/orchestration/tasks/<ID>.md` 的 frontmatter |
| 汇总表 / 机器可读状态 | `docs/orchestration/README.md`、`docs/orchestration/status.json` |
| 每张卡的完整实现报告 | `docs/orchestration/reports/<ID>-report.md` |
| loop 自己的运行轨迹 | 本目录 |
