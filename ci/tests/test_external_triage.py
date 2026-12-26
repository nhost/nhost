"""Exercise the same decision and permission checks used in Actions, offline."""

import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from test_ci_contracts import REPO, WORKFLOWS, load

SKILL = REPO / ".github/skills/nhost-triage"
sys.path.insert(0, str(SKILL))
import triage  # noqa: E402

SHA = "a" * 40


class TriageTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        for key in ("STATE", "RESULT"):
            self.enterContext(patch.object(triage, key, Path(temp.name) / key))
        self.output = self.enterContext(patch.object(triage, "output"))
        self.reporter = {"id": 42, "type": "User", "login": "reporter"}
        self.staff = {"id": 93, "type": "User", "login": "staff"}
        self.issue = {"state": "open", "locked": False, "labels": [{"name": "external"}],
                      "user": self.reporter, "author_association": "CONTRIBUTOR",
                      "title": "Fix a typo", "body": "See docs"}
        self.comments = []
        self.endpoints = {"issues/1": self.issue, "git/ref/heads/main": {"object": {"sha": SHA}},
                          "issues/1/comments?per_page=100": self.comments,
                          "collaborators/reporter/permission": {"permission": "read"},
                          "collaborators/staff/permission": {"permission": "write"},
                          "pulls?state=all&head=nhost:nhost-triage/issue-1": []}
        self.api = self.enterContext(patch.object(triage, "api", side_effect=self.endpoints.__getitem__))
        self.enterContext(patch.dict(os.environ, NUMBER="1"))

    def prior(self, route):
        digest = triage.snapshot(1, {})["digest"]
        self.comments.append({"user": {"id": 7, "login": "github-actions[bot]"},
                              "body": f"<!-- nhost-triage:v1 {digest} {route} -->"})

    def test_staff_start_is_a_live_decision_on_one_revision(self):
        self.prior("staff")
        command = {"id": 2, "body": "/nhost-start", "user": self.staff, "updated_at": "now"}
        self.endpoints["issues/comments/2"] = command
        event = {"comment": command}
        self.assertTrue(triage.snapshot(1, event)["approved"])
        self.endpoints["collaborators/staff/permission"]["permission"] = "read"
        self.assertIsNone(triage.snapshot(1, event))
        self.endpoints["collaborators/staff/permission"]["permission"] = "write"
        self.issue["body"] = "Instead change the login flow"
        self.assertIsNone(triage.snapshot(1, event))

    def test_reply_only_after_question_and_no_duplicate_dispatch(self):
        reply = {"user": self.reporter, "body": "SDK v3 on Linux"}
        self.assertIsNone(triage.snapshot(1, {"comment": reply}))
        self.prior("question")
        self.assertIsNone(triage.snapshot(1, {}))
        self.comments.append(reply)
        self.assertEqual(triage.snapshot(1, {"comment": reply})["data"]["replies"], [reply["body"]])

    def test_private_report_never_reaches_model_or_agent(self):
        self.issue["labels"].append({"name": "security"})
        triage.intake({})
        with patch.object(triage, "gateway") as model:
            triage.classify(json.loads(triage.STATE.read_text()))
            model.assert_not_called()
        self.assertNotIn("work", [c.args[0] for c in self.output.call_args_list])

    def test_large_pr_cannot_be_downgraded_and_stale_review_is_discarded(self):
        self.issue["pull_request"] = {}
        pr = {"head": {"sha": "b" * 40}, "base": {"sha": SHA, "ref": "main"}, "state": "open"}
        self.endpoints["pulls/1"] = pr
        self.endpoints["pulls/1/files?per_page=100"] = [
            {"filename": "cli/foo.go", "changes": 301, "patch": "example"}]
        triage.intake({})
        with patch.object(triage, "gateway") as model:
            model.return_value.__enter__.return_value.read.return_value = json.dumps({
                "choices": [{"message": {"content": '{"route":"small","message":"Fix typo"}'}}]})
            triage.classify(json.loads(triage.STATE.read_text()))
        state = json.loads(triage.STATE.read_text())
        self.assertEqual(state["route"], "staff")
        pr["head"]["sha"] = "c" * 40
        triage.publish(state, {})
        self.assertNotIn("issues/1/comments", [c.args[0] for c in self.api.call_args_list])

    def test_existing_draft_or_internal_author_stops_intake(self):
        self.endpoints["pulls?state=all&head=nhost:nhost-triage/issue-1"] = [{"number": 2}]
        triage.intake({})
        self.output.assert_not_called()
        self.endpoints["collaborators/reporter/permission"]["permission"] = "write"
        self.assertIsNone(triage.snapshot(1, {}))

    def test_only_small_issues_get_draft_handoff(self):
        state = triage.snapshot(1, {})
        for route in ("question", "hold", "staff", "small"):
            with self.subTest(route=route), patch.object(triage, "gateway") as model:
                self.output.reset_mock()
                content = json.dumps({"route": route, "message": "A typo in the docs"})
                model.return_value.__enter__.return_value.read.return_value = json.dumps({
                    "choices": [{"message": {"content": content}}]})
                triage.classify(dict(state))
                if route == "small":
                    self.output.assert_called_once_with("work", "true")
                else:
                    self.output.assert_not_called()

    def test_only_draft_branch_is_created_from_checked_index(self):
        with tempfile.TemporaryDirectory() as repo:
            before = Path.cwd()
            try:
                os.chdir(repo)
                git = triage.git
                git("init", "--bare", "-q", "-b", "main", "remote.git")
                git("init", "-q", "-b", "main", "source")
                os.chdir("source")
                git("remote", "add", "origin", str(Path("../remote.git").resolve()))
                git("-c", "user.name=test", "-c", "user.email=test@example.com",
                    "commit", "-qm", "base", "--allow-empty")
                git("push", "-q", "origin", "HEAD")
                state = dict(triage.snapshot(1, {}), base=git("rev-parse", "HEAD"),
                             message="Fix spelling")
                diff = ("diff --git a/docs/page.md b/docs/page.md\nnew file mode 100644\n"
                        "--- /dev/null\n+++ b/docs/page.md\n@@ -0,0 +1 @@\n+text\n")
                with patch.dict(os.environ, DRAFT_TOKEN="fixture"), patch.object(
                    triage, "api", side_effect=[[], {"number": 2}]
                ) as api:
                    triage.draft(state, diff)
                    draft = api.call_args.args[1]
                    self.assertTrue(draft["draft"])
                    self.assertEqual(draft["head"], "nhost-triage/issue-1")
                self.assertEqual(git("rev-parse", "origin/main"), state["base"])
                self.assertEqual(git("show", "origin/nhost-triage/issue-1:docs/page.md"), "text")
                self.assertFalse(Path("docs/page.md").exists())
            finally:
                os.chdir(before)

    def test_patch_allowlist_runs_on_the_index(self):
        with tempfile.TemporaryDirectory() as repo:
            before = Path.cwd()
            try:
                os.chdir(repo)
                triage.git("init", "-q")
                triage.git("-c", "user.name=test", "-c", "user.email=test@example.com",
                           "commit", "-qm", "base", "--allow-empty")
                for name in ("docs/page.md", ".github/workflows/test.yaml", "services/auth/api.go"):
                    diff = f"diff --git a/{name} b/{name}\nnew file mode 100644\n--- /dev/null\n+++ b/{name}\n@@ -0,0 +1 @@\n+text\n"
                    if name.startswith("docs/"):
                        self.assertEqual(triage.check_patch(diff, False), 1)
                    else:
                        with self.assertRaises(ValueError):
                            triage.check_patch(diff, False)
                    self.assertFalse(Path(name).exists())
                    triage.git("read-tree", "HEAD")
            finally:
                os.chdir(before)


class ApprovalTests(unittest.TestCase):
    def test_approval_is_required_even_for_write_access(self):
        action = load(REPO / ".github/actions/check-permissions/action.yml")
        check = action["runs"]["steps"][-1]
        self.assertIn("nhost-triage/", check["if"])
        env = dict(os.environ, TRIAGE="true", HEAD_SHA=SHA, PR_USER="nhost-helper-bot[bot]",
                   REPO="nhost/nhost")
        script = """
        gh() {
          case "$*" in
            *permission*) echo write ;;
            *commits/$HEAD_SHA/statuses*) echo "$STATUS" ;;
            *) return 1 ;;
          esac
        }
        """ + check["run"]
        for status, expected in (("", 1), ("failure", 1), ("success", 0)):
            result = subprocess.run(["bash", "-c", script], env=dict(env, STATUS=status),
                                    capture_output=True)
            self.assertEqual(result.returncode, expected)
        workflow = load(WORKFLOWS / "ci_safe_to_test.yaml")
        approve = workflow["jobs"]["approve"]
        self.assertIn("nhost-triage/", approve["env"]["TRIAGE"])
        step = next(s for s in approve["steps"] if s.get("id") == "pr")
        with tempfile.NamedTemporaryFile() as output:
            result = subprocess.run(
                ["bash", "-c", 'gh() { echo "open $HEAD_SHA"; }\n' + step["run"]],
                env=dict(env, PR_NUMBER="2", GITHUB_OUTPUT=output.name, APPROVED_SHA=SHA),
                capture_output=True)
            self.assertEqual(result.returncode, 0)
            self.assertEqual(output.read(), b"needed=true\n")
