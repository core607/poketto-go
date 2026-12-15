"""Exercise the real merge condition and check that all required jobs reach it."""
import json
import os
from pathlib import Path
import subprocess
import sys
import unittest

import yaml

import check_go_tests

WORKFLOWS = Path(__file__).resolve().parents[1] / ".github/workflows"


def workflow(name):
    return yaml.load((WORKFLOWS / name).read_text(encoding="utf-8"), Loader=yaml.BaseLoader)


class QualityChecks(unittest.TestCase):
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
        for command in ("go run ./cmd/repocheck", "go vet ./...", "scripts/test_ci.py", "scripts/test_web_ci.py", "scripts/deepseek_eval.py",
                        "go test -race", "python3 scripts/check_go_tests.py"):
            self.assertIn(command, commands)

        release = native["jobs"]["native-release"]["steps"][-1]["run"]
        self.assertIn("POKETTO_TEST_DATABASE_URL:?", release)
        self.assertIn("bash scripts/test-sandcrab-release.sh", release)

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


if __name__ == "__main__":
    tests = unittest.defaultTestLoader
    backup = tests.loadTestsFromName("test_backup")
    if not backup.countTestCases():
        sys.exit("Missing backup tests")
    suite = unittest.TestSuite([tests.loadTestsFromTestCase(QualityChecks), backup])
    result = unittest.TextTestRunner(verbosity=2).run(suite)
    sys.exit(bool(result.skipped) or not result.wasSuccessful())
