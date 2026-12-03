"""核对 `deferred-minors.md` 里每一条 Minor 都有**明确的分诊状态**。

- 状态必须落在三类之一：**fixed** / **accepted** / **todo**（含「为什么」的那条）。
- 只统计「条目」与「状态行」：一条 Minor 一个 `## M<n>` 小节、一个小节里一行 `- **状态**：…`。

用法：
    python docs/orchestration/check_minor_status.py            # 退出码 0 = 全部分诊完
    python docs/orchestration/check_minor_status.py --list     # 顺便列出没分诊的条目
"""
from __future__ import annotations

import io
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
LEDGER = os.path.join(ROOT, "docs", "orchestration", "deferred-minors.md")

KEYWORDS = ("fixed", "accepted", "todo")
ENTRY_RE = re.compile(r"^## (M\d+)\b")
STATUS_RE = re.compile(r"^\s*-\s+\*\*状态\*\*[:：]\s*(.*)$")


def main() -> int:
    with io.open(LEDGER, "r", encoding="utf-8", newline=None) as f:
        lines = f.read().split("\n")

    entries = []
    current = None
    for idx, line in enumerate(lines):
        m = ENTRY_RE.match(line)
        if m:
            current = {"id": m.group(1), "line": idx + 1, "status": None}
            entries.append(current)
            continue
        if current is None:
            continue
        ms = STATUS_RE.match(line)
        if ms and current["status"] is None:
            current["status"] = ms.group(1).strip()

    missing_status = [e for e in entries if e["status"] is None]
    unclassified = [
        e for e in entries
        if e["status"] is not None and not any(k in e["status"].lower() for k in KEYWORDS)
    ]

    print("清单: %s" % LEDGER)
    print("条目数: %d" % len(entries))
    print("有状态行: %d" % (len(entries) - len(missing_status)))
    print("已分诊(fixed/accepted/todo): %d" % (len(entries) - len(missing_status) - len(unclassified)))
    print("缺状态行: %d" % len(missing_status))
    print("状态未落三类: %d" % len(unclassified))

    if "--list" in sys.argv:
        for e in missing_status:
            print("  [缺状态行] %s (第 %d 行)" % (e["id"], e["line"]))
        for e in unclassified:
            print("  [未分诊]   %s (第 %d 行) = %s" % (e["id"], e["line"], e["status"]))

    if missing_status or unclassified:
        print("\n⇒ 未全部分诊完。")
        return 1
    print("\n⇒ 全部 %d 条都有明确状态。" % len(entries))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
