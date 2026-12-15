"""A two-call agent trial. Default to a deterministic client and a disposable local pilot."""
from contextlib import contextmanager
import html
import http.client
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import sys
import tempfile
from urllib.parse import urlencode

from deepseek import complete, paid_main, require


@contextmanager
def pilot():
    # The server and PostgreSQL tools never inherit provider or GitHub credentials.
    env = {key: os.environ[key] for key in ("PATH", "SYSTEMROOT", "TEMP", "TMP", "PGPASSWORD")
           if key in os.environ}
    port, user = int(os.environ["PGPORT"]), os.environ["PGUSER"]
    require(0 < port < 65536 and re.fullmatch("[a-zA-Z0-9_]+", user))
    env.update(PGHOST="127.0.0.1", PGPORT=str(port), PGUSER=user)
    db = "poketto_eval_" + secrets.token_hex(12)
    binary = Path("bin/poketto-eval.exe" if os.name == "nt" else "bin/poketto-eval")
    subprocess.run(["createdb", db], check=True, env=env, capture_output=True)
    try:
        with tempfile.TemporaryDirectory() as root:
            server_env = dict(env, DATABASE_URL=f"postgres://{user}@127.0.0.1:{port}/{db}?sslmode=disable",
                              POKETTO_ADDR="127.0.0.1:0", POKETTO_DATA_DIR=root)
            with subprocess.Popen([binary], env=server_env, stderr=subprocess.PIPE, stdout=subprocess.DEVNULL) as p:
                try:
                    address = re.search(rb"Poketto http://127\.0\.0\.1:(\d+)", p.stderr.readline())
                    require(address and p.poll() is None)
                    yield int(address[1])
                finally:
                    p.terminate()
                    try:
                        p.wait(timeout=12)
                    except subprocess.TimeoutExpired:
                        p.kill()
    finally:
        subprocess.run(["dropdb", db], check=True, env=env, capture_output=True)


class Local:
    def __init__(self, port):
        self.port = port
        self.cookie = ""
        self.seq = 0

    def request(self, path, status=200, body=None, headers=None, *, location=None, optional=False):
        conn = http.client.HTTPConnection("127.0.0.1", self.port, timeout=8)
        try:
            conn.request("GET" if body is None else "POST", path, body, headers or {"Cookie": self.cookie})
            response = conn.getresponse()
            if optional and response.status == 404:
                return None
            require(response.status == status)
            if location is not None:
                require(response.getheader("Location") == location)
            if cookie := response.getheader("Set-Cookie"):
                self.cookie = cookie.split(";", 1)[0]
            data = response.read(262145)
            require(len(data) <= 262144)
            return data.decode()
        finally:
            conn.close()

    def form(self, page, action, status=303, **fields):
        fields["csrf"] = re.search(r'name="csrf" value="([a-f0-9]+)"', page)[1]
        return self.request(action, status, urlencode(fields), {
            "Origin": f"http://127.0.0.1:{self.port}", "Cookie": self.cookie,
            "Content-Type": "application/x-www-form-urlencoded",
        })

    def register(self):
        self.form(self.request("/register"), "/register", username="Trial", password=secrets.token_hex(18))
        self.form(self.request("/steam"), "/steam/demo")
        page = self.request("/agents")
        key = self.form(page, "/agents/issue", 201, name="trial", steam="on", read="on", write="on",
                        link=re.search(r'name="link" value="([^"]+)"', page)[1])
        self.token = re.search(r"pkt_[0-9a-f]{64}", key)[0]

    def rpc(self, method, **params):
        self.seq += 1
        headers = {"Authorization": "Bearer " + self.token, "Content-Type": "application/json",
                   "Accept": "application/json, text/event-stream"}
        if method != "initialize":
            headers["MCP-Protocol-Version"] = "2025-11-25"
        notification = method == "notifications/initialized"
        payload = {"jsonrpc": "2.0", "method": method, "params": params}
        if not notification:
            payload["id"] = self.seq
        response = self.request("/mcp", 202 if notification else 200, json.dumps(payload), headers)
        if not notification:
            result = json.loads(response)
            require(result["id"] == self.seq and not result["result"].get("isError"))
            return result["result"]

    def tools(self):
        hello = self.rpc("initialize", protocolVersion="2025-11-25", capabilities={},
                         clientInfo={"name": "poketto-evaluation", "version": "1"})
        require(hello["protocolVersion"] == "2025-11-25")
        self.rpc("notifications/initialized")
        tools = self.rpc("tools/list")["tools"]
        permitted = self.rpc("tools/call", name="access", arguments={})["structuredContent"]
        require(all(permitted[k] for k in ("read_notes", "write_notes", "steam")))
        require(permitted.get("read_images", False) is False)
        require(not any(permitted[k] for k in ("execute", "prepare_showcase", "profile_draft")))
        return [{"type": "function", "function": {"name": t["name"], "description": t["description"],
                                                  "parameters": t["inputSchema"]}}
                for t in tools if t["name"] in {"showcase", "notebook"}]


TASK = ("Use exactly one tool per response. First call showcase with action library. "
        "Then call notebook with action save to create a private note titled Recent. "
        "Use only the exact name of the game with the most recent_minutes as the full body. "
        "Omit all other fields. No hours, IDs, explanations or publication.")


def evaluate(client, model):
    tools = client.tools()
    require({t["function"]["name"] for t in tools} == {"showcase", "notebook"})
    messages = [{"role": "user", "content": TASK}]
    for name in ("showcase", "notebook"):
        reply = model(messages, tools)
        call, = reply["tool_calls"]
        require(call["type"] == "function" and call["function"]["name"] == name)
        args = json.loads(call["function"]["arguments"])
        if name == "showcase":
            require(args == {"action": "library"})
        else:
            require(set(args) == {"action", "title", "body"} and args["action"] == "save")
            require(all(isinstance(v, str) and len(v) <= 128 for v in args.values()))
        result = client.rpc("tools/call", name=name, arguments=args)["structuredContent"]
        if name == "showcase":
            library = result["library"]
            require(library["demo"] is True and library["total"] == len(library["games"]))
            games = [{"name": g["name"], "recent_minutes": g["recent_minutes"]} for g in library["games"]]
            best = max(games, key=lambda g: g["recent_minutes"] or 0)["name"]
            messages.append({"role": "assistant", "tool_calls": [call], "content": ""})
            messages.append({"role": "tool", "tool_call_id": call["id"], "content": json.dumps(games, ensure_ascii=False)})

    # Read independently through the owner's browser session, ignoring the tool's claimed ID.
    note, = set(re.findall(r'href="(/notes/[a-f0-9]{32})"', client.request("/")))
    page = client.request(note)
    require(re.search(r'name="title"[^>]+value="Recent"', page))
    body = re.search(r'<textarea[^>]+name="body"[^>]*>\n?(.*?)</textarea>', page, re.S)[1]
    require(html.unescape(body) == best)
    verify_guest(Local(client.port), note, best)


def verify_guest(guest, note, best):
    redirect = guest.request(note, 303, location="/login")
    discovery = guest.request("/discover")
    for page in (redirect, discovery):
        require("Recent" not in page and best not in html.unescape(page) and note not in page)
    # Older pilots provide only the server-rendered discovery page.
    feed = guest.request("/api/feed", optional=True)
    if feed is not None:
        require(json.loads(feed)["items"] == [])


def scripted(messages, tools):
    if len(messages) == 1:
        name, args = "showcase", {"action": "library"}
    else:
        name, args = "notebook", {"action": "save", "title": "Recent", "body": "日落铁路"}
    return {"tool_calls": [{"id": "trial", "type": "function",
                            "function": {"name": name, "arguments": json.dumps(args)}}]}


def run(model):
    with pilot() as port:
        client = Local(port)
        client.register()
        evaluate(client, model)
    print("Verified demo library selection, private note content and guest isolation.")


if __name__ == "__main__":
    if sys.argv[1:] == ["--paid"]:
        paid_main(lambda: run(complete))
    elif len(sys.argv) == 1:
        run(scripted)
    else:
        sys.exit("Expected no arguments for rehearsal or --paid in trusted Actions.")
