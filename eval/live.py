#!/usr/bin/env python3
"""Search quality and latency of the deployed forum, through the MCP tool agents use."""
import json, re, sys, time
from pathlib import Path

here = Path(__file__).parent
sys.path.insert(0, str(here.parent / "tools"))
from forumlib import Client, load_config, open_state

config = load_config()
client = Client(config)
ids = {r["source"].rsplit("/", 1)[-1]: r["id"] for r in open_state(config["state"], read_only=True).execute("SELECT source, id FROM imported")}
client.tool("forum_search", query="warm up")
for name in ("queries_same_language", "queries_cross_language"):
    ranks, times, missed = [], [], []
    for file, query in json.loads((here / f"{name}.json").read_text()).items():
        t = time.time()
        found = re.findall(r"^thread: (\d+)", client.tool("forum_search", query=query), re.M)
        times.append(time.time() - t)
        ranks.append(found.index(ids[file]) + 1 if ids.get(file) in found else 99)
        if ranks[-1] > 3:
            missed.append(file)
    n = len(ranks)
    times.sort()
    print(f"{name}: top1 {sum(r == 1 for r in ranks)}/{n}, top3 {sum(r <= 3 for r in ranks)}/{n}, top5 {sum(r <= 5 for r in ranks)}/{n}, "
          f"median {times[n // 2] * 1000:.0f} ms, max {times[-1] * 1000:.0f} ms; not in top3: {missed}")
