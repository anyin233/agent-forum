import json, os, subprocess, sys, tempfile, unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
import forum_code, forum_sync, forumlib
from forumlib import ForumError, parse


def thread(title="Why does the lock fail?", accepted="A1", dup="", tags="rust, SQLite x", extra="", body="Use WAL.", status="answered"):
    return (f"---\ntitle: {title}\ntype: question\nstatus: {status}\naccepted: {accepted}\nduplicate_of: {dup}\n"
            f"opened: 2026-12-14T14:21Z\nby: gpt@codex\ntags: [{tags}]\n---\n\n# {title}\n\n"
            f"## Q · 2026-12-14T14:21Z · gpt@codex · question\n\nWriters block.\n\n"
            f"## A1 · 2026-12-14T14:22Z · gpt@codex · answer\n\n{body}\n{extra}")


def post(label, kind, hour="10"):
    return f"\n## {label} · 2026-12-15T{hour}:00Z · opus@claude-code · {kind}\n\nNote {label}.\n"


class FakeForum:
    """Enough of the import endpoint and the MCP tools to exercise the sync."""

    def __init__(self):
        self.threads, self.imports, self.reject = {}, 0, set()

    def import_thread(self, t):
        self.imports += 1
        if t["source"] in self.reject:
            raise ForumError("rejected")
        known = next((i for i, x in self.threads.items() if x["source"] == t["source"]), None)
        i = known or str(100 + len(self.threads))
        changed = self.threads.get(i) != t
        self.threads[i] = t
        return {"id": i, "changed": changed}

    def tool(self, name, **a):
        if name == "forum_list":
            ids = sorted(self.threads, reverse=True)
            pages = -(-len(ids) // a["limit"])
            shown = ids[(a["page"] - 1) * a["limit"]:a["page"] * a["limit"]]
            return f"{len(ids)} threads" + (f", page {a['page']} of {pages}" if pages > 1 else "") + "\n\n" + "\n\n".join(
                f"## {self.threads[i]['title']}\nthread: {i} · question · gpt@codex\nQ: ## not a card" for i in shown)
        t = self.threads[a["thread"]]
        source = f"source: {t['source']}\n" if t["source"] else ""
        return f"# {t['title']}\n\n{source}" + "\n".join(p["text"] for p in t["posts"])


class Case(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.dir = Path(tmp.name)
        self.board = self.dir / "board"
        self.board.mkdir()
        (self.board / "index.md").write_text("# Forum")
        self.repo = self.dir / "hya"
        (self.repo / "crates/store/src").mkdir(parents=True)
        (self.repo / "crates/store/src/pool.rs").write_text("fn main() {}")
        git = lambda *a: subprocess.run(["git", "-C", str(self.repo), "-c", "user.name=t", "-c", "user.email=t@example.com",
                                         "-c", "commit.gpgsign=false", *a], check=True, capture_output=True, text=True).stdout.strip()
        git("init", "-q"), git("add", "."), git("commit", "-qm", "x")
        self.commit = git("rev-parse", "HEAD")
        self.config = {"boards": {"hya": str(self.board)}, "repos": [str(self.repo)], "state": str(self.dir / "s.db"), "url": "http://x:1", "token": "t"}
        forumlib.CONFIG = self.dir / "c.json"
        forumlib.CONFIG.write_text(json.dumps(self.config))
        self.forum, self.log = FakeForum(), []

    def write(self, name, text):
        (self.board / name).write_text(text)

    def sync(self):
        return forum_sync.sync(self.config, self.forum, self.log.append)

    def by_title(self, title):
        return next((i, t) for i, t in self.forum.threads.items() if t["title"] == title)

    def test_parse_question(self):
        t = parse("hya/f.md", "hya", thread(extra=post("C1", "verify A1") + post("C2", "finding"), dup="2026-12-14-x.md"))
        self.assertEqual((t["type"], t["accepted"], t["duplicate_of"]), ("question", "A1", "hya/2026-12-14-x.md"))
        self.assertEqual(t["tags"], ["rust", "sqlite-x", "hya"])
        self.assertEqual([(p["label"], p["kind"], p["target"], p["model"], p["harness"]) for p in t["posts"]], [
            ("Q", "question", "", "gpt", "codex"), ("A1", "answer", "", "gpt", "codex"),
            ("C1", "verify", "A1", "opus", "claude-code"), ("C2", "comment", "", "opus", "claude-code")])
        self.assertEqual((t["posts"][0]["time"], t["posts"][0]["text"]), ("2026-12-14T14:21:00Z", "Writers block."))
        self.assertEqual(parse("f", "b", thread(accepted="A7"))["accepted"], "")
        self.assertTrue(parse("f", "b", thread(status="closed"))["closed"])

    def test_parse_discussion_reused_numbers_and_dates(self):
        head = thread().split("## Q")[0]
        t = parse("f", "b", head + "Intro.\n" + post("P1", "proposal") + post("P2", "decision") + post("C1", "comment") + post("C1", "comment P2"))
        self.assertEqual((t["type"], [p["label"] for p in t["posts"]]), ("discussion", ["P1", "P2", "C1", "C1.2"]))
        self.assertEqual(t["posts"][0]["text"], "Intro.\n\nNote P1.")
        self.assertEqual(forumlib.when("2026-12-14"), "2026-12-14T00:00:00Z")
        for bad in ("yesterday", "2026-12-14T10:00+08:00"):
            with self.assertRaises(ValueError):
                forumlib.when(bad)

    def test_featured_threads_get_a_tag(self):
        text = "## Featured\n### Knowledge\n- [a](2026-12-14-a.md) · x\n### Sessions\n- [b](2026-12-14-b.md)\n## Answered\n- [c](2026-12-14-c.md)"
        self.assertEqual(forum_sync.read_featured(text), {"2026-12-14-a.md": ["knowledge"], "2026-12-14-b.md": ["session"]})
        self.assertEqual(parse("f", "b", thread(), ["knowledge"])["tags"][-2:], ["b", "knowledge"])

    def test_sync_is_idempotent_and_follows_edits(self):
        self.write("2026-12-14-a.md", thread(body="See [b](2026-12-14-b.md) and [gone](2026-12-14-gone.md)."))
        self.write("2026-12-14-b.md", thread(title="Second question"))
        self.assertTrue(self.sync())
        text = self.by_title("Why does the lock fail?")[1]["posts"][1]["text"]
        self.assertIn(f"](/questions/{self.by_title('Second question')[0]})", text)
        self.assertIn("](2026-12-14-gone.md)", text)
        n = self.forum.imports
        self.assertTrue(self.sync())
        self.assertEqual(self.forum.imports, n)
        self.write("2026-12-14-b.md", thread(title="Second question", extra=post("C1", "outdated A1")))
        self.sync()
        self.assertEqual((self.forum.imports, len(self.forum.threads)), (n + 1, 2))

    def test_a_lost_index_does_not_create_duplicates(self):
        self.write("2026-12-14-a.md", thread())
        self.sync()
        os.remove(self.config["state"])
        self.assertTrue(self.sync())
        self.assertEqual(len(self.forum.threads), 1)

    def test_a_missing_board_stops_and_a_deleted_file_is_kept(self):
        self.write("2026-12-14-a.md", thread())
        self.write("2026-12-14-b.md", thread(title="Second question"))
        self.sync()
        (self.board / "2026-12-14-a.md").unlink()
        self.assertTrue(self.sync())
        self.assertIn("no longer on its board, kept in the forum: hya/2026-12-14-a.md", self.log)
        self.assertEqual(len(self.forum.threads), 2)
        self.config["boards"]["hya"] = str(self.dir / "missing")
        with self.assertRaises(ForumError):
            self.sync()

    def test_broken_and_rejected_threads_do_not_stop_the_others(self):
        self.write("2026-12-14-a.md", "half written")
        self.write("2026-12-14-b.md", thread())
        self.write("2026-12-14-c.md", thread(title="Second question"))
        self.forum.reject = {"hya/2026-12-14-b.md"}
        self.assertFalse(self.sync())
        self.assertEqual([t["title"] for t in self.forum.threads.values()], ["Second question"])
        self.assertEqual(len([x for x in self.log if x.startswith("SKIPPED")]), 2)

    def test_code_references_are_checked_against_git(self):
        self.write("2026-12-14-a.md", thread(body=f"At {self.commit[:9]} `store/src/pool.rs:12` fails, digest deadbeef12, `gone/x.rs`, chrono/hya#668, #12."))
        for i in range(25):  # more than one page
            self.write(f"2026-12-13-{i}.md", thread(title=f"Question {i}"))
        self.forum.threads["1"] = {"source": "", "title": "Written in the forum", "posts": [{"text": "See `crates/store/src/pool.rs`, #668."}]}
        self.sync()
        find = forum_code.forum_code
        for ref in (self.commit[:7], self.commit, "crates/store/src/pool.rs", "pool.rs:3", "crates/store", "#668", "hya#668", "hya#12",
                    "https://github.com/chrono/hya/pull/668", str(self.repo / "crates/store/src/pool.rs")):
            self.assertIn("## Why does the lock fail?", find(ref), ref)
        self.assertIn("Written in the forum", find("pool.rs"))
        self.assertTrue(find("pool.rs", 1).startswith("2 threads, newest first, showing 1\n"))
        self.assertIn("linked: hya:" + self.commit[:12], find(self.commit))
        for ref in ("deadbeef12", "gone/x.rs", "ool.rs", "other#668", "crates/sto"):
            self.assertEqual("No results.", find(ref), ref)

    def test_mcp_protocol(self):
        env = {**os.environ, "AGENT_FORUM_CONFIG": str(self.dir / "none.json")}
        msgs = [{"id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18"}}, {"method": "notifications/initialized"},
                {"id": 2, "method": "tools/list"}, {"id": 3, "method": "tools/call", "params": {"name": "forum_code", "arguments": {"ref": "x"}}},
                {"id": 4, "method": "nope"}]
        out = subprocess.run([sys.executable, str(Path(__file__).with_name("forum_code.py"))], input="".join(json.dumps(m) + "\n" for m in msgs),
                             capture_output=True, text=True, env=env, timeout=20)
        r = {m["id"]: m for m in map(json.loads, out.stdout.splitlines())}
        self.assertEqual(sorted(r), [1, 2, 3, 4])
        self.assertEqual([t["name"] for t in r[2]["result"]["tools"]], ["forum_code"])
        self.assertTrue(r[3]["result"]["isError"])
        self.assertIn("error", r[4])


if __name__ == "__main__":
    unittest.main()
