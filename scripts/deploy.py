"""Release the tested main build through two restricted SSH commands."""
import hashlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tarfile
import tempfile
import zipfile

from sandcrab_release import SERVICE, pins

REPO = "core607/poketto-go"
APP = "poketto-linux-amd64.tar.gz"
TOOL = "poketto-tools"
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


def artifacts(run_id, sha):
    result = api(f"actions/runs/{run_id}/artifacts?per_page=100")
    packages = {}
    for filename, prefix in (("artifact.zip", "poketto"), ("tools.zip", TOOL)):
        entries = [item for item in result["artifacts"] if item["name"] == f"{prefix}-linux-amd64-{sha}"]
        if result["total_count"] > 100 or len(entries) != 1:
            raise SystemExit(f"Expected one matching {prefix} build artifact")
        item = entries[0]
        source = item["workflow_run"]
        if (item["expired"] or str(source["id"]) != run_id or source["head_sha"] != sha
                or source["head_branch"] != "main" or source["repository_id"] != source["head_repository_id"]):
            raise SystemExit(f"Expired or unrelated {prefix} build artifact")
        packages[filename] = item
    return packages


def verify(folder, packages):
    version, expected = pins()
    service = (folder / SERVICE).read_bytes()
    if hashlib.sha256(service).hexdigest() != expected:
        raise SystemExit("Invalid Sandcrab package checksum")

    def checked(filename):
        item = packages[filename]
        data = (folder / filename).read_bytes()
        digest = hashlib.sha256(data).hexdigest()
        if len(data) != item["size_in_bytes"] or item["digest"] != "sha256:" + digest:
            raise SystemExit(f"Invalid {filename} size or digest")
        return f"{digest} {expected} {version} {len(data)} {len(service)}", data

    primary, app = checked("artifact.zip")
    secondary, tools = checked("tools.zip")
    with zipfile.ZipFile(io.BytesIO(app)) as archive:
        if sorted(archive.namelist()) != [APP, APP + ".sha256"]:
            raise SystemExit("Unexpected Poketto artifact contents")
        package = archive.read(APP)
        checksum = hashlib.sha256(package).hexdigest()
        if archive.read(APP + ".sha256").decode().strip() != f"{checksum} *{APP}":
            raise SystemExit("Invalid Poketto package checksum")
    with zipfile.ZipFile(io.BytesIO(tools)) as archive, tarfile.open(fileobj=io.BytesIO(package), mode="r:gz") as tar:
        if archive.namelist() != [TOOL] or not tar.getmember(TOOL).isfile():
            raise SystemExit("Unexpected execution tool package")
        if archive.read(TOOL) != tar.extractfile(TOOL).read():
            raise SystemExit("Execution tool differs from the tested application package")
    return {"stage": (primary, app + service), "cached": (secondary, tools), "tools": (secondary, tools + service)}


def prepare(folder, run_id, sha):
    check_run(run_id, sha)
    version, _ = pins()
    packages = artifacts(run_id, sha)
    folder.mkdir(mode=0o700)
    # Preserve GitHub's outer ZIP so each receiver can verify its digest independently.
    for filename, item in packages.items():
        with (folder / filename).open("xb") as output:
            subprocess.run(["gh", "api", f"repos/{REPO}/actions/artifacts/{item['id']}/zip"],
                           stdout=output, check=True)
    subprocess.run(["gh", "release", "download", f"v{version}", "--repo", "core607/sandcrab",
                    "--pattern", SERVICE, "--dir", folder], check=True)
    verify(folder, packages)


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


def rollout(remote, sha, run_id, stages):
    def stage(node, mode):
        header, payload = stages[mode]
        remote(node, f"{mode} {sha} {run_id} {header}", payload)

    stage("PRIMARY", "stage")
    try:
        stage("SECONDARY", "cached")
    except RuntimeError:
        # Staging has no live effects. Retry with the service archive before stopping traffic.
        stage("SECONDARY", "tools")
    require_current(sha)
    finalizing = False
    try:
        remote("PRIMARY", f"quiesce {sha}")
        remote("SECONDARY", f"activate {sha}")
        finalizing = True
        remote("PRIMARY", f"activate {sha}")
    except (RuntimeError, KeyboardInterrupt):
        if finalizing:
            # A lost reply can follow admission. Never discard writes or roll back one live node.
            state = remote("PRIMARY", f"status {sha}")
            if state in (b"admitted", b"admitted\n"):
                print("The primary confirmed admission after the interrupted reply")
                return
            if state not in (b"withheld", b"withheld\n"):
                raise RuntimeError("Unknown admission state. Inspect both hosts before recovery")
        for node in reversed(NODES):
            try:
                remote(node, f"rollback {sha}")
            except RuntimeError:
                print(f"::error::Check {node} recovery on the host before retrying")
        raise


def activate(folder, run_id, sha):
    with tempfile.TemporaryDirectory() as work:
        commands = {node: connection(Path(work), node) for node in NODES}
        check_run(run_id, sha)
        stages = verify(folder, artifacts(run_id, sha))

        def remote(node, command, payload=b""):
            action = command.split()[0]
            print(f"{node} {action}", flush=True)
            try:
                result = subprocess.run([*commands[node], command], input=payload,
                                        env={"PATH": os.environ["PATH"]},
                                        stdout=subprocess.PIPE if action == "status" else subprocess.DEVNULL,
                                        stderr=subprocess.DEVNULL,
                                        timeout={"quiesce": 2100, "cached": 1800, "tools": 1800}.get(action, 600))
            except (OSError, subprocess.TimeoutExpired):
                raise RuntimeError(f"{node} {action} interrupted") from None
            if result.returncode:
                raise RuntimeError(f"{node} {action} exited with status {result.returncode}")
            return result.stdout

        rollout(remote, sha, run_id, stages)


if __name__ == "__main__":
    run, revision = os.environ["QUALITY_RUN"], os.environ["GITHUB_SHA"]
    if not re.fullmatch(r"[1-9][0-9]{0,19}", run) or not re.fullmatch(r"[0-9a-f]{40}", revision):
        sys.exit("Invalid quality run or commit")
    if os.environ["GITHUB_REPOSITORY"] != REPO or os.environ["GITHUB_REF"] != "refs/heads/main":
        sys.exit("Only main can deploy")
    command = {"prepare": prepare, "activate": activate}[sys.argv[1]]
    command(Path(os.environ["RUNNER_TEMP"]) / "pilot-release", run, revision)
