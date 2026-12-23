"""Check the reusable release job and run its packager on a disposable fixture."""

import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import tempfile
import unittest

import yaml

ROOT = Path(__file__).resolve().parents[1]
ARCHIVE = "poketto-linux-amd64.tar.gz"


class WebRelease(unittest.TestCase):
    def test_required_job(self):
        workflow = (ROOT / ".github/workflows/web.yml").read_text(encoding="utf-8")
        self.assertNotIn("secrets.", workflow)
        config = yaml.load(workflow, Loader=yaml.BaseLoader)
        self.assertEqual(config["permissions"], {"contents": "read"})
        self.assertIn("workflow_call", config["on"])
        job = config["jobs"]["web-release"]
        self.assertEqual(job["services"]["postgres"]["ports"], ["127.0.0.1:55467:5432"])
        for step in [job, *job["steps"]]:
            self.assertNotIn("if", step)
            self.assertNotIn("continue-on-error", step)
            if "uses" in step:
                self.assertRegex(step["uses"], r"^actions/[a-z-]+@[a-f0-9]{40}$")
        commands = "\n".join(s.get("run", "") for s in job["steps"])
        for check in ("go build -trimpath", "npm ci", "npm run check", "npm test",
                      "npm run build", "playwright install --with-deps chromium",
                      "bash scripts/package-web.sh", "bash scripts/test-web-release.sh"):
            self.assertIn(check, commands)
        smoke = (ROOT / "scripts/test-web-release.sh").read_text(encoding="utf-8")
        for command in ("inspect_poketto_db(", "playwright test", 'stats["expected"]'):
            self.assertIn(command, smoke)
        upload, tools = job["steps"][-2:]
        self.assertTrue(upload["uses"].startswith("actions/upload-artifact@"))
        options = upload["with"]
        self.assertEqual(options["name"], "poketto-linux-amd64-${{ github.sha }}")
        self.assertEqual(options["retention-days"], "3")
        self.assertEqual(options["if-no-files-found"], "error")
        self.assertEqual(options["path"].splitlines(), [
            "${{ runner.temp }}/release/" + ARCHIVE + suffix for suffix in ("", ".sha256")
        ])
        self.assertEqual(tools["uses"], upload["uses"])
        self.assertEqual(tools["with"], {
            "name": "poketto-tools-linux-amd64-${{ github.sha }}",
            "path": "${{ runner.temp }}/poketto-tools",
            "if-no-files-found": "error",
            "compression-level": "6",
            "retention-days": "3",
        })

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.web = self.root / "web"
        self.standalone = self.web / ".next/standalone"
        for relative in ("server.js", "package.json", "node_modules/next/package.json", ".next/BUILD_ID"):
            file = self.standalone / relative
            file.parent.mkdir(parents=True, exist_ok=True)
            file.write_text("runtime")
        for relative in ("public/art/frame.jpg", ".next/static/chunk.js", ".next/cache/build",
                         ".env", "test-results/example/trace.zip", "node_modules/.cache/test"):
            file = self.web / relative
            file.parent.mkdir(parents=True, exist_ok=True)
            file.write_text("fixture")
        binary = self.root / "poketto"
        binary.write_text("#!/bin/sh\nexit 0\n", encoding="ascii")
        binary.chmod(0o755)
        shutil.copyfile(binary, self.root / "poketto-tools")

    def package(self):
        bash = "bash"
        if os.name == "nt":
            bash = Path(shutil.which("git")).parents[1] / "bin/bash.exe"
        return subprocess.run(
            [bash, (ROOT / "scripts/package-web.sh").as_posix(), "poketto", "web", "release"],
            cwd=self.root, text=True, capture_output=True, timeout=30,
        )

    def test_public_runtime_only(self):
        result = self.package()
        self.assertEqual(result.returncode, 0, result.stderr)
        dist = self.root / "release"
        digest = hashlib.sha256((dist / ARCHIVE).read_bytes()).hexdigest()
        self.assertEqual((dist / (ARCHIVE + ".sha256")).read_text().strip(), digest + " *" + ARCHIVE)
        with tarfile.open(dist / ARCHIVE) as archive:
            self.assertEqual({f.name for f in archive if f.isfile()}, {
                "poketto", "poketto-tools", "web/server.js", "web/package.json", "web/node_modules/next/package.json",
                "web/.next/BUILD_ID", "web/.next/static/chunk.js", "web/public/art/frame.jpg",
            })
            self.assertTrue(archive.getmember("poketto").mode & 0o111)
            self.assertTrue(archive.getmember("poketto-tools").mode & 0o111)

    def test_reject_sensitive_traced_files(self):
        (self.standalone / ".next/.env.production").write_text("fixture")
        self.assertNotEqual(self.package().returncode, 0)
        self.assertFalse((self.root / "release" / ARCHIVE).exists())


if __name__ == "__main__":
    unittest.main(verbosity=2)
