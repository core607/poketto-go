"""Fixed destinations and per-request limits for optional, trusted Actions jobs."""
import http.client
import json
import os
import sys

REPO = "core607/poketto-go"
MAX_REQUEST = 32768


def require(condition):
    if not condition:
        raise ValueError("invalid evaluation input or result")


def paid_main(task):
    try:
        require(os.getenv("GITHUB_ACTIONS") == "true" and os.getenv("GITHUB_REF") == "refs/heads/main")
        require(os.getenv("GITHUB_REPOSITORY") == REPO and os.getenv("PAID_OPT_IN") == "true")
        require(os.getenv("DEEPSEEK_API_KEY"))
        task()
    except Exception as exc:
        # Never echo HTTP payloads, model output, subprocess arguments or credentials.
        sys.exit(f"Optional report failed ({type(exc).__name__}). Check opt-in, inputs and service availability.")


def encode_request(messages, tools=None):
    query = {"model": "deepseek-flash", "thinking": {"type": "disabled"}, "max_tokens": 768,
             "messages": messages, "stream": False}
    if tools:
        query["tools"] = tools
    return json.dumps(query, ensure_ascii=False).encode()


def complete(messages, tools=None):
    body = encode_request(messages, tools)
    require(len(body) <= MAX_REQUEST)
    conn = http.client.HTTPSConnection("api.deepseek.com", timeout=35)
    try:
        conn.request("POST", "/chat/completions", body, {
            "Content-Type": "application/json",
            "Authorization": "Bearer " + os.environ["DEEPSEEK_API_KEY"],
        })
        response = conn.getresponse()
        require(response.status == 200)
        data = response.read(65537)
        require(len(data) <= 65536)
        choice, = json.loads(data)["choices"]
        require(choice["finish_reason"] in ("tool_calls", "stop"))
        return choice["message"]
    finally:
        conn.close()
