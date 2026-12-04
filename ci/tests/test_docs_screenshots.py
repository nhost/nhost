"""Offline checks for the documentation screenshot comparison."""

import subprocess
import tempfile
import unittest
from pathlib import Path

from PIL import Image, PngImagePlugin

from test_ci_contracts import REPO, WORKFLOWS, load, triggers

VERIFY = REPO / "dashboard/e2e/docs-screenshots/verify-screenshots.sh"


class DocsScreenshotWorkflowTests(unittest.TestCase):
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


class DocsScreenshotTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.baseline = Path(tmp.name) / "baseline"
        self.generated = Path(tmp.name) / "generated"
        self.report = Path(tmp.name) / "report"
        self.baseline.mkdir()
        self.generated.mkdir()

    def compare(self, *files):
        return subprocess.run(
            ["bash", VERIFY, self.baseline, self.generated, self.report, *files],
            capture_output=True,
            text=True,
            check=False,
        )

    def test_exact_match_does_not_create_difference_artifact(self):
        baseline = self.baseline / "same.png"
        Image.new("RGB", (2, 2), "red").save(baseline)
        (self.generated / "same.png").write_bytes(baseline.read_bytes())
        result = self.compare("same.png")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(self.report.exists())

    def test_same_pixels_pass_with_different_png_encoding(self):
        baseline = self.baseline / "same.png"
        generated = self.generated / "same.png"
        image = Image.new("RGB", (4, 4), "red")
        metadata = PngImagePlugin.PngInfo()
        metadata.add_text("Comment", "Checked-in screenshot")
        image.save(baseline, compress_level=0, pnginfo=metadata)
        image.convert("RGBA").save(generated, compress_level=9)

        self.assertNotEqual(baseline.read_bytes(), generated.read_bytes())
        result = self.compare("same.png")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(self.report.exists())

    def test_accepts_total_delta_of_512_with_a_peak_of_16(self):
        image = Image.new("RGBA", (16, 16), (100, 100, 100, 255))
        image.save(self.baseline / "noise.png")
        for index in range(242):
            delta = 16 if index < 2 else 2
            image.putpixel(divmod(index, 16), (100 + delta, 100 - delta, 100, 255))
        image.save(self.generated / "noise.png")

        result = self.compare("noise.png")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(self.report.exists())

    def test_rejects_total_delta_of_513_even_if_each_pixel_differs_by_1(self):
        image = Image.new("RGB", (32, 32), (100, 100, 100))
        image.save(self.baseline / "noise.png")
        for index in range(513):
            image.putpixel(divmod(index, 32), (101, 100, 100))
        image.save(self.generated / "noise.png")

        result = self.compare("noise.png")
        self.assertEqual(result.returncode, 1)
        self.assertIn("Changed screenshot: noise.png", result.stderr)

    def test_different_dimensions_fail_even_with_the_same_number_of_pixels(self):
        Image.new("RGB", (2, 2), "red").save(self.baseline / "resized.png")
        Image.new("RGB", (4, 1), "red").save(self.generated / "resized.png")

        result = self.compare("resized.png")
        self.assertEqual(result.returncode, 1)
        self.assertIn("Changed screenshot: resized.png", result.stderr)

    def test_reports_changed_missing_and_unexpected_images_without_updating_baseline(self):
        baseline = self.baseline / "changed.png"
        generated = self.generated / "changed.png"
        image = Image.new("RGB", (2, 2), "red")
        image.save(baseline)
        image.putpixel((0, 0), (238, 0, 0))
        image.save(generated)
        image.save(self.baseline / "not captured.png")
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
        self.assertFalse((self.baseline / "not checked in.png").exists())
        self.assertEqual((self.report / "actual/changed.png").read_bytes(), generated.read_bytes())
        self.assertEqual((self.report / "expected/changed.png").read_bytes(), before)
        self.assertTrue((self.report / "actual/unexpected.png").is_file())
