"""Offline checks for the documentation screenshot comparison."""

import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from PIL import Image, PngImagePlugin
from test_ci_contracts import REPO, WORKFLOWS, load, triggers

CAPTURE_DIR = REPO / "dashboard/e2e/docs-screenshots"
SCREENSHOTS = CAPTURE_DIR / "screenshots.py"


class DocsScreenshotWorkflowTests(unittest.TestCase):
    def test_screenshot_scripts_trigger_the_offline_nixops_checks(self):
        workflow = load(WORKFLOWS / "nixops_checks.yaml")
        paths = triggers(workflow)["pull_request_target"]["paths"]
        matchers = workflow["jobs"]["detect-changes"]["with"]["patterns"].splitlines()
        for name in ("capture.sh", "screenshots.py"):
            with self.subTest(script=name):
                path = (CAPTURE_DIR / name).relative_to(REPO).as_posix()
                self.assertIn(path, paths)
                self.assertIn(path, matchers)

    def test_runs_on_approved_revisions_and_checks_image_changes(self):
        workflow = load(WORKFLOWS / "dashboard_docs_screenshots_checks.yaml")
        paths = triggers(workflow)["pull_request_target"]["paths"]
        matchers = workflow["jobs"]["detect-changes"]["with"]["patterns"].splitlines()
        self.assertIn("docs/public/images/**", paths)
        self.assertEqual(set(paths), set(matchers))

        job = workflow["jobs"]["screenshots"]
        self.assertIn("check-permissions", job["needs"])
        self.assertEqual(job["runs-on"], "nhost-x86_64-4c8g")
        build = next(step for step in job["steps"] if step.get("name") == "Build and load local images")
        self.assertIn(".#devShells.x86_64-linux.dashboard-docs-screenshots", build["run"])
        checkout = next(step for step in job["steps"] if step.get("uses", "").startswith("actions/checkout@"))
        self.assertIn("github.event.pull_request.head.sha", checkout["with"]["ref"])
        self.assertNotIn("refs/pull/", checkout["with"]["ref"])
        capture = next(step for step in job["steps"] if step.get("id") == "capture")
        self.assertIn("capture:check", capture["run"])
        self.assertFalse(capture.get("continue-on-error"))


class DocsCaptureTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name)
        scripts = root / "dashboard/e2e/docs-screenshots"
        scripts.mkdir(parents=True)
        for name in ("capture.sh", "screenshots.py"):
            shutil.copyfile(CAPTURE_DIR / name, scripts / name)
        self.capture = scripts / "capture.sh"
        self.baseline = root / "docs/public/images/quickstarts/react"
        self.generated = root / "generated/quickstarts/react"
        self.baseline.mkdir(parents=True)
        self.generated.mkdir(parents=True)
        self.log = root / "commands.log"
        self.bin = root / "bin"
        self.bin.mkdir()
        self.report = root / "report"
        self.env = {
            **os.environ,
            "PATH": f"{self.bin}:{os.environ['PATH']}",
            "DOCS_SCREENSHOT_REPORT_DIR": str(self.report),
            "GITHUB_STEP_SUMMARY": str(root / "summary.md"),
            "TMPDIR": str(root),
            "CAPTURE_INPUT_DIR": str(self.generated.parents[1]),
            "CAPTURE_COMMAND_LOG": str(self.log),
            "CAPTURE_PLAYWRIGHT_STATUS": "0",
        }
        self.stub("gh", '''
            [[ "$1 $2 $3 $4 $5 $6" == "run download 123 --name dashboard-doc-screenshot-differences --dir" ]]
            cp -R "$DOCS_SCREENSHOT_REPORT_DIR" "$7"
        ''')
        self.stub("docker", "exit 0")
        self.stub("nhost", '''
            printf '%s\\n' "$*" >> "$CAPTURE_COMMAND_LOG"
            if [[ " $* " == *" init "* ]]; then
                mkdir -p .nhost
                touch .nhost/docker-compose.yaml
            fi
        ''')
        self.stub("pnpm", '''
            mkdir -p "$DOCS_SCREENSHOT_DIR"
            cp -R "$CAPTURE_INPUT_DIR/." "$DOCS_SCREENSHOT_DIR"
            exit "$CAPTURE_PLAYWRIGHT_STATUS"
        ''')

    def stub(self, name, body):
        path = self.bin / name
        path.write_text(f"#!{shutil.which('bash')}\nset -euo pipefail\n{body}\n")
        path.chmod(0o755)

    def run_capture(self, *args):
        return subprocess.run(
            ["bash", self.capture, *args],
            capture_output=True,
            text=True,
            check=False,
            env=self.env,
            timeout=15,
        )

    def test_from_ci_imports_only_registered_actual_images_without_starting_a_stack(self):
        self.stub("docker", "exit 1")
        images = self.baseline.parents[1]
        for path in (
            "quickstarts/actual/quickstarts/react/sql-editor.png",
            "quickstarts/diff/quickstarts/react/permissions.png",
            "tutorials/actual/tutorials/uploads/1.png",
            "guides/actual/products/database/dashboard-database.png",
            "guides/actual/unregistered.png",
            "guides/actual/tutorials/todos/1.png",
        ):
            target = self.report / path
            target.parent.mkdir(parents=True, exist_ok=True)
            Image.new("RGB", (2, 2), "blue").save(target)
        Image.new("RGB", (2, 2), "red").save(self.baseline / "sql-editor.webp", lossless=True)

        result = self.run_capture("from-ci", "123")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(self.log.exists())
        self.assertEqual(
            {p.relative_to(images).as_posix() for p in images.rglob("*") if p.is_file()},
            {"quickstarts/react/sql-editor.webp", "tutorials/uploads/1.webp", "products/database/dashboard-database.webp"},
        )
        with Image.open(self.baseline / "sql-editor.webp", formats=["WEBP"]) as image:
            self.assertEqual(image.getpixel((0, 0)), (0, 0, 255))

    def test_from_ci_requires_a_run_id_and_usable_captures(self):
        for args in ((), ("--help",), ("latest",)):
            with self.subTest(args=args):
                self.assertEqual(self.run_capture("from-ci", *args).returncode, 2)
        self.report.mkdir()
        result = self.run_capture("from-ci", "123")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("No registered screenshots", result.stderr)

    def test_from_ci_rejects_failed_or_corrupt_captures_before_writing(self):
        actual = self.report / "quickstarts/actual/quickstarts/react/sql-editor.png"
        actual.parent.mkdir(parents=True)
        Image.new("RGB", (2, 2), "blue").save(actual)
        for path in ("guides/traces/failed-test/trace.zip", "guides/actual/cli/local-dashboard.png"):
            with self.subTest(path=path):
                invalid = self.report / path
                invalid.parent.mkdir(parents=True)
                invalid.touch()
                result = self.run_capture("from-ci", "123")
                self.assertNotEqual(result.returncode, 0)
                self.assertFalse((self.baseline / "sql-editor.webp").exists())
                invalid.unlink()

    def test_all_stops_after_interrupted_section_and_cleans_up(self):
        for args in (("all",), ("all", "--check")):
            for exit_code in (130, 143):
                with self.subTest(args=args, exit_code=exit_code):
                    self.log.write_text("")
                    self.env["CAPTURE_PLAYWRIGHT_STATUS"] = str(exit_code)
                    result = self.run_capture(*args)
                    self.assertEqual(result.returncode, exit_code, result.stderr)
                    self.assertNotIn("Missing capture", result.stderr)
                    commands = self.log.read_text().splitlines()
                    self.assertEqual(len(commands), 3, commands)
                    self.assertTrue(commands[0].endswith("init --remote=false"))
                    self.assertTrue(commands[-1].endswith("down --volumes"))

    def test_check_compares_available_images_after_playwright_failure(self):
        self.env["CAPTURE_PLAYWRIGHT_STATUS"] = "1"
        baseline = self.baseline / "sql-editor.webp"
        Image.new("RGB", (2, 2), "red").save(baseline, lossless=True)
        before = baseline.read_bytes()
        Image.new("RGB", (2, 2), "blue").save(self.generated / "sql-editor.png")

        result = self.run_capture("quickstarts", "--check")
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertIn("Playwright failed", result.stderr)
        self.assertIn("Changed screenshot: quickstarts/react/sql-editor.png", result.stderr)
        self.assertIn("Missing capture: quickstarts/react/permissions.png", result.stderr)
        self.assertTrue((self.report / "quickstarts/diff/quickstarts/react/sql-editor.png").is_file())
        self.assertEqual(baseline.read_bytes(), before)

    def test_matching_images_do_not_hide_playwright_failure(self):
        self.env["CAPTURE_PLAYWRIGHT_STATUS"] = "1"
        for name in ("sql-editor.png", "permissions.png"):
            image = Image.new("RGB", (2, 2), "red")
            image.save(self.generated / name)
            image.save((self.baseline / name).with_suffix(".webp"), lossless=True)

        result = self.run_capture("quickstarts", "--check")
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertIn("Verified 2 screenshots", result.stdout)

    def test_refresh_writes_nothing_after_playwright_failure(self):
        self.env["CAPTURE_PLAYWRIGHT_STATUS"] = "1"
        for name in ("sql-editor.png", "permissions.png"):
            Image.new("RGB", (2, 2), "red").save(self.generated / name)

        result = self.run_capture("quickstarts")
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(list(self.baseline.iterdir()), [])

    def test_refresh_preserves_matching_baseline_and_updates_changed_or_missing_images(self):
        matched = self.baseline / "sql-editor.webp"
        changed = self.baseline / "permissions.webp"
        for path in (matched, changed):
            Image.new("RGB", (32, 32), (100, 100, 100)).save(path, lossless=True)
        before = matched.read_bytes()
        Image.new("RGB", (32, 32), (102, 100, 100)).save(self.generated / "sql-editor.png")
        capture = Image.new("RGBA", (32, 32), (141, 100, 100, 255))
        capture.putpixel((0, 0), (111, 222, 33, 0))
        capture.putpixel((1, 0), (55, 66, 77, 123))
        capture.save(self.generated / "permissions.png")

        for remove_baseline in (False, True):
            with self.subTest(remove_baseline=remove_baseline):
                if remove_baseline:
                    changed.unlink()
                result = self.run_capture("quickstarts")
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertIn("Updated 1 of 2 images", result.stdout)
                self.assertEqual(matched.read_bytes(), before)
                self.assertFalse((self.baseline / "permissions.png").exists())
                with Image.open(changed, formats=["WEBP"]) as webp:
                    self.assertEqual(webp.convert("RGBA").tobytes(), capture.tobytes())
                check = self.run_capture("quickstarts", "--check")
                self.assertEqual(check.returncode, 0, check.stderr)
                self.assertIn("Verified 2 screenshots", check.stdout)

    def test_incomplete_refresh_does_not_replace_an_earlier_baseline(self):
        baseline = self.baseline / "sql-editor.webp"
        Image.new("RGB", (2, 2), "red").save(baseline, lossless=True)
        before = baseline.read_bytes()
        Image.new("RGB", (2, 2), "blue").save(self.generated / "sql-editor.png")
        result = self.run_capture("quickstarts")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("Missing screenshot: quickstarts/react/permissions.png", result.stderr)
        self.assertEqual(baseline.read_bytes(), before)


class DocsScreenshotTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.baseline = Path(tmp.name) / "baseline"
        self.generated = Path(tmp.name) / "generated"
        self.report = Path(tmp.name) / "report"
        self.summary = Path(tmp.name) / "summary.md"
        self.baseline.mkdir()
        self.generated.mkdir()

    def compare(self, *files):
        return subprocess.run(
            [sys.executable, SCREENSHOTS, "--check", self.report, self.baseline, self.generated, *files],
            env={**os.environ, "GITHUB_STEP_SUMMARY": str(self.summary)},
            capture_output=True,
            text=True,
            check=False,
        )

    def test_exact_match_does_not_create_difference_artifact(self):
        baseline = self.baseline / "same.webp"
        Image.new("RGB", (2, 2), "red").save(baseline, lossless=True)
        Image.new("RGB", (2, 2), "red").save(self.generated / "same.png")
        result = self.compare("same.png")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(self.report.exists())

    def test_mislabeled_png_is_not_a_webp_baseline(self):
        image = Image.new("RGB", (4, 4), "red")
        image.save(self.generated / "same.png")
        shutil.copyfile(self.generated / "same.png", self.baseline / "same.webp")
        result = self.compare("same.png")
        self.assertEqual(result.returncode, 1)
        self.assertIn("Comparison failed: same.png", result.stderr)

    def test_webp_matches_png_with_different_mode_and_metadata(self):
        baseline = self.baseline / "same.webp"
        generated = self.generated / "same.png"
        image = Image.new("RGB", (4, 4), "red")
        metadata = PngImagePlugin.PngInfo()
        metadata.add_text("Comment", "Checked-in screenshot")
        image.save(baseline, lossless=True)
        image.convert("RGBA").save(generated, compress_level=9, pnginfo=metadata)

        self.assertNotEqual(baseline.read_bytes(), generated.read_bytes())
        result = self.compare("same.png")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(self.report.exists())

    def test_ignores_widespread_differences_at_the_noise_floor(self):
        Image.new("RGB", (32, 32), (100, 100, 100)).save(self.baseline / "noise.webp", lossless=True)
        Image.new("RGB", (32, 32), (102, 99, 100)).save(self.generated / "noise.png")

        result = self.compare("noise.png")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("changed=0, total=0/512, peak=2/64", result.stdout)
        self.assertFalse(self.report.exists())
        self.assertFalse(self.summary.exists())

    def test_accepts_total_delta_of_512_with_a_peak_of_40(self):
        image = Image.new("RGBA", (16, 16), (100, 100, 100, 255))
        image.save(self.baseline / "noise.webp", lossless=True)
        for index in range(146):
            delta = 40 if index < 2 else 3
            image.putpixel(divmod(index, 16), (100 + delta, 100 - delta, 100, 255))
        image.save(self.generated / "noise.png")

        result = self.compare("noise.png")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("total=512/512, peak=40/64, above-40=0/2", result.stdout)
        self.assertFalse(self.report.exists())

    def test_allows_only_two_moderate_outliers_within_the_total_budget(self):
        baseline = Image.new("RGBA", (16, 16), (100, 100, 100, 255))
        baseline.save(self.baseline / "peak.webp", lossless=True)
        for deltas, status in (
            ([55, 55], 0),
            ([64, 64] + [3] * 128, 0),  # Exactly 512 including the outliers.
            ([64, 64] + [3] * 129, 1),
            ([41, 41, 41], 1),
            ([65], 1),
        ):
            with self.subTest(deltas=deltas):
                image = baseline.copy()
                for index, delta in enumerate(deltas):
                    image.putpixel(divmod(index, 16), (100, 100, 100, 255 - delta))
                image.save(self.generated / "peak.png")
                result = self.compare("peak.png")
                self.assertEqual(result.returncode, status, result.stderr)
                self.assertIn(f"peak={max(deltas)}/64", result.stderr if status else result.stdout)

    def test_rejects_total_delta_of_513_even_if_each_pixel_differs_by_3(self):
        image = Image.new("RGB", (32, 32), (100, 100, 100))
        image.save(self.baseline / "noise.webp", lossless=True)
        for index in range(171):
            image.putpixel(divmod(index, 32), (103, 100, 100))
        image.save(self.generated / "noise.png")

        result = self.compare("noise.png")
        self.assertEqual(result.returncode, 1)
        self.assertIn("Changed screenshot: noise.png", result.stderr)
        self.assertIn("total=513/512, peak=3/64", result.stderr)

    def test_different_dimensions_fail_even_with_the_same_number_of_pixels(self):
        Image.new("RGB", (2, 2), "red").save(self.baseline / "resized.webp", lossless=True)
        Image.new("RGB", (4, 1), "red").save(self.generated / "resized.png")

        result = self.compare("resized.png")
        self.assertEqual(result.returncode, 1)
        self.assertIn("Changed screenshot: resized.png", result.stderr)
        self.assertIn("expected 2x2, actual 4x1", result.stderr)
        self.assertFalse((self.report / "diff/resized.png").exists())

    def test_reports_changed_missing_and_unexpected_images_without_updating_baseline(self):
        baseline = self.baseline / "changed.webp"
        generated = self.generated / "changed.png"
        image = Image.new("RGB", (2, 2), "red")
        image.save(baseline, lossless=True)
        image.putpixel((0, 0), (190, 0, 0))
        image.putpixel((1, 1), (253, 0, 0))
        image.save(generated)
        image.save(self.baseline / "not captured.webp", lossless=True)
        image.save(self.generated / "not checked in.png")
        image.save(self.generated / "unexpected.png")
        before = baseline.read_bytes()

        result = self.compare("changed.png", "not captured.png", "not checked in.png")

        self.assertEqual(result.returncode, 1)
        for message in (
            "Changed screenshot: changed.png",
            "Missing capture: not captured.png",
            "Missing baseline: not checked in.png",
            "Unexpected capture: unexpected.png",
        ):
            self.assertIn(message, result.stderr)
        self.assertEqual(baseline.read_bytes(), before)
        self.assertFalse((self.baseline / "not checked in.webp").exists())
        self.assertEqual((self.report / "actual/changed.png").read_bytes(), generated.read_bytes())
        self.assertEqual((self.report / "expected/changed.webp").read_bytes(), before)
        self.assertTrue((self.report / "actual/unexpected.png").is_file())
        self.assertIn("changed=1, total=65/512, peak=65/64, above-40=1/2", result.stderr)
        self.assertIn("bounds=(0, 0, 1, 1)", result.stderr)
        self.assertIn("changed.png | Changed screenshot | 2x2, changed=1", self.summary.read_text())
        with Image.open(self.report / "diff/changed.png") as diff:
            self.assertEqual(diff.getpixel((0, 0)), (255, 0, 128))
            self.assertEqual(diff.getpixel((1, 1)), (126, 0, 0))
