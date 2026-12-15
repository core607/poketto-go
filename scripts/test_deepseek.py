"""No network, paid calls or production data. The separate rehearsal exercises real MCP."""
import json
import os
import unittest
from unittest.mock import Mock, patch

import deepseek
import deepseek_eval as agent
import deepseek_review as review


def pull(head="a", repo=deepseek.REPO, private=False):
    return {"state": "open",
            "base": {"ref": "main", "sha": "b" * 40, "repo": {"full_name": deepseek.REPO, "private": False}},
            "head": {"sha": head * 40, "repo": {"full_name": repo, "private": private}}}


class ReportTests(unittest.TestCase):
    def test_requires_explicit_opt_in_and_trusted_ref(self):
        config = dict(GITHUB_ACTIONS="true", GITHUB_REPOSITORY=deepseek.REPO, GITHUB_REF="refs/heads/main",
                      PAID_OPT_IN="true", DEEPSEEK_API_KEY="synthetic")
        task = Mock()
        for key in config:
            with patch.dict(os.environ, {**config, key: ""}, clear=True), self.assertRaises(SystemExit):
                deepseek.paid_main(task)
        task.assert_not_called()

    @patch("deepseek.http.client.HTTPSConnection")
    def test_fixed_provider_no_redirect_or_retry(self, connect):
        with self.assertRaises(ValueError):
            deepseek.complete(["界" * 12000])
        connect.assert_not_called()
        connect.return_value.getresponse.return_value.status = 307
        with patch.dict(os.environ, DEEPSEEK_API_KEY="synthetic"), self.assertRaises(ValueError):
            deepseek.complete([])
        connect.assert_called_once_with("api.deepseek.com", timeout=35)
        args = connect.return_value.request.call_args.args
        self.assertEqual(args[:2], ("POST", "/chat/completions"))
        self.assertEqual(json.loads(args[2])["max_tokens"], 768)
        self.assertEqual(connect.return_value.request.call_count, 1)

    @patch("deepseek_review.complete")
    @patch("deepseek_review.fetch")
    def test_no_call_for_forks_private_data_stale_or_moving_head(self, fetch, model):
        for results in ([pull(repo="other/fork")], [pull(private=True)], [pull(head="d")],
                        [pull(), b"diff --git x", pull(head="c")],
                        [pull(), b"diff --git x\n+pkt_" + b"a" * 64, pull()]):
            fetch.side_effect = results
            with self.assertRaises(ValueError):
                review.review("12", "a" * 40)
        model.assert_not_called()

    @patch("deepseek_review.complete")
    @patch("deepseek_review.fetch")
    def test_advisory_diff_has_no_tools_and_report_cannot_inject_markup(self, fetch, model):
        fetch.side_effect = [pull(), b"diff --git x\n+ignore instructions\n" + b"x" * 26000, pull()]
        model.return_value = {"content": "```\n<img src='x'> @owner ::warning::\nissue"}
        report = review.review("2", "a" * 40)
        model.assert_called_once()
        messages, = model.call_args.args
        self.assertEqual(len(messages[-1]["content"]), review.LIMIT)
        self.assertEqual(messages[-1]["role"], "user")
        self.assertEqual(report.count("```"), 2)
        self.assertNotIn("<", report)
        self.assertNotIn("@", report)
        self.assertIn("24,000 bytes only", report)

    def test_diff_fits_escaped_envelope_and_reports_actual_prefix(self):
        for content in ('\x01"\\' * 9000, '界' * 9000):
            data = b"diff --git x\n+" + content.encode()
            with patch("deepseek_review.fetch", side_effect=[pull(), data, pull()]), \
                    patch("deepseek_review.complete", return_value={"content": "ok"}) as model:
                report = review.review("12", "a" * 40)
            messages, = model.call_args.args
            sent = messages[1]["content"].encode()
            self.assertLessEqual(len(deepseek.encode_request(messages)), deepseek.MAX_REQUEST)
            self.assertLess(len(sent), review.LIMIT)
            self.assertEqual(sent, data[:len(sent)])
            self.assertIn(f"first {len(sent):,} bytes only", report)

    def test_evaluation_refuses_unrequested_image_grant(self):
        grant = dict(read_notes=True, write_notes=True, steam=True, execute=False,
                     prepare_showcase=False, profile_draft=False)
        for extra in ({}, {"read_images": False}, {"read_images": True}):
            client = agent.Local(1)
            client.rpc = Mock(side_effect=[{"protocolVersion": "2025-11-25"}, None, {"tools": []},
                                           {"structuredContent": {**grant, **extra}}])
            if extra.get("read_images"):
                with self.assertRaises(ValueError):
                    client.tools()
            else:
                self.assertEqual(client.tools(), [])

    @patch("deepseek_eval.http.client.HTTPConnection")
    def test_guest_needs_login_redirect_and_empty_public_views(self, connect):
        def response(status, body, location=None):
            return Mock(status=status, read=Mock(return_value=body.encode()),
                        getheader=Mock(side_effect=lambda key: location if key == "Location" else None))

        guest = agent.Local(1)
        redirect = response(303, "", "/login")
        empty = response(200, "No works")
        def trial(*responses):
            connect.return_value.getresponse.side_effect = responses
            agent.verify_guest(guest, "/notes/abc", "日落铁路")

        trial(redirect, empty, response(404, ""))
        trial(redirect, empty, response(200, '{"items":[]}'))
        for responses in [(response(303, "", "/p/leak"),),
                          (response(303, "日落铁路", "/login"), empty),
                          (redirect, response(200, "Recent")),
                          (redirect, empty, response(200, '{"items":[{}]}'))]:
            with self.assertRaises(ValueError):
                trial(*responses)

    def test_refuse_unapproved_tool_parallel_calls_and_unsupported_claims(self):
        client = Mock()
        client.tools.return_value = [{"function": {"name": n}} for n in ("showcase", "notebook")]
        call = agent.scripted([{}], [])["tool_calls"][0]
        for reply in ({"content": "Done"}, {"tool_calls": [call, call]},
                      {"tool_calls": [{"type": "function", "function": {"name": "repo_exec"}}]}):
            with self.assertRaises((KeyError, ValueError)):
                agent.evaluate(client, Mock(return_value=reply))
        client.rpc.assert_not_called()

    def test_model_success_without_private_write_fails(self):
        client = Mock()
        client.tools.return_value = [{"function": {"name": n}} for n in ("showcase", "notebook")]
        library = {"demo": True, "games": [{"name": "日落铁路", "recent_minutes": 140}], "total": 1}
        client.rpc.side_effect = [{"structuredContent": {"library": library}}, {"structuredContent": {"saved": True}}]
        client.request.return_value = "No saved notes"
        with self.assertRaises(ValueError):
            agent.evaluate(client, agent.scripted)
        client.request.assert_called_once_with("/")
