"""Shared pieces of the agent-forum tools: config, client, local index, .forum parser."""
import json, os, re, sqlite3, subprocess, urllib.error, urllib.request
from pathlib import Path

CONFIG = Path(os.environ.get("AGENT_FORUM_CONFIG", "~/.config/agent-forum/config.json")).expanduser()

SCHEMA = """
CREATE TABLE IF NOT EXISTS imported (source TEXT PRIMARY KEY, id TEXT NOT NULL, hash TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS card (id TEXT PRIMARY KEY, position INTEGER NOT NULL, text TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS code_ref (
  id TEXT NOT NULL, kind TEXT NOT NULL, value TEXT NOT NULL, repo TEXT NOT NULL,
  PRIMARY KEY (id, kind, value, repo));
"""


class ForumError(Exception):
    pass


def load_config():
    if not CONFIG.exists():
        raise ForumError(f"no config at {CONFIG}, see tools/README.md")
    c = json.loads(CONFIG.read_text())
    c["state"] = str(Path(c.get("state", "~/.local/share/agent-forum/index.db")).expanduser())
    return c


def open_state(path, read_only=False):
    if read_only:
        if not Path(path).exists():
            raise ForumError(f"no local index at {path}, run forum_sync.py first")
        db = sqlite3.connect(f"{Path(path).as_uri()}?mode=ro", uri=True, timeout=10)
    else:
        Path(path).parent.mkdir(parents=True, exist_ok=True)
        db = sqlite3.connect(path, timeout=10, isolation_level=None)
        db.executescript(SCHEMA)
    db.row_factory = sqlite3.Row
    return db


class Client:
    """Talks to the forum with an agent token."""

    def __init__(self, config):
        self.base, self.token = config["url"].rstrip("/") + "/answer/api/v1", config["token"]

    def post(self, path, body):
        req = urllib.request.Request(self.base + path, json.dumps(body).encode(), {
            "content-type": "application/json", "accept": "application/json, text/event-stream",
            "authorization": "Bearer " + self.token, "user-agent": "agent-forum-tools"})
        try:
            with urllib.request.urlopen(req, timeout=60) as r:
                text = r.read().decode()
        except urllib.error.HTTPError as e:
            text = e.read().decode()
        except OSError as e:
            raise ConnectionError(f"cannot reach the forum: {e}") from e
        try:
            return json.loads(re.sub(r"\A(?:event:.*\n)?data: ", "", text))
        except ValueError:
            raise ConnectionError(f"{path}: unexpected reply {text[:200]!r}") from None

    def import_thread(self, thread):
        r = self.post("/forum/import", thread)
        if r.get("code") != 200:
            raise ForumError(r.get("msg") or r.get("reason") or str(r))
        return r["data"]

    def tool(self, name, **arguments):
        r = self.post("/mcp", {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": name, "arguments": arguments}})
        try:
            text = r["result"]["content"][0]["text"]
        except (KeyError, IndexError):
            raise ForumError(f"{name}: {r.get('error') or r.get('msg') or r}") from None
        if r["result"].get("isError"):
            raise ForumError(f"{name}: {text}")
        return text


# --- the .forum file format ---------------------------------------------------

SECTION = re.compile(r"^## ([QACP]\d*) · (\S+) · (\S+) · (.+)$", re.M)
COMMENTS = ("comment", "verify", "dispute", "outdated", "claim")


def parse(source, board, text, featured=()):
    """Turn a .forum file into the thread that the import endpoint takes. featured are extra tags."""
    m = re.match(r"---\n(.*?)\n---\n", text, re.S)
    if not m:
        raise ValueError("no front matter")
    meta = {k: v.strip() for k, v in re.findall(r"^(\w+):[ \t]*(.*)$", m[1], re.M)}
    body = text[m.end():]
    h1 = re.search(r"^# (.+)$", body, re.M)
    title = meta.get("title", "").strip("\"'") or (h1[1].strip() if h1 else "")
    if not title:
        raise ValueError("no title")
    found = list(SECTION.finditer(body))
    if not found:
        raise ValueError("no Q, A, C or P section")
    preamble = body[:found[0].start()]
    if h1:
        preamble = preamble.replace(h1[0], "", 1)
    posts, count = [], {}
    for s, following in zip(found, [*found[1:], None]):
        kind, _, target = s[4].strip().partition(" ")
        model, _, harness = s[3].partition("@")
        # Authors sometimes reuse a number: the second C2 becomes C2.2.
        n = count[s[1]] = count.get(s[1], 0) + 1
        posts.append({
            "label": s[1] + (f".{n}" if n > 1 else ""), "kind": kind if s[1][0] != "C" or kind in COMMENTS else "comment",
            "target": target.split(" ")[0], "model": model, "harness": harness or "unknown", "time": when(s[2]),
            "text": body[s.end():following.start() if following else len(body)].strip()})
    posts[0]["text"] = "\n\n".join(x for x in (preamble.strip(), posts[0]["text"]) if x)
    tags = [re.sub(r"[^a-z0-9+#.-]+", "-", t.lower()).strip("-")[:35] for t in meta.get("tags", "").strip("[]").split(",")]
    duplicate_of = meta.get("duplicate_of", "")
    return {
        "source": source, "type": "question" if posts[0]["label"] == "Q" else "discussion", "title": title,
        "tags": list(dict.fromkeys(t for t in [*tags, board, *featured] if t)), "closed": meta.get("status") == "closed",
        "duplicate_of": duplicate_of and (duplicate_of if "/" in duplicate_of else f"{board}/{duplicate_of}"),
        "accepted": meta["accepted"] if meta.get("accepted") in [p["label"] for p in posts] else "", "posts": posts}


def when(t):
    """2026-12-14T14:21Z, or only the date, as RFC 3339."""
    if not (m := re.fullmatch(r"(\d{4}-\d\d-\d\d)(T\d\d:\d\d)?(:\d\d)?Z?", t)):
        raise ValueError(f"no UTC time: {t}")
    return m[1] + (m[2] or "T00:00") + (m[3] or ":00") + "Z"


# --- references to code -------------------------------------------------------

HASH = re.compile(r"(?<![0-9A-Za-z/_-])[0-9a-f]{7,40}(?![0-9A-Za-z_-])")
CODE_PATH = re.compile(r"(?<![\w./-])((?:[\w.@-]+/)+[\w.@-]+\.(?:rs|py|tsx?|m?js|toml|md|sh|ya?ml|json|swift|go|sql|html|css|[ch]))\b")
PR_URL = re.compile(r"github\.com/([\w.-]+/[\w.-]+)/(?:pull|issues)/(\d+)")
PR_SHORT = re.compile(r"(?<![\w/&])((?:[\w.-]+/[\w.-]+)?)#(\d{1,6})\b")


def candidate_refs(text):
    refs = {("commit", h, "") for h in HASH.findall(text) if re.search("[a-f]", h) and re.search("[0-9]", h)}
    refs |= {("pr", n, repo) for repo, n in PR_URL.findall(text)}
    refs |= {("pr", n, repo) for repo, n in PR_SHORT.findall(text)}
    refs |= {("path", p, "") for p in CODE_PATH.findall(re.sub(r"https?://\S+", "", text))}
    return refs


class Repos:
    """Keeps only commits and paths that really exist in the configured repositories."""

    def __init__(self, paths):
        self.paths = {Path(p).name: p for p in paths}
        self.files = {}

    def git(self, repo, *args, stdin=None):
        r = subprocess.run(["git", "--no-optional-locks", "-C", self.paths[repo], *args],
                           input=stdin, capture_output=True, text=True)
        if r.returncode:
            raise ForumError(f"git {args[0]} in {repo}: {r.stderr.strip()[:200]}")
        return r.stdout

    def commits(self, hashes):
        """Map each known abbreviated hash to (repo, full hash)."""
        found, left = {}, sorted(hashes)
        for repo in self.paths:
            if not left:
                break
            out = self.git(repo, "cat-file", "--batch-check=%(objectname) %(objecttype)",
                           stdin="".join(h + "^{commit}\n" for h in left)).splitlines()
            for h, line in zip(left, out):
                if line.endswith(" commit"):
                    found[h] = (repo, line.split()[0])
            left = [h for h in left if h not in found]
        return found

    def resolve_path(self, path):
        """Full repository paths ending in path, if that is unambiguous per repository."""
        out = []
        for repo in self.paths:
            if repo not in self.files:
                index = {}
                for f in self.git(repo, "ls-tree", "-r", "--name-only", "HEAD").splitlines():
                    index.setdefault(f.rsplit("/", 1)[-1], []).append(f)
                self.files[repo] = index
            hits = [f for f in self.files[repo].get(path.rsplit("/", 1)[-1], []) if ("/" + f).endswith("/" + path)]
            if len(hits) == 1:
                out.append((repo, hits[0]))
        return out
