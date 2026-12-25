#!/usr/bin/env python3
"""Import .forum boards into the forum and link all its threads to code. Boards are only read."""
import argparse, fcntl, hashlib, json, re, sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from forumlib import Client, ForumError, Repos, candidate_refs, load_config, open_state, parse

LINK = re.compile(r"\]\((?:\./)?(?:[^()\s]*/)?(20\d\d-\d\d-\d\d-[^()\s/#]+\.md)(?:#[^()\s]*)?\)")


def read_featured(text):
    """The tags of threads listed under Featured in an index.md: {file name: [knowledge or session]}."""
    tags, tag = {}, None
    for line in text.splitlines():
        if line.startswith("#"):
            tag = {"### Knowledge": "knowledge", "### Sessions": "session"}.get(line.strip())
        elif tag and (m := LINK.search(line)):
            tags.setdefault(m[1], []).append(tag)
    return tags


def read_boards(boards):
    """Parse every thread. A board that is not there is an error."""
    threads, problems = [], []
    for board, path in boards.items():
        if not (Path(path) / "index.md").is_file():
            raise ForumError(f"board {board!r} is not available at {path} (is the drive mounted?)")
        featured = read_featured((Path(path) / "index.md").read_text())
        for p in sorted(Path(path).glob("20*.md")):
            source = f"{board}/{p.name}"
            try:
                threads.append(parse(source, board, p.read_text(), featured.get(p.name, [])))
            except (ValueError, UnicodeDecodeError) as e:
                problems.append((source, str(e)))
    return sorted(threads, key=lambda t: (t["posts"][0]["time"], t["source"])), problems


def with_links(t, ids):
    """Point links between .forum files at the threads here."""
    by_name = {s.rsplit("/", 1)[-1]: i for s, i in ids.items()}
    link = lambda m: f"](/questions/{by_name[m[1]]})" if m[1] in by_name else m[0]
    return {**t, "posts": [{**p, "text": LINK.sub(link, p["text"])} for p in t["posts"]]}


def push(db, client, threads):
    """Import what changed. Returns the changed sources and {source: error}."""
    known = {r["source"]: (r["id"], r["hash"]) for r in db.execute("SELECT * FROM imported")}
    changed, failed = set(), {}
    # The second pass resolves links to threads that the first pass created.
    for t in threads + [t for t in threads if t["duplicate_of"] or any(LINK.search(p["text"]) for p in t["posts"])]:
        source = t["source"]
        if source in failed:
            continue
        ids = {s: i for s, (i, _) in known.items()}
        body = with_links(t, ids)
        digest = hashlib.sha256(json.dumps([body, ids.get(t["duplicate_of"])]).encode()).hexdigest()
        if source in known and known[source][1] == digest:
            continue
        try:
            r = client.import_thread(body)
        except ForumError as e:
            failed[source] = str(e)
            continue
        if r["changed"]:
            changed.add(source)
        known[source] = (r["id"], digest)
        db.execute("INSERT OR REPLACE INTO imported VALUES (?,?,?)", (source, r["id"], digest))
    return changed, failed


def index(db, client, repos):
    """Link every thread of the forum, also those written there, to the code it mentions."""
    cards, page, pages = [], 1, 1
    while page <= pages:
        text = client.tool("forum_list", section="newest", limit=20, page=page)
        m = re.match(r"\d+ threads, page \d+ of (\d+)", text)
        pages, page = int(m[1]) if m else 1, page + 1
        cards += [(re.search(r"^thread: (\d+)", c, re.M)[1], c.strip()) for c in re.split(r"^(?=## .+\nthread: \d+)", text, flags=re.M)[1:]]
    cards = list(dict(cards).items())  # a thread can move to the next page meanwhile
    with ThreadPoolExecutor(8) as pool:
        texts = list(pool.map(lambda c: client.tool("forum_read", thread=c[0]), cards))
    found = {i: candidate_refs(text) for (i, _), text in zip(cards, texts)}
    commits = repos.commits({v for refs in found.values() for k, v, _ in refs if k == "commit"})
    rows = set()
    for (i, card), text in zip(cards, texts):
        m = re.search(r"^source: ([^/\n]+)/", text, re.M)
        board = m[1] if m and m[1] in repos.paths else ""
        for kind, value, repo in found[i]:
            if kind == "commit" and value in commits:
                rows.add((i, kind, commits[value][1], commits[value][0]))
            elif kind == "path":
                rows.update((i, kind, full, r) for r, full in repos.resolve_path(value))
            elif kind == "pr":
                rows.add((i, kind, value, repo.rsplit("/", 1)[-1] or board))
    db.execute("BEGIN")
    db.execute("DELETE FROM card")
    db.execute("DELETE FROM code_ref")
    db.executemany("INSERT INTO card VALUES (?,?,?)", [(i, n, c) for n, (i, c) in enumerate(cards)])
    db.executemany("INSERT INTO code_ref VALUES (?,?,?,?)", sorted(rows))
    db.execute("COMMIT")
    return cards, rows


def sync(config, client, say=print):
    threads, problems = read_boards(config["boards"])
    db = open_state(config["state"])
    try:
        changed, failed = push(db, client, threads)
        cards, rows = index(db, client, Repos(config.get("repos", [])))
        gone = sorted({r["source"] for r in db.execute("SELECT source FROM imported")} - {t["source"] for t in threads} - {s for s, _ in problems})
    finally:
        db.close()
    say(f"{len(threads)} threads on the boards: {len(changed)} changed, {len(failed)} failed")
    kinds = {k: sum(r[1] == k for r in rows) for k in ("commit", "path", "pr")}
    say(f"{len(cards)} threads in the forum mention {kinds['commit']} commits, {kinds['path']} paths and {kinds['pr']} PRs")
    for source in gone:
        say(f"no longer on its board, kept in the forum: {source}")
    for source, why in [*problems, *failed.items()]:
        say(f"SKIPPED {source}: {why}")
    return not problems and not failed


def main():
    a = argparse.ArgumentParser(description=__doc__)
    a.add_argument("--check", action="store_true", help="only parse the boards, contact nothing")
    args = a.parse_args()
    c = load_config()
    if args.check:
        threads, problems = read_boards(c["boards"])
        print(f"{len(threads)} threads parsed")
        for source, why in problems:
            print(f"PROBLEM {source}: {why}")
        return not problems
    Path(c["state"]).parent.mkdir(parents=True, exist_ok=True)
    with open(c["state"] + ".lock", "w") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise ForumError("another sync is running") from None
        return sync(c, Client(c))


if __name__ == "__main__":
    try:
        sys.exit(0 if main() else 1)
    except (ForumError, ConnectionError) as e:
        sys.exit(f"error: {e}")
