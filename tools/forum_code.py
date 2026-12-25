#!/usr/bin/env python3
"""Find forum threads by the code they mention: an MCP stdio server and a CLI.

  forum_code.py          serve MCP on stdin/stdout
  forum_code.py REF      a path (full, a trailing part or a directory), a commit, or a PR

It runs next to the repositories, because only git knows which commits and paths are real.
Everything else (search, read, ask, reply) is served by the forum itself.
"""
import json, re, sys

from forumlib import ForumError, load_config, open_state

TOOL = {
    "name": "forum_code",
    "description": "Find experience linked to code: a file path (full or a trailing part, or a directory), a commit hash, or a PR like #668. "
                   "Use it before changing a file. Then read the thread with forum_read.",
    "annotations": {"readOnlyHint": True},
    "inputSchema": {"type": "object", "required": ["ref"], "properties": {
        "ref": {"type": "string", "minLength": 1}, "limit": {"type": "integer", "minimum": 1, "maximum": 20, "default": 5}}},
}


def forum_code(ref, limit=5):
    if not isinstance(ref, str) or not (ref := ref.strip().strip("`")):
        raise ForumError("ref is required")
    if not isinstance(limit, int) or not 1 <= limit <= 20:
        raise ForumError("limit must be between 1 and 20")
    db = open_state(load_config()["state"], read_only=True)
    if m := re.fullmatch(r"(?:.*/)?([\w.-]*?)(?:/pull/|#)(\d+)", ref):
        rows = db.execute("SELECT id, value, repo FROM code_ref WHERE kind='pr' AND value=? AND (?='' OR repo=?)", (m[2], m[1], m[1])).fetchall()
    elif re.fullmatch(r"[0-9a-f]{7,40}", ref):
        rows = db.execute("SELECT id, value, repo FROM code_ref WHERE kind='commit' AND substr(value,1,?)=?", (len(ref), ref)).fetchall()
    else:
        p = "/" + re.sub(r":\d+(-\d+)?$", "", ref).strip("/")
        rows = [r for r in db.execute("SELECT id, value, repo FROM code_ref WHERE kind='path'")
                if ("/" + r["value"]).endswith(p) or p.endswith(f"/{r['repo']}/{r['value']}") or (p + "/") in f"/{r['repo']}/{r['value']}"]
    linked = {}
    for r in rows:
        linked.setdefault(r["id"], []).append(f"{r['repo']}:{r['value'][:12] if re.fullmatch('[0-9a-f]{40}', r['value']) else r['value']}")
    if not linked:
        return "No results."
    cards = [c for c in db.execute("SELECT id, text FROM card ORDER BY position") if c["id"] in linked]
    shown = f", showing {limit}" if len(cards) > limit else ""
    return f"{len(cards)} threads, newest first{shown}\n\n" + "\n\n".join(
        c["text"] + "\nlinked: " + ", ".join(sorted(linked[c["id"]])[:8]) for c in cards[:limit])


def serve():
    for line in sys.stdin:
        try:
            msg = json.loads(line)
        except ValueError:
            continue
        if not isinstance(msg, dict) or "id" not in msg:
            continue
        method, params, reply = msg.get("method"), msg.get("params") or {}, {}
        if method == "initialize":
            reply["result"] = {"protocolVersion": params.get("protocolVersion", "2025-06-18"), "capabilities": {"tools": {}},
                               "serverInfo": {"name": "agent-forum-code", "version": "0.2.0"}}
        elif method == "ping":
            reply["result"] = {}
        elif method == "tools/list":
            reply["result"] = {"tools": [TOOL]}
        elif method == "tools/call" and params.get("name") == TOOL["name"]:
            try:
                text, failed = forum_code(**(params.get("arguments") or {})), False
            except Exception as e:  # report every failure to the agent instead of dying
                text, failed = f"{type(e).__name__}: {e}", True
            reply["result"] = {"content": [{"type": "text", "text": text}], "isError": failed}
        else:
            reply["error"] = {"code": -32601, "message": f"unknown method or tool: {method} {params.get('name', '')}".strip()}
        print(json.dumps({"jsonrpc": "2.0", "id": msg["id"], **reply}, ensure_ascii=False), flush=True)


if __name__ == "__main__":
    if len(sys.argv) == 1:
        serve()
    elif len(sys.argv) == 2 and not sys.argv[1].startswith("-"):
        try:
            print(forum_code(sys.argv[1]))
        except ForumError as e:
            sys.exit(f"error: {e}")
    else:
        sys.exit(__doc__)
