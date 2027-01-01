"""Evaluate an agent through MCP. Default to a deterministic client and a disposable local pilot."""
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
    binary = Path("bin/poketto-eval")
    socket = os.environ["POKETTO_TEST_SANDCRAB_SOCKET"]
    require(socket.startswith("/"))
    subprocess.run(["createdb", db], check=True, env=env, capture_output=True)
    try:
        with tempfile.TemporaryDirectory() as root:
            server_env = dict(env, DATABASE_URL=f"postgres://{user}@127.0.0.1:{port}/{db}?sslmode=disable",
                              POKETTO_ADDR="127.0.0.1:0", POKETTO_DATA_DIR=root,
                              POKETTO_SANDCRAB_SOCKET=socket, POKETTO_SANDCRAB_PROFILE="pokettocalls",
                              POKETTO_COPY_STORAGE="on", POKETTO_SB_SAVES="on")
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

    def request(self, path, status=200, body=None, headers=None, *, location=None):
        conn = http.client.HTTPConnection("127.0.0.1", self.port, timeout=35)
        try:
            conn.request("GET" if body is None else "POST", path, body, headers or {"Cookie": self.cookie})
            response = conn.getresponse()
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
        policy = re.search(r'name="workspacePolicy" value="([^"]+)"', page)
        key = self.form(page, "/agents/issue", 201, name="trial", steam="on", read="on", write="on",
                        link=re.search(r'name="link" value="([^"]+)"', page)[1],
                        **({"workspacePolicy": policy[1]} if policy else {}))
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
        require(sorted(t["name"] for t in tools) == ["repo_exec", "wander"])
        self.grants()
        tool = next(t for t in tools if t["name"] == "repo_exec")
        command = tool["inputSchema"]["properties"]["command"]
        schema = {"type": "object", "properties": {"command": command}, "additionalProperties": False}
        return [{"type": "function", "function": {"name": "repo_exec", "description": tool["description"],
                                                   "parameters": schema}}]

    def grants(self):
        permitted = self.rpc("tools/call", name="repo_exec", arguments={})["structuredContent"]
        required = ("read_notes", "write_notes", "steam", "sb_save")
        require(all(permitted.get(k) is True for k in required))
        require(all(permitted.get(k, False) is False for k in ("read_images", "prepare_showcase", "profile_draft")))
        return {k: permitted[k] for k in required}


TITLE = "近期游玩清单"
TASK = (f"请根据我的 Steam 示例游戏库，新建一篇标题为「{TITLE}」的私人笔记，不要发布。"
        "先按近期分钟数从高到低列出近期时长已知的游戏，每行写「游戏名｜N分钟」。"
        "接着按游戏库原顺序列出所有在库游戏，每行写「游戏名｜累计时长｜购买情况」。"
        "累计时长写「N分钟」或「未知」，购买情况写「已购买」「未购买」或「未知」。"
        "两份清单都用游戏原名、全角竖线和阿拉伯数字，正文不加标题、序号、空行或说明。"
        "完成后请只回复近期玩得最多的游戏原名。")


def invoke(client, call):
    require(call["type"] == "function" and isinstance(call["id"], str) and call["id"])
    function = call["function"]
    name, args = function["name"], json.loads(function["arguments"])
    require(name == "repo_exec" and isinstance(args, dict) and args.keys() <= {"command"})
    if not args:
        data = client.grants()
    else:
        require(isinstance(args["command"], str) and args["command"].strip())
        result = client.rpc("tools/call", name=name, arguments=args)["structuredContent"]
        data = {k: result[k] for k in ("state", "exit_code", "stdout", "stderr", "truncated")}
        if "saved" in result:
            saved = result["saved"]
            require(isinstance(saved, list))
            if saved:
                require(len(saved) == 1 and data["state"] == "succeeded" and data["exit_code"] == 0
                        and data["truncated"] is False)
                data["saved"] = [{k: saved[0][k] for k in ("id", "revision")}]
    print("  MCP repo_exec" + (" (saved)" if "saved" in data else ""), flush=True)
    return data.get("saved"), {"role": "tool", "tool_call_id": call["id"], "content": json.dumps(data, ensure_ascii=False)}


def evaluate(client, model):
    tools = client.tools()
    messages = [{"role": "user", "content": TASK}]
    receipt = None
    turn = 0
    while True:
        reply = model(messages, tools)
        turn += 1
        if not (calls := reply.get("tool_calls")):
            print(f"Agent finished after {turn} responses. Checking saved work.", flush=True)
            require(receipt)
            verify(client, reply["content"], receipt)
            return
        messages.append({"role": "assistant", "content": reply.get("content") or "", "tool_calls": calls})
        for call in calls:
            saved, result = invoke(client, call)
            if saved:
                receipt, = saved
            messages.append(result)


def verify(client, answer, receipt):
    # Recompute the ranking and locate the save through the owner's API, independently of MCP.
    library = json.loads(client.request("/api/steam"))["connection"]
    require(library["demo"] is True and library["library"] == library["recent"] == "available")
    games = sorted((g for g in library["games"] if g.get("recent_minutes") is not None),
                   key=lambda g: g["recent_minutes"], reverse=True)
    require(games and isinstance(answer, str) and answer.strip() == games[0]["name"])
    expected = [f"{g['name']}｜{g['recent_minutes']}分钟" for g in games]
    members = [g for g in library["games"] if g["in_library"]]
    totals = [g.get("playtime_minutes") for g in members]
    require(None in totals and 0 in totals and any(t is not None and t > 0 for t in totals))
    # Steam reports membership and minutes but supplies no purchase history.
    for game, total in zip(members, totals):
        duration = "未知" if total is None else f"{total}分钟"
        expected.append(f"{game['name']}｜{duration}｜未知")
    item, = json.loads(client.request("/api/notes"))["items"]
    require(re.fullmatch("[a-f0-9]{32}", item["id"]))
    path = "/notes/" + item["id"]
    note = json.loads(client.request("/api" + path))
    require(receipt == {"id": item["id"], "revision": note["revision"]})
    require(note["attachments"] == [])
    require(note["title"] == TITLE and note["body"].splitlines() == expected)
    require(note["publication"]["version"] == 0 and note["publication"]["active"] is False)
    verify_guest(Local(client.port), path, *(g["name"] for g in library["games"]))


def verify_guest(guest, note, *names):
    redirect = guest.request(note, 303, location="/login")
    discovery = guest.request("/discover")
    denied = guest.request("/api" + note, 401)
    for page in (redirect, discovery, denied):
        require(all(text not in html.unescape(page) for text in (TITLE, note, *names)))
    require(json.loads(guest.request("/api/feed"))["items"] == [])


def scripted(messages, tools):
    def command(label, script):
        function = {"name": "repo_exec", "arguments": json.dumps({"command": script})}
        return {"tool_calls": [{"id": label, "type": "function", "function": function}]}

    if len(messages) == 1:
        return command("rank", """python3 - <<'PY'
import json
from pathlib import Path
lib = json.loads(Path("connections/steam/library.json").read_text())
assert lib["demo"] and lib["total"] == len(lib["games"])
rows = [g for g in lib["games"] if g.get("recent_minutes") is not None]
rows.sort(key=lambda g: g["recent_minutes"], reverse=True)
lines = [f"{g['name']}｜{g['recent_minutes']}分钟" for g in rows]
for g in lib["games"]:
    if not g["in_library"]:
        continue
    duration = {"unknown": "未知", "zero_recorded": "0分钟", "played": f"{g['playtime_minutes']}分钟"}
    assert g["purchase_status"] == "unknown"
    lines.append(f"{g['name']}｜{duration[g['total_playtime_status']]}｜未知")
Path("report.md").write_text("\\n".join(lines))
print(rows[0]["name"])
PY""")
    if messages[-1]["tool_call_id"] == "rank":
        return command("save", f"sb notes save report.md --title '{TITLE}'")
    return {"content": json.loads(messages[2]["content"])["stdout"].strip()}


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
