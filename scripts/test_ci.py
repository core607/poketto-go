"""Exercise the real merge condition and check that all required jobs reach it."""
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import unittest
from unittest.mock import patch
import zipfile

import yaml

import check_go_tests
import deploy
import sandcrab_release

WORKFLOWS = Path(__file__).resolve().parents[1] / ".github/workflows"


def workflow(name):
    return yaml.load((WORKFLOWS / name).read_text(encoding="utf-8"), Loader=yaml.BaseLoader)


class QualityChecks(unittest.TestCase):
    def test_release_pilot_uses_the_callers_database(self):
        job = workflow("sandcrab.yml")["jobs"]["native-release"]
        env = job["env"]
        endpoint = "127.0.0.1:" + env["PGPORT"]
        self.assertIn(endpoint + ":5432", job["services"]["postgres"]["ports"])
        self.assertIn(f'://{env["PGUSER"]}@{endpoint}/', env["POKETTO_TEST_DATABASE_URL"])
        consumer = (WORKFLOWS.parent / "ci/sandcrab-release-check.sh").read_text(encoding="utf-8")
        self.assertIn("digest=$(python3 scripts/sandcrab_release.py)", consumer)
        self.assertIn('export PGPORT="${port##*:}" PGUSER=postgres', consumer)
        shared = (WORKFLOWS.parents[1] / "scripts/test-sandcrab-release.sh").read_text(encoding="utf-8")
        self.assertNotRegex(shared, r"\bPG(PORT|USER)=")

    def test_database_jobs_use_the_same_postgres_17_digest(self):
        images = []
        for path in WORKFLOWS.glob("*.yml"):
            for job in workflow(path.name)["jobs"].values():
                service = job.get("services", {}).get("postgres")
                if service:
                    images.append(service["image"])
        image = workflow("recovery.yml")["jobs"]["restore"]["container"]
        self.assertRegex(image, r"^public\.ecr\.aws/docker/library/postgres:17@sha256:[a-f0-9]{64}$")
        self.assertEqual(set(images), {image})

    def test_pr_size_uses_both_event_revisions(self):
        steps = workflow("check.yml")["jobs"]["check"]["steps"]
        checkout, = (s for s in steps if s.get("uses", "").startswith("actions/checkout@"))
        self.assertIn("github.event_name == 'pull_request' && '0'", checkout["with"]["fetch-depth"])
        size, = (s for s in steps if "scripts/check_pr_size.py" in s.get("run", ""))
        self.assertEqual(size["env"]["PR_BASE"], "${{ github.event.pull_request.base.sha }}")
        self.assertEqual(size["env"]["PR_HEAD"], "${{ github.event.pull_request.head.sha }}")
        self.assertIn('scripts/check_pr_size.py "${PR_BASE:?}" "${PR_HEAD:?}"', size["run"])

    def test_job_coverage(self):
        ci = workflow("check.yml")
        self.assertEqual(ci["on"]["pull_request"], "")
        self.assertEqual(ci["on"]["push"], {"branches": ["main"]})
        jobs = ci["jobs"]
        self.assertEqual(set(jobs), {"check", "native", "web", "quality"})
        self.assertCountEqual(jobs["quality"]["needs"], set(jobs) - {"quality"})
        self.assertEqual(jobs["quality"]["if"], "always()")
        self.assertEqual(jobs["native"]["uses"], "./.github/workflows/sandcrab.yml")
        self.assertEqual(jobs["web"]["uses"], "./.github/workflows/web.yml")
        native = workflow("sandcrab.yml")
        self.assertIn("workflow_call", native["on"])
        for job in [*jobs.values(), native["jobs"]["native-release"]]:
            for item in [job, *job.get("steps", [])]:
                self.assertNotIn("continue-on-error", item)
                if item is not jobs["quality"]:
                    self.assertNotIn("if", item)
        for job in (jobs["check"], native["jobs"]["native-release"]):
            self.assertTrue(job["env"]["POKETTO_TEST_DATABASE_URL"])
        commands = "\n".join(step.get("run", "") for step in jobs["check"]["steps"])
        for command in ("go run ./cmd/repocheck", "go vet ./...", "scripts/test_ci.py", "scripts/test_web_ci.py", "test_deepseek*.py",
                        "go test -race", "python3 scripts/check_go_tests.py"):
            self.assertIn(command, commands)

        release = native["jobs"]["native-release"]["steps"][-1]["run"]
        self.assertIn("POKETTO_TEST_DATABASE_URL:?", release)
        self.assertIn('bash scripts/test-sandcrab-release.sh "$archive" "$SHA256"', release)
        script = (WORKFLOWS.parents[1] / "scripts/test-sandcrab-release.sh").read_text(encoding="utf-8")
        self.assertIn("POKETTO_TEST_SANDCRAB_PROFILE=pokettocalls", script)
        self.assertIn("TestNativeAgentExecution/native_selective_saves", script)
        self.assertIn("  python3 scripts/deepseek_eval.py", script.splitlines())
        self.assertNotIn("--paid", script)
        self.assertNotIn("DEEPSEEK_API_KEY", str(native) + str(ci))

    def test_paid_evaluation_uses_only_trusted_main_and_the_pinned_native_release(self):
        evaluation = workflow("deepseek-evaluation.yml")
        self.assertEqual(set(evaluation["on"]), {"workflow_dispatch", "schedule"})
        job = evaluation["jobs"]["evaluate"]
        self.assertEqual(job["environment"], "deepseek")
        for guard in ("github.repository == 'core607/poketto-go'", "github.ref == 'refs/heads/main'",
                      "github.run_attempt == 1", "github.event_name == 'workflow_dispatch' && inputs.confirm_paid",
                      "github.event_name == 'schedule' && vars.DEEPSEEK_NIGHTLY_EVAL == 'true'"):
            self.assertIn(guard, job["if"])
        *setup, download, paid = job["steps"]
        self.assertNotIn("DEEPSEEK_API_KEY", str(setup) + str(download))
        self.assertEqual(setup[0]["with"]["ref"], "${{ github.sha }}")
        native = workflow("sandcrab.yml")["jobs"]["native-release"]["steps"][-1]
        for step in (native, download):
            self.assertIn('SHA256=$(python3 scripts/sandcrab_release.py --download "$archive")', step["run"])
        self.assertEqual(download["id"], "sandcrab")
        self.assertIn('echo "digest=$SHA256" >> "$GITHUB_OUTPUT"', download["run"])
        self.assertEqual(paid["env"]["SHA256"], "${{ steps.sandcrab.outputs.digest }}")
        command = paid["run"]
        self.assertLess(command.index("export -n DEEPSEEK_API_KEY"), command.index("source scripts/test-sandcrab-release.sh"))
        self.assertIn('DEEPSEEK_API_KEY="$DEEPSEEK_API_KEY" python3 scripts/deepseek_eval.py --paid', command)

    def test_release_pin_is_data_and_matches_the_consumer(self):
        version, digest = sandcrab_release.pins()
        self.assertIs(deploy.pins, sandcrab_release.pins)
        protocol = (WORKFLOWS.parents[1] / "internal/sandbox/protocol.go").read_text(encoding="utf-8")
        self.assertIn(f'supportedRelease = "{version}"', protocol)
        for name in ("sandcrab.yml", "deepseek-evaluation.yml", "deploy.yml"):
            contents = (WORKFLOWS / name).read_text(encoding="utf-8")
            self.assertNotIn(digest, contents)
            self.assertNotIn("sandcrab/releases/download/", contents)
            self.assertNotIn("sandcrab-release.txt", contents)

        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            pin = root / ".github/ci/sandcrab-release.txt"
            pin.parent.mkdir(parents=True)
            module = root / "go.mod"
            sdk = "github.com/core607/sandcrab/sdk/go"
            data = f"VERSION=1.2.3\nSHA256={digest}\n".encode()
            module.write_text(f"require {sdk} v1.2.3\n")
            pin.write_bytes(data)
            self.assertEqual(sandcrab_release.pins(root), ("1.2.3", digest))
            for invalid in (data + b"EXTRA=value\n", data + data, data.rstrip(), data.replace(b"\n", b"\r\n"),
                            data.replace(b"1.2.3", b"01.2.3"), data.replace(b"1.2.3", b"$(echo 1.2.3)"),
                            data[:-2] + b"\n", data[:-2] + b"A\n"):
                pin.write_bytes(invalid)
                with self.assertRaises(SystemExit):
                    sandcrab_release.pins(root)
            pin.write_bytes(data)
            for invalid in ("", f"require {sdk} v1.2.4", f"require {sdk} v1.2.3\nreplace {sdk} => ./local"):
                module.write_text(invalid)
                with self.assertRaises(SystemExit):
                    sandcrab_release.pins(root)

    def test_independent_recovery_drill(self):
        drill = workflow("recovery.yml")
        self.assertIn("schedule", drill["on"])
        self.assertIn("workflow_dispatch", drill["on"])
        run = drill["jobs"]["restore"]["steps"][-1]["run"]
        self.assertIn("go test -tags recovery", run)
        self.assertIn("--- PASS: TestOfflineRecovery ", run)

    def test_aggregate(self):
        job = workflow("check.yml")["jobs"]["quality"]
        step, = job["steps"]
        self.assertEqual(step["shell"], "python")
        self.assertEqual(step["env"]["RESULTS"], "${{ toJSON(needs) }}")

        def accepts(results):
            run = subprocess.run([sys.executable, "-c", step["run"]], capture_output=True,
                                 env={**os.environ, "RESULTS": json.dumps(results)})
            return run.returncode == 0

        passed = {name: {"result": "success"} for name in job["needs"]}
        self.assertTrue(accepts(passed))
        for name in passed:
            self.assertFalse(accepts({k: v for k, v in passed.items() if k != name}))
            for outcome in ("failure", "cancelled", "skipped"):
                with self.subTest(job=name, outcome=outcome):
                    self.assertFalse(accepts({**passed, name: {"result": outcome}}))

    def test_go_evidence(self):
        passes = [{"Test": name, "Action": "pass"} for name in check_go_tests.REQUIRED]
        check_go_tests.verify([*passes, {"Action": "skip", "Package": "empty"}])
        with self.assertRaises(SystemExit):
            check_go_tests.verify(passes[1:])
        with self.assertRaises(SystemExit):
            check_go_tests.verify([*passes, {"Test": "Another", "Action": "skip"}])


class Deployment(unittest.TestCase):
    @patch("deploy.require_current")
    def test_optional_node_can_be_unreachable_without_blocking_the_primary(self, current):
        stages = {key: ("verified", b"payload") for key in ("stage", "cached", "tools")}
        for failure in ("skip", "stage", "activate", "healthy", "primary"):
            calls = []

            def remote(node, command, payload=b""):
                calls.append((node, command))
                if node == "SECONDARY":
                    if failure == "stage" or failure == "activate" and command.startswith("activate"):
                        raise RuntimeError("offline")
                if node == "PRIMARY" and failure == "primary":
                    if command.startswith("activate"):
                        raise RuntimeError("primary failed")
                    if command.startswith("status"):
                        return b"withheld"

            with self.subTest(failure=failure), patch("builtins.print"):
                if failure == "primary":
                    with self.assertRaises(RuntimeError):
                        deploy.rollout(remote, "abc", "123", stages, "optional")
                    self.assertEqual(calls[-2:], [("SECONDARY", "rollback abc"), ("PRIMARY", "rollback abc")])
                    continue
                mode = "off" if failure == "skip" else "optional"
                deploy.rollout(remote, "abc", "123", stages, mode)
                if failure == "skip":
                    self.assertEqual([n for n, _ in calls], ["PRIMARY"] * 3)
                if failure == "stage":
                    self.assertNotIn(("SECONDARY", "activate abc"), calls)
                if failure == "activate":
                    self.assertEqual(calls.count(("SECONDARY", "activate abc")), 1)
                suffix = "optional" if failure == "healthy" else "off"
                self.assertEqual(calls[-1], ("PRIMARY", "activate abc " + suffix))

    def test_secondary_mode_defaults_to_required_and_rejects_typos(self):
        self.assertEqual(deploy.secondary_mode({}), "required")
        for mode in ("off", "optional", "required"):
            self.assertEqual(deploy.secondary_mode({"SECONDARY_MODE": mode}), mode)
        with self.assertRaises(SystemExit):
            deploy.secondary_mode({"SECONDARY_MODE": "option"})

    def test_only_main_can_use_deployment_keys(self):
        config = workflow("deploy.yml")
        self.assertEqual(config["permissions"], {"contents": "read", "actions": "read"})
        self.assertEqual(config["on"]["workflow_run"], {
            "workflows": ["Quality checks"], "branches": ["main"], "types": ["completed"],
        })
        job = config["jobs"]["deploy"]
        self.assertEqual(job["environment"], "production")
        self.assertEqual(job["concurrency"]["cancel-in-progress"], "false")
        for guard in ("github.repository == 'core607/poketto-go'", "github.ref == 'refs/heads/main'",
                      "vars.POKETTO_DEPLOY_ENABLED == 'true'", "workflow_run.event == 'push'",
                      "workflow_run.conclusion == 'success'", "workflow_run.head_sha == github.sha",
                      "workflow_run.head_repository.full_name == github.repository"):
            self.assertIn(guard, job["if"])
        checkout, prepare, activate = job["steps"]
        self.assertEqual(checkout["with"]["ref"], "${{ github.sha }}")
        self.assertNotIn("secrets.", str([checkout, prepare]))
        self.assertEqual(prepare["run"], "python3 scripts/deploy.py prepare")
        self.assertEqual(activate["run"], "python3 scripts/deploy.py activate")

    @patch("deploy.api")
    def test_only_verified_main_push_is_eligible(self, api):
        repo = {"full_name": deploy.REPO}
        run = dict(id=123, path=".github/workflows/check.yml", repository=repo, head_repository=repo,
                   event="push", head_branch="main", head_sha="abc", status="completed", conclusion="success")
        current = {"object": {"sha": "abc"}}
        api.side_effect = [run, current]
        deploy.check_run("123", "abc")
        for key, value in dict(id=456, path="other.yml", head_repository={"full_name": "fork"},
                               event="pull_request", head_branch="topic", head_sha="def",
                               status="in_progress", conclusion="failure").items():
            with self.subTest(key=key), self.assertRaises(SystemExit):
                api.side_effect = [dict(run, **{key: value}), current]
                deploy.check_run("123", "abc")
        api.side_effect = [run, {"object": {"sha": "new"}}]
        with self.assertRaises(SystemExit):
            deploy.check_run("123", "abc")

    @patch("deploy.api")
    def test_execution_tool_requires_the_same_successful_run(self, api):
        source = dict(id=123, head_sha="abc", head_branch="main", repository_id=1, head_repository_id=1)
        main = dict(name="poketto-linux-amd64-abc", expired=False, workflow_run=source)
        tool = dict(main, name="poketto-tools-linux-amd64-abc")
        api.return_value = dict(total_count=2, artifacts=[main, tool])
        self.assertEqual(deploy.artifacts("123", "abc"), {"artifact.zip": main, "tools.zip": tool})
        for extra in ([], [tool, tool], [dict(tool, expired=True)], [dict(tool, workflow_run=dict(source, id=456))]):
            api.return_value = dict(total_count=len(extra) + 1, artifacts=[main, *extra])
            with self.assertRaises(SystemExit):
                deploy.artifacts("123", "abc")

    def test_staged_bytes_and_digests(self):
        version, _ = deploy.pins()
        native = hashlib.sha256(b"service").hexdigest()
        with tempfile.TemporaryDirectory() as temp, patch("deploy.pins", return_value=(version, native)):
            root = Path(temp)
            payload = io.BytesIO()
            with tarfile.open(fileobj=payload, mode="w:gz") as tar:
                info = tarfile.TarInfo("poketto-tools")
                info.size = 3
                tar.addfile(info, io.BytesIO(b"cli"))
            app = payload.getvalue()
            with zipfile.ZipFile(root / "artifact.zip", "w") as archive:
                archive.writestr(deploy.APP, app)
                archive.writestr(deploy.APP + ".sha256", f"{hashlib.sha256(app).hexdigest()} *{deploy.APP}\n")
            with zipfile.ZipFile(root / "tools.zip", "w") as archive:
                archive.writestr("poketto-tools", b"cli")
            (root / deploy.SERVICE).write_bytes(b"service")
            raw = (root / "artifact.zip").read_bytes()
            tool = (root / "tools.zip").read_bytes()

            def metadata(data):
                return dict(digest="sha256:" + hashlib.sha256(data).hexdigest(), size_in_bytes=len(data))

            packages = {"artifact.zip": metadata(raw), "tools.zip": metadata(tool)}
            primary = f"{hashlib.sha256(raw).hexdigest()} {native} {version} {len(raw)} 7"
            secondary = f"{hashlib.sha256(tool).hexdigest()} {native} {version} {len(tool)} 7"
            self.assertEqual(deploy.verify(root, packages), {
                "stage": (primary, raw + b"service"), "cached": (secondary, tool),
                "tools": (secondary, tool + b"service"),
            })
            for package in packages:
                changed = {**packages, package: dict(packages[package], digest="sha256:" + "0" * 64)}
                with self.assertRaises(SystemExit):
                    deploy.verify(root, changed)
            for package in (*packages, deploy.SERVICE):
                original = (root / package).read_bytes()
                (root / package).write_bytes(b"damaged")
                with self.assertRaises(SystemExit):
                    deploy.verify(root, packages)
                (root / package).write_bytes(original)
            for content in ({"poketto-tools": b"other"}, {"poketto-tools": b"cli", "extra": b"x"}):
                with zipfile.ZipFile(root / "tools.zip", "w") as archive:
                    for name, data in content.items():
                        archive.writestr(name, data)
                packages["tools.zip"] = metadata((root / "tools.zip").read_bytes())
                with self.assertRaises(SystemExit):
                    deploy.verify(root, packages)

    @patch("deploy.require_current")
    def test_activation_order_and_failure_recovery(self, current):
        calls = []
        stages = {"stage": ("app", b"app+sb"), "cached": ("cli", b"cli"), "tools": ("cli", b"cli+sb")}
        expected = [("PRIMARY", "stage abc 123 app", b"app+sb"), ("SECONDARY", "cached abc 123 cli", b"cli"),
                    ("PRIMARY", "quiesce abc", b""), ("SECONDARY", "activate abc", b""),
                    ("PRIMARY", "activate abc", b"")]
        fallback = ("SECONDARY", "tools abc 123 cli", b"cli+sb")
        recovery = [("SECONDARY", "rollback abc", b""), ("PRIMARY", "rollback abc", b"")]
        status = [("PRIMARY", "status abc", b"")]
        response = b"withheld\n"

        def remote(node, command, payload=b""):
            calls.append((node, command, payload))
            if len(calls) == fail or calls[-1] == recovery[0] or (cache_miss and calls[-1] == expected[1]):
                raise RuntimeError("disconnected")
            if calls[-1] == status[0]:
                if response is None:
                    raise RuntimeError("status unavailable")
                return response

        fail = None
        cache_miss = False
        deploy.rollout(remote, "abc", "123", stages)
        self.assertEqual(calls, expected)
        current.assert_called_once_with("abc")
        cache_miss = True
        calls.clear()
        deploy.rollout(remote, "abc", "123", stages)
        self.assertEqual(calls, expected[:2] + [fallback] + expected[2:])
        calls.clear()
        fail = 3
        with self.assertRaises(RuntimeError):
            deploy.rollout(remote, "abc", "123", stages)
        self.assertEqual(calls, expected[:2] + [fallback])
        cache_miss = False
        for fail in (1, 3, 4, 5):
            calls.clear()
            with self.assertRaises(RuntimeError), patch("builtins.print"):
                deploy.rollout(remote, "abc", "123", stages)
            self.assertEqual(calls, expected[:fail] + (status if fail == 5 else []) + (recovery if fail >= 3 else []))
        fail = 5
        for response in (None, b"unknown", b"withheld\nextra", b"admitted\n"):
            calls.clear()
            with patch("builtins.print"):
                if response == b"admitted\n":
                    deploy.rollout(remote, "abc", "123", stages)
                else:
                    with self.assertRaises(RuntimeError):
                        deploy.rollout(remote, "abc", "123", stages)
            self.assertEqual(calls, expected + status)


class PullRequestSize(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.git("init", "-q")
        self.git("config", "core.autocrlf", "false")
        self.commit()

    def git(self, *args):
        subprocess.run(["git", *args], cwd=self.root, capture_output=True, check=True)

    def commit(self):
        self.git("-c", "user.name=Fixture", "-c", "user.email=test@example.invalid",
                 "commit", "--allow-empty", "-qm", "test: prepare size fixture")

    def check_size(self, *args, status=0):
        script = Path(__file__).with_name("check_pr_size.py").resolve()
        result = subprocess.run([sys.executable, script, *args], cwd=self.root,
                                capture_output=True, text=True)
        self.assertEqual(result.returncode, status, result.stdout + result.stderr)
        return result.stdout

    def test_whole_branch_and_index_even_after_base_advances(self):
        self.git("branch", "base")
        self.git("checkout", "-qb", "feature")
        for file in ("first.go", "second_test.go"):
            (self.root / file).write_bytes(b"line\n" * 500)
            self.git("add", file)
            self.commit()
        self.git("checkout", "base")
        (self.root / "unrelated").write_bytes(b"base\n" * 2000)
        self.git("add", "unrelated")
        self.commit()
        self.git("checkout", "feature")
        self.assertIn("::warning::1000 review lines", self.check_size("base", "HEAD"))
        (self.root / "style.css").write_bytes(b"extra\n")
        self.git("add", "style.css")
        self.assertIn("::error::1001 review lines", self.check_size("base", "--cached", status=1))
        self.commit()
        self.assertIn("::error::1001 review lines", self.check_size("base", status=1))

    def test_deletions_renames_and_generated_files(self):
        for name in ("gone", "shortened", "old"):
            (self.root / name).write_bytes((name.encode() + b"\n") * 1500)
        self.git("add", ".")
        self.commit()
        (self.root / "gone").unlink()
        (self.root / "shortened").write_bytes(b"shortened\n" * 1001)
        (self.root / "old").rename(self.root / "new name")
        (self.root / "web").mkdir()
        (self.root / "web/package-lock.json").write_bytes(b"lock\n" * 2000)
        (self.root / "go.sum").write_bytes(b"hash\n" * 2000)
        (self.root / "photo.png").write_bytes(b"\0\n" * 2000)
        self.git("add", "-A")
        self.assertEqual(self.check_size("HEAD", "--cached").strip(), "500 review lines across 6 files")
        for n in range(20):
            (self.root / str(n)).touch()
        self.git("add", ".")
        self.assertIn("::warning::500 review lines across 26 files", self.check_size("HEAD", "--cached"))


if __name__ == "__main__":
    tests = unittest.defaultTestLoader
    backup = tests.loadTestsFromName("test_backup")
    if not backup.countTestCases():
        sys.exit("Missing backup tests")
    suite = unittest.TestSuite([tests.loadTestsFromTestCase(QualityChecks),
                                tests.loadTestsFromTestCase(Deployment),
                                tests.loadTestsFromTestCase(PullRequestSize), backup])
    result = unittest.TextTestRunner(verbosity=2).run(suite)
    sys.exit(bool(result.skipped) or not result.wasSuccessful())
