"""Read the tested x86-64 service pin as data and match the Go SDK."""
import argparse
import hashlib
from pathlib import Path
import re
import subprocess

ROOT = Path(__file__).resolve().parents[1]
SERVICE = "sandcrab-linux-x86_64.zip"


def pins(root=ROOT):
    path = root / ".github/ci/sandcrab-release.txt"
    if path.is_symlink() or not path.is_file():
        raise SystemExit("Expected a regular Sandcrab release file")
    match = re.fullmatch(
        rb"VERSION=((?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*)){2})\nSHA256=([0-9a-f]{64})\n",
        path.read_bytes(),
    )
    if not match:
        raise SystemExit("Expected exactly VERSION=x.y.z and SHA256=<64 lowercase hex digits> with LF endings")
    version, digest = (field.decode("ascii") for field in match.groups())
    module = (root / "go.mod").read_text(encoding="utf-8")
    sdk = re.findall(r"(?m)^[ \t]*(?:(?:require|replace)[ \t]+)?github\.com/core607/sandcrab/sdk/go[ \t]+(.+)$",
                     module)
    if [ref.strip() for ref in sdk] != ["v" + version]:
        raise SystemExit("Expected one matching Sandcrab SDK dependency without a replacement")
    return version, digest


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="Print the pinned Sandcrab SHA-256.")
    parser.add_argument("--download", type=Path, help="Download and verify the archive first")
    archive = parser.parse_args().download
    version, digest = pins()
    if archive:
        url = f"https://github.com/core607/sandcrab/releases/download/v{version}/{SERVICE}"
        subprocess.run(["curl", "--fail", "--silent", "--show-error", "--location", "--retry", "3",
                        "--proto", "=https", "--proto-redir", "=https", "--output", archive, url], check=True)
        if hashlib.sha256(archive.read_bytes()).hexdigest() != digest:
            raise SystemExit("Invalid Sandcrab package checksum")
    print(digest)
