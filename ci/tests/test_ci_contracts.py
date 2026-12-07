"""Offline checks for callers, native runners, and repository-specific variants."""

import fnmatch
import json
import subprocess
import unittest
from pathlib import Path

import yaml

REPO = Path(__file__).resolve().parents[2]
WORKFLOWS = REPO / ".github/workflows"


def load(path):
    return yaml.safe_load(path.read_text())


def triggers(workflow):
    # PyYAML's YAML 1.1 loader interprets the Actions `on` key as a boolean.
    return workflow.get("on", workflow.get(True, {}))


class ContractsTests(unittest.TestCase):
    def test_all_local_workflow_and_action_inputs_are_valid(self):
        for path in sorted(WORKFLOWS.glob("*")):
            workflow = load(path)
            for job in workflow["jobs"].values():
                calls = [job] if "uses" in job else job.get("steps", [])
                for call in calls:
                    target = call.get("uses", "")
                    if not target.startswith("./"):
                        continue
                    with self.subTest(workflow=path.name, target=target):
                        local = REPO / target
                        if local.is_dir():
                            local = next(local.glob("action.y*ml"))
                            inputs = load(local).get("inputs", {})
                        else:
                            inputs = triggers(load(local))["workflow_call"].get(
                                "inputs", {}
                            )
                        supplied = call.get("with", {})
                        self.assertFalse(set(supplied) - set(inputs))
                        for name, specification in inputs.items():
                            if specification.get("required"):
                                self.assertIn(name, supplied)

    def test_secret_bearing_pr_checks_preserve_approval_and_exact_sha(self):
        for path in WORKFLOWS.glob("*"):
            workflow = load(path)
            if "pull_request_target" not in triggers(workflow):
                continue
            for name, job in workflow["jobs"].items():
                if not job.get("uses", "").startswith("./.github/workflows/"):
                    continue
                if "GIT_REF" not in job.get("with", {}):
                    continue
                with self.subTest(workflow=path.name, job=name):
                    self.assertIn("check-permissions", job["needs"])
                    self.assertIn(
                        "github.event.pull_request.head.sha", job["with"]["GIT_REF"]
                    )
                    self.assertNotIn("refs/pull/", job["with"]["GIT_REF"])

    def test_engine_compose_preserves_approval_cache_and_path_filters(self):
        workflow = load(WORKFLOWS / "engine_checks.yaml")
        jobs = workflow["jobs"]
        compose = jobs["compose"]
        self.assertEqual(set(compose["needs"]), {"detect-changes", "check-permissions"})
        self.assertEqual(compose["if"], jobs["tests"]["if"])
        steps = compose["steps"]
        checkout_index = next(
            i for i, step in enumerate(steps)
            if step.get("uses", "").startswith("actions/checkout@")
        )
        checkout = steps[checkout_index]
        self.assertEqual(checkout["with"]["ref"], jobs["tests"]["with"]["GIT_REF"])
        self.assertIs(checkout["with"]["persist-credentials"], False)
        cache_index = next(
            i for i, step in enumerate(steps)
            if step.get("uses") == "./.github/actions/setup-nix"
        )
        develop_index = next(
            i for i, step in enumerate(steps)
            if step.get("shell", "").startswith("nix develop ")
        )
        self.assertLess(checkout_index, cache_index)
        self.assertLess(cache_index, develop_index)
        self.assertNotIn("corepack", steps[develop_index]["run"])
        image_step = next(
            step for step in steps[develop_index + 1 :]
            if step.get("name") == "Build the engine image and smoke-test codecs"
        )
        self.assertEqual(
            image_step["shell"],
            "nix develop .#engine-compose --command bash -euo pipefail {0}",
        )
        self.assertEqual(image_step["env"]["BUILDX_BUILDER"], "default")
        commands = image_step["run"].replace("\\\n", "").splitlines()
        self.assertEqual(
            [" ".join(command.split()) for command in commands],
            [
                "docker buildx build --load --file services/engine/Dockerfile "
                "--tag nhost-engine:ci .",
                "services/engine/test/codec-smoke.sh nhost-engine:ci",
            ],
        )
        pr_paths = set(triggers(workflow)["pull_request_target"]["paths"])
        queue_paths = set(jobs["detect-changes"]["with"]["patterns"].splitlines())
        self.assertEqual(pr_paths, queue_paths)
        self.assertTrue({
            "examples/docker-compose/**", "services/engine/**", "internal/lib/**",
            "services/auth/**", "services/constellation/**", "services/storage/**",
            "go.mod", "go.sum", "vendor/**", "flake.nix", "flake.lock", "nixops/**",
            "pnpm-lock.yaml", "pnpm-workspace.yaml",
        } <= pr_paths)

    def test_runner_and_artifact_contracts(self):
        labels = load(REPO / ".github/actionlint.yaml")["self-hosted-runner"]["labels"]
        for path in WORKFLOWS.glob("*"):
            text = path.read_text()
            self.assertNotIn("wf_build_artifacts.yaml", text, path.name)
            self.assertNotIn("/home/runner", text, path.name)
            for name, job in load(path)["jobs"].items():
                runner = job.get("runs-on", "")
                if not runner or "${{" in runner:
                    continue
                if (path.name, name) in {
                    ("cli_wf_release.yaml", "publish-npm"),
                    ("wf_release_npm.yaml", "release"),
                }:
                    self.assertEqual(runner, "ubuntu-latest")
                else:
                    self.assertIn(runner, labels, path.name)
        inputs = triggers(load(WORKFLOWS / "wf_check.yaml"))["workflow_call"]["inputs"]
        self.assertEqual(
            json.loads(inputs["RUNS_ON"]["default"]),
            [
                "nhost-aarch64-4c8g",
                "nhost-x86_64-4c8g",
            ],
        )
        mac = load(WORKFLOWS / "nixops_checks.yaml")["jobs"]["cache-macos"]["with"]
        self.assertEqual(
            json.loads(mac["RUNS_ON"]), ["blacksmith-6vcpu-macos-latest"]
        )
        self.assertFalse(mac["CHECKS"])
        self.assertFalse(mac["DOCKER"])

    def test_variants_and_release_build_only_calls_are_preserved(self):
        functions = load(WORKFLOWS / "functions_checks.yaml")["jobs"]["tests"]
        self.assertEqual(functions["strategy"]["matrix"]["node"], ["22", "24", "26"])
        self.assertEqual(functions["with"]["CHECKS"], "${{ matrix.node == '22' }}")
        postgres = load(WORKFLOWS / "postgres_checks.yaml")["jobs"]["tests"]
        self.assertEqual(postgres["strategy"]["matrix"]["postgresql"], ["17", "18"])
        for path in WORKFLOWS.glob("*wf_release.yaml"):
            for job in load(path)["jobs"].values():
                if job.get("uses") == "./.github/workflows/wf_check.yaml":
                    with self.subTest(workflow=path.name):
                        self.assertTrue(job["with"]["BUILD"])
                        self.assertFalse(job["with"]["CHECKS"])

    def test_go_vulnerability_scan_policies(self):
        go_checks = (REPO / "nixops/lib/go/go.nix").read_text()
        self.assertIn(
            "govulncheck-wrapper -config ${src}/govulncheck.yaml "
            "-- -scan=symbol ./${submodule}/...",
            go_checks,
        )
        workflow = load(WORKFLOWS / "gen_security_updates.yaml")
        fixes = next(
            step for step in workflow["jobs"]["run"]["steps"]
            if step.get("name") == "Apply Go security fixes"
        )
        self.assertIn(
            "govulncheck-wrapper -fix -- -scan=package ./...", fixes["run"]
        )

    def test_security_updates_cover_templates(self):
        workflow = load(WORKFLOWS / "gen_security_updates.yaml")
        fixes = next(
            step for step in workflow["jobs"]["run"]["steps"]
            if step.get("name") == "Apply pnpm security fixes"
        )
        _, found, templates = fixes["run"].partition(
            "for dir in templates/*/frontend"
        )
        self.assertTrue(found)
        self.assertIn("pnpm audit --fix=update", templates)
        self.assertIn("pnpm dedupe", templates)

    def test_cli_image_loader_does_not_record_an_unused_nix_shell(self):
        workflow = load(WORKFLOWS / "cli_wf_test_new_project.yaml")
        steps = workflow["jobs"]["tests"]["steps"]
        loader = next(step for step in steps if step["name"] == "Load docker image")
        self.assertIn("skopeo copy", loader["run"])
        self.assertNotIn("nix develop", loader["run"])
        self.assertFalse(
            any("devShells.$system.skopeo" in step.get("run", "") for step in steps)
        )

    def test_post_publication_nix_cache_is_best_effort(self):
        for workflow, job_name, publication in [
            ("wf_release_npm.yaml", "release", "Publish to npm"),
            ("cli_wf_release.yaml", "publish-npm", "Publish to npm"),
            ("cli_wf_release.yaml", "build-multiplatform", "Upload assets"),
        ]:
            with self.subTest(workflow=workflow, job=job_name):
                steps = load(WORKFLOWS / workflow)["jobs"][job_name]["steps"]
                publication_index = next(
                    index for index, step in enumerate(steps)
                    if step["name"] == publication
                )
                cache_steps = [
                    step for step in steps[publication_index + 1:]
                    if step.get("uses") == "./.github/actions/cache-nix"
                ]
                self.assertTrue(cache_steps, "expected cache warming after publication")
                for step in cache_steps:
                    self.assertIs(step.get("continue-on-error"), True)
                    self.assertIn("always()", step.get("if", ""))

    def test_shared_action_changes_trigger_pr_and_merge_queue_checks(self):
        for path in WORKFLOWS.glob("*checks.yaml"):
            workflow = load(path)
            if not any(
                job.get("uses") == "./.github/workflows/wf_check.yaml"
                for job in workflow["jobs"].values()
            ):
                continue
            with self.subTest(workflow=path.name):
                paths = triggers(workflow)["pull_request_target"]["paths"]
                for action in ["setup-nix", "cache-nix"]:
                    self.assertIn(f".github/actions/{action}/**", paths)
                    detect = workflow["jobs"].get("detect-changes")
                    if detect:
                        self.assertIn(
                            f".github/actions/{action}/**",
                            detect["with"]["patterns"].splitlines(),
                        )

    def test_provisioning_changes_only_trigger_nixops_checks(self):
        provisioning = [
            "ci/ci.nix",
            "ci/shared-ci.nix",
            "ci/sync_ci.py",
            *(str(path.relative_to(REPO)) for path in (REPO / "ci/tests").glob("*.py")),
        ]
        # Check the whole directory too, so new provisioning files retain the
        # isolation that keeps project jobs off the nixops ready-cache gate.
        provisioning += ["ci/new_check.nix", "ci/tests/new_test.py"]
        for path in WORKFLOWS.glob("*checks.yaml"):
            workflow = load(path)
            pr_paths = triggers(workflow)["pull_request_target"]["paths"]
            detect = workflow["jobs"].get("detect-changes")
            # One legacy caller runs unconditionally on merge_group; it has
            # no path filter to check on that event.
            if path.name == "nixops_checks.yaml":
                self.assertIsNotNone(detect)
            pattern_sets = [pr_paths]
            if detect:
                pattern_sets.append(detect["with"]["patterns"].splitlines())
            for patterns in pattern_sets:
                matches = {
                    candidate
                    for candidate in provisioning
                    if any(fnmatch.fnmatchcase(candidate, pattern) for pattern in patterns)
                }
                with self.subTest(workflow=path.name, patterns=patterns):
                    if path.name == "nixops_checks.yaml":
                        self.assertEqual(matches, set(provisioning))
                        self.assertIn("ci/**", patterns)
                    else:
                        self.assertFalse(matches)

    def test_variant_makefiles_use_shared_out_links_and_cache_roots(self):
        for project, variable, expected in [
            ("functions", "NODE_VERSION=24", "functions-node24-docker-image"),
            ("postgres", "POSTGRES_VERSION=17", "postgres-pg17-as-dir"),
            ("postgres", "POSTGRES_VERSION=18", "postgres-pg18-as-dir"),
        ]:
            with self.subTest(project=project, variable=variable):
                result = subprocess.run(
                    [
                        "make",
                        "-n",
                        "--no-print-directory",
                        "-C",
                        str(REPO / "services" / project),
                        "cache-build-roots",
                        "cache-image-roots",
                        "build-docker-image",
                        "ARCH=aarch64",
                        "VER=0.0.0-dev",
                        variable,
                        "POSTGRES_FULL_VERSION=18.3",
                        "OUT_LINK=result-image",
                    ],
                    capture_output=True,
                    text=True,
                    check=False,
                )
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertIn(expected, result.stdout)
                self.assertIn('--out-link "result-image"', result.stdout)
                self.assertIn('"dir:result-image"', result.stdout)
                if project == "postgres":
                    self.assertIn("postgres-pg" + variable[-2:], result.stdout)


if __name__ == "__main__":
    unittest.main()
