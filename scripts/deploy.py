"""Release the tested main build through two restricted SSH commands."""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

REPO = "core607/poketto-go"
APP = "poketto-linux-amd64.tar.gz"
SERVICE = "sandcrab-linux-x86_64.zip"
NODES = ("PRIMARY", "SECONDARY")


def api(path):
    return json.loads(subprocess.check_output(["gh", "api", f"repos/{REPO}/{path}"]))


def require_current(sha):
    if api("git/ref/heads/main")["object"]["sha"] != sha:
        raise SystemExit("The candidate is no longer the current main commit")


def check_run(run_id, sha):
    run = api(f"actions/runs/{run_id}")
    if not (str(run["id"]) == run_id and run["path"] == ".github/workflows/check.yml"
            and run["repository"]["full_name"] == run["head_repository"]["full_name"] == REPO
            and run["event"] == "push" and run["head_branch"] == "main"
            and run["head_sha"] == sha and run["status"] == "completed"
            and run["conclusion"] == "success"):
        raise SystemExit("Expected a successful Quality checks push to main at this revision")
    require_current(sha)


def pins():
    version, = re.findall(r"(?m)^\s*github\.com/core607/sandcrab/sdk/go v(\d+\.\d+\.\d+)$",
                          Path("go.mod").read_text())
    native = Path(".github/workflows/sandcrab.yml").read_text()
    digest, = re.findall(r"(?m)^\s*SHA256: ([0-9a-f]{64})$", native)
    url = f"https://github.com/core607/sandcrab/releases/download/v{version}/{SERVICE}"
    if url not in native.split():
        raise SystemExit("Sandcrab SDK and tested service versions differ")
    return version, digest


def verify(folder):
    version, expected = pins()
    app = (folder / APP).read_bytes()
    service = (folder / SERVICE).read_bytes()
    digest = hashlib.sha256(app).hexdigest()
    if (folder / (APP + ".sha256")).read_text().strip() != f"{digest} *{APP}":
        raise SystemExit("Invalid Poketto package checksum")
    if hashlib.sha256(service).hexdigest() != expected:
        raise SystemExit("Invalid Sandcrab package checksum")
    return f"{digest} {expected} {version} {len(app)} {len(service)}", app + service


def prepare(folder, run_id, sha):
    check_run(run_id, sha)
    version, _ = pins()
    folder.mkdir(mode=0o700)
    subprocess.run(["gh", "run", "download", run_id, "--repo", REPO,
                    "--name", f"poketto-linux-amd64-{sha}", "--dir", folder], check=True)
    subprocess.run(["gh", "release", "download", f"v{version}", "--repo", "core607/sandcrab",
                    "--pattern", SERVICE, "--dir", folder], check=True)
    verify(folder)


def connection(folder, node):
    target = os.environ.pop(node + "_TARGET")
    if not re.fullmatch(r"[a-zA-Z0-9_][a-zA-Z0-9_.-]*@[a-zA-Z0-9][a-zA-Z0-9.-]*", target):
        raise SystemExit(f"Invalid {node} SSH target")
    key, hosts = folder / (node + ".key"), folder / (node + ".hosts")
    for path, suffix in ((key, "_SSH_KEY"), (hosts, "_HOST_KEY")):
        value = os.environ.pop(node + suffix).strip()
        if not value:
            raise SystemExit(f"Missing {node}{suffix}")
        path.write_text(value + "\n")
        path.chmod(0o600)
    return ["ssh", "-T", "-F", "/dev/null", "-i", key, "-o", "BatchMode=yes",
            "-o", "IdentitiesOnly=yes", "-o", "StrictHostKeyChecking=yes",
            "-o", "GlobalKnownHostsFile=/dev/null", "-o", f"UserKnownHostsFile={hosts}",
            "-o", "ConnectTimeout=30", "-o", "ConnectionAttempts=3",
            "-o", "ServerAliveInterval=30", "-o", "ServerAliveCountMax=10", target]


def rollout(remote, sha, stage, data):
    for node in NODES:
        remote(node, stage, data)
    require_current(sha)
    try:
        remote("PRIMARY", f"quiesce {sha}")
        remote("SECONDARY", f"activate {sha}")
        remote("PRIMARY", f"activate {sha}")
    except (RuntimeError, KeyboardInterrupt):
        for node in reversed(NODES):
            try:
                remote(node, f"rollback {sha}")
            except RuntimeError:
                print(f"::error::Check {node} recovery on the host before retrying")
        raise


def activate(folder, run_id, sha):
    metadata, data = verify(folder)
    with tempfile.TemporaryDirectory() as work:
        commands = {node: connection(Path(work), node) for node in NODES}
        check_run(run_id, sha)

        def remote(node, command, payload=b""):
            action = command.split()[0]
            print(f"{node} {action}", flush=True)
            try:
                result = subprocess.run([*commands[node], command], input=payload,
                                        env={"PATH": os.environ["PATH"]},
                                        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                                        timeout=2100 if action == "quiesce" else 600)
            except (OSError, subprocess.TimeoutExpired):
                raise RuntimeError(f"{node} {action} interrupted") from None
            if result.returncode:
                raise RuntimeError(f"{node} {action} exited with status {result.returncode}")

        rollout(remote, sha, f"stage {sha} {run_id} {metadata}", data)


if __name__ == "__main__":
    run, revision = os.environ["QUALITY_RUN"], os.environ["GITHUB_SHA"]
    if not re.fullmatch(r"[1-9][0-9]{0,19}", run) or not re.fullmatch(r"[0-9a-f]{40}", revision):
        sys.exit("Invalid quality run or commit")
    if os.environ["GITHUB_REPOSITORY"] != REPO or os.environ["GITHUB_REF"] != "refs/heads/main":
        sys.exit("Only main can deploy")
    command = {"prepare": prepare, "activate": activate}[sys.argv[1]]
    command(Path(os.environ["RUNNER_TEMP"]) / "pilot-release", run, revision)
