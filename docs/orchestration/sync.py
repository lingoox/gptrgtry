# -*- coding: utf-8 -*-
"""编排系统的状态同步器。

做两件事：
  1. 重新生成 docs/orchestration/README.md 里 SUMMARY 标记之间的汇总表；
  2. 写出 docs/orchestration/status.json —— 机器可读的当前状态，
     里面有 next 字段，直接告诉 loop 下一个该干的卡片是谁。

用法（在仓库根执行）：
    python docs/orchestration/sync.py

设计约束：
  - 状态**只存在卡片 frontmatter 里这一处**，本脚本只做投影，不持有状态；
  - 幂等：跑多少次结果都一样，不会把 README 里的手写内容冲掉（只改标记区）。
"""
import io
import json
import os
import re
import sys
from datetime import datetime

HERE = os.path.dirname(os.path.abspath(__file__))
TASKS = os.path.join(HERE, "tasks")
README = os.path.join(HERE, "README.md")
STATUS_JSON = os.path.join(HERE, "status.json")

PHASE_NAME = {
    "P0": "gptrgtry 注册/代理底座",
    "P1": "v6-proxy（独立仓库）",
    "P2": "imgapi 纯协议生图核心",
    "P3": "账号池",
    "P4": "网关",
    "P5": "分布式控制面",
    "X": "横切",
}
PHASE_ORDER = ["P0", "P1", "P2", "P3", "P4", "P5", "X"]
# 执行层级，决定「下一个该干谁」的先后。tier 排在 phase 之前。
TIER_ORDER = ["now", "next", "later", "other", "human"]
STATUS_ORDER = ["done", "doing", "todo", "blocked", "human"]
STATUS_ICON = {
    "done": "✅", "doing": "🔄", "todo": "⬜",
    "blocked": "⚠️", "human": "👤",
}
TIER_ICON = {
    "now": "🔴", "next": "🟡", "later": "⚪", "other": "🔵", "human": "👤",
}


def parse_frontmatter(path):
    """极简 YAML frontmatter 解析：支持 `key: value` 与 `key:` + `  - item` 列表。"""
    with io.open(path, encoding="utf-8") as f:
        text = f.read()
    m = re.match(r"^---\n(.*?)\n---\n", text, re.S)
    if not m:
        return {}, text
    block, body = m.group(1), text[m.end():]
    data, cur_list = {}, None
    for line in block.split("\n"):
        if not line.strip():
            continue
        ls = line.strip()
        if ls.startswith("- "):
            if cur_list is not None:
                data.setdefault(cur_list, [])
                data[cur_list].append(ls[2:].strip().strip('"'))
            continue
        if ":" in line and not line.startswith(" "):
            k, v = line.split(":", 1)
            k, v = k.strip(), v.strip()
            if v == "":
                cur_list = k
                data.setdefault(k, [])
            else:
                data[k] = v.strip('"')
                cur_list = None
    return data, body


def load():
    tasks = []
    for fn in sorted(os.listdir(TASKS)):
        if not fn.endswith(".md"):
            continue
        path = os.path.join(TASKS, fn)
        fm, _ = parse_frontmatter(path)
        if not fm.get("id"):
            continue
        deps = fm.get("deps", [])
        if isinstance(deps, str):
            deps = [d.strip() for d in deps.strip("[]").split(",") if d.strip()]
        fm["deps"] = deps
        fm["file"] = "docs/orchestration/tasks/" + fn
        tasks.append(fm)
    # 排序：执行层级 → 阶段序 → ID 序（数字部分按数值排，保证 P3-2 在 P3-10 前）
    def key(t):
        pid = t["id"]
        phase, num = pid.split("-", 1)
        try:
            n = int(num)
        except ValueError:
            n = 0
        tier = t.get("tier", "next")
        return (
            TIER_ORDER.index(tier) if tier in TIER_ORDER else 99,
            PHASE_ORDER.index(phase) if phase in PHASE_ORDER else 99,
            n,
        )
    return sorted(tasks, key=key)


def next_task(tasks):
    """下一个该干的卡片：status=todo、非 human_only、tier 属于 now/next、依赖全部 done。

    tier=later 的卡片**不自动进队列** —— 打磨项要人工改 tier 才放出来；
    tier=other/human 本仓库不碰。
    """
    by_id = {t["id"]: t for t in tasks}
    for t in tasks:
        if t.get("status") != "todo":
            continue
        if str(t.get("human_only", "false")).lower() == "true":
            continue
        if t.get("tier", "next") not in ("now", "next"):
            continue
        deps = t.get("deps", [])
        if all(by_id.get(d, {}).get("status") == "done" for d in deps):
            return t["id"]
    return None


def in_flight(tasks):
    """正在做的卡。loop 每轮优先处理它们（接管或验收），再开新卡。"""
    return [t["id"] for t in tasks if t.get("status") == "doing"]


def build_summary(tasks):
    out = []
    out.append("## 进度总览")
    out.append("")
    out.append("| 阶段 | 说明 | " + " | ".join(STATUS_ORDER) + " | 小计 |")
    out.append("|---|---|" + "---|" * (len(STATUS_ORDER) + 1))
    for ph in PHASE_ORDER:
        group = [t for t in tasks if t["phase"] == ph]
        if not group:
            continue
        counts = {s: 0 for s in STATUS_ORDER}
        for t in group:
            counts[t.get("status", "todo")] = counts.get(t.get("status", "todo"), 0) + 1
        cells = " | ".join(str(counts[s]) for s in STATUS_ORDER)
        out.append("| %s | %s | %s | %d |" % (ph, PHASE_NAME[ph], cells, len(group)))
    total = {s: 0 for s in STATUS_ORDER}
    for t in tasks:
        total[t.get("status", "todo")] = total.get(t.get("status", "todo"), 0) + 1
    out.append("")
    out.append("**合计 %d 张卡片**：" % len(tasks) +
               " · ".join("%s %s %d" % (STATUS_ICON[s], s, total[s]) for s in STATUS_ORDER))
    out.append("")
    nxt = next_task(tasks)
    flying = in_flight(tasks)
    effective = flying[0] if flying else nxt
    out.append("**正在做（loop 优先处理）**：" + (", ".join("`%s`" % i for i in flying) if flying else "无"))
    out.append("")
    out.append("**下一个该干的任务**：`%s`" % (effective if effective else "（无 —— 全部卡住或已完成，需要人工介入）"))
    if nxt and effective and nxt != effective:
        out.append("")
        out.append("（队列里排在下一个的待办卡：`%s`）" % nxt)
    out.append("")
    out.append("## 全量任务表")
    out.append("")
    out.append("| ID | 层级 | 事项 | 状态 | 依赖 | 目标 |")
    out.append("|---|---|---|---|---|---|")
    for t in tasks:
        goal = t.get("goal", "")
        if len(goal) > 46:
            goal = goal[:45] + "…"
        tier = t.get("tier", "next")
        out.append("| [`%s`](tasks/%s.md) | %s %s | %s | %s %s | %s | %s |" % (
            t["id"], t["id"], TIER_ICON.get(tier, "·"), tier, t.get("title", ""),
            STATUS_ICON.get(t.get("status"), "?"), t.get("status"),
            ", ".join(t.get("deps", [])) or "—", goal))
    out.append("")
    return "\n".join(out)


def main():
    tasks = load()
    summary = build_summary(tasks)

    with io.open(README, encoding="utf-8") as f:
        readme = f.read()
    new_readme = re.sub(
        r"<!-- BEGIN:SUMMARY -->\n.*?<!-- END:SUMMARY -->",
        lambda m: "<!-- BEGIN:SUMMARY -->\n" + summary.rstrip() + "\n<!-- END:SUMMARY -->",
        readme, flags=re.S)
    if new_readme != readme:
        with io.open(README, "w", encoding="utf-8", newline="\n") as f:
            f.write(new_readme)
        print("README 汇总表已更新")
    else:
        print("README 汇总表无变化")

    by_id = {t["id"]: t for t in tasks}
    flying = in_flight(tasks)
    payload = {
        "generated_at": datetime.now().strftime("%Y-%m-%d %H:%M:%S"),
        "counts": {s: sum(1 for t in tasks if t.get("status") == s) for s in STATUS_ORDER},
        "next": (flying[0] if flying else next_task(tasks)),
        "next_todo": next_task(tasks),
        "in_flight": flying,
        "tasks": [{
            "id": t["id"], "title": t.get("title"), "phase": t.get("phase"),
            "tier": t.get("tier", "next"),
            "status": t.get("status"), "deps": t.get("deps", []),
            "stage": t.get("stage", ""),
            "fix_round": t.get("fix_round", ""),
            "goal": t.get("goal"), "result": t.get("result"),
            "human_only": str(t.get("human_only", "false")).lower() == "true",
            "agent": t.get("agent", ""), "updated": t.get("updated", ""),
            "commit": t.get("commit", ""), "file": t["file"],
        } for t in tasks],
        "human_queue": [t["id"] for t in tasks
                        if t.get("status") == "human" or str(t.get("human_only")).lower() == "true"],
        "blocked_queue": [t["id"] for t in tasks if t.get("status") == "blocked"],
    }
    with io.open(STATUS_JSON, "w", encoding="utf-8", newline="\n") as f:
        f.write(json.dumps(payload, ensure_ascii=False, indent=2) + "\n")
    print("status.json updated; next =", payload["next"], "| in_flight =", payload["in_flight"])
    return 0


if __name__ == "__main__":
    sys.exit(main())
