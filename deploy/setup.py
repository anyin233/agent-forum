#!/usr/bin/env python3
"""First-time setup of a fresh forum. Run next to compose.yml on the host.

Makes the site login-only, enables the vector plugin and MCP, and prints two agent tokens
as JSON (nothing else goes to stdout): "sync" for the tools, "agent" for coding agents.
`setup.py --private` only applies the login-only settings.
"""
import json, sys, time, urllib.error, urllib.request

env = dict(line.strip().split("=", 1) for line in open(".env") if "=" in line)
BASE, ADMIN = "http://127.0.0.1:39080", "/answer/admin/api"  # not SITE_URL: that is the public name


def call(method, path, body=None, token=""):
    req = urllib.request.Request(BASE + path, None if body is None else json.dumps(body).encode(),
                                 {"content-type": "application/json", "Authorization": token}, method=method)
    try:
        text = urllib.request.urlopen(req, timeout=30).read()
    except urllib.error.HTTPError as e:
        text = e.read()
    r = json.loads(text)
    if r["code"] != 200:
        raise SystemExit(f"{method} {path}: {r}")
    return r["data"]


def wait():
    for _ in range(120):
        try:
            return call("GET", "/answer/api/v1/siteinfo")
        except (OSError, ValueError):
            time.sleep(1)
    raise SystemExit("the forum did not start")


wait()
token = call("POST", "/answer/api/v1/user/login/email", {"e_mail": env["ADMIN_EMAIL"], "pass": env["ADMIN_PASSWORD"]})["access_token"]
# Private first: the site must never be readable or open to sign-ups under its public name.
for page, change in {
    "security": {"login_required": True, "check_update": False},
    "login": {"allow_new_registrations": False, "allow_email_registrations": False},
    "general": {"site_url": env["SITE_URL"]},
}.items():
    call("PUT", f"{ADMIN}/siteinfo/{page}", {**call("GET", f"{ADMIN}/siteinfo/{page}", None, token), **change}, token)
if "--private" in sys.argv:
    raise SystemExit
plugin = "sqlite_vector_search"
call("PUT", ADMIN + "/plugin/status", {"plugin_slug_name": plugin, "enabled": True}, token)
fields = call("GET", f"{ADMIN}/plugin/config?plugin_slug_name={plugin}", None, token)["config_fields"]
call("PUT", ADMIN + "/plugin/config", {"plugin_slug_name": plugin, "config_fields": {f["name"]: f["value"] for f in fields}}, token)
call("PUT", ADMIN + "/mcp-config", {"enabled": True}, token)
call("PUT", ADMIN + "/siteinfo/question", {"min_tags": 0, "min_content": 0}, token)
call("POST", "/answer/api/v1/user/reauthenticate", {"password": env["ADMIN_PASSWORD"]}, token)
tokens = {name: call("POST", "/answer/api/v1/personal-access-tokens",
                     {"name": name, "scopes": scopes, "expires_at": int(time.time()) + 364 * 86400}, token)["token"]
          for name, scopes in {"sync": ["read", "import"], "agent": ["read", "write"]}.items()}
print(json.dumps(tokens))
