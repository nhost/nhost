"""Check Playwright PNG captures against lossless WebP baselines or refresh them."""

import argparse
import os
import shutil
import sys
import tempfile
from pathlib import Path

from PIL import Image, ImageChops

# A blurred backdrop can change thousands of pixels by one or two levels.
NOISE_FLOOR = 2
MAX_TOTAL_DELTA = 512
# Five x86_64 runs differed from the headers icon baseline by up to 55
# at two edge pixels. These still count toward the total and the hard cap.
OUTLIER_THRESHOLD = 40
MAX_OUTLIERS = 2
MAX_CHANNEL_DELTA = 64


def compare(expected, actual, diff_path=None):
    if expected.size != actual.size:
        return False, f"expected {expected.width}x{expected.height}, actual {actual.width}x{actual.height}"

    diff = ImageChops.difference(expected.convert("RGBA"), actual.convert("RGBA"))
    red, green, blue, alpha = diff.split()
    largest_delta = ImageChops.lighter(
        ImageChops.lighter(red, green), ImageChops.lighter(blue, alpha)
    )
    histogram = largest_delta.histogram()
    total = sum(delta * count for delta, count in enumerate(histogram) if delta > NOISE_FLOOR)
    outliers = sum(histogram[OUTLIER_THRESHOLD + 1 :])
    peak = max(delta for delta, count in enumerate(histogram) if count)
    matched = total <= MAX_TOTAL_DELTA and outliers <= MAX_OUTLIERS and peak <= MAX_CHANNEL_DELTA

    if diff_path is None or peak == 0:
        return matched, ""

    # Log tolerated differences too, so repeat runs can measure rendering noise.
    changed = sum(histogram[NOISE_FLOOR + 1 :])
    mask = largest_delta.point([255 if value > NOISE_FLOOR else 0 for value in range(256)])
    details = (
        f"{actual.width}x{actual.height}, changed={changed}, "
        f"total={total}/{MAX_TOTAL_DELTA}, peak={peak}/{MAX_CHANNEL_DELTA}, "
        f"above-{OUTLIER_THRESHOLD}={outliers}/{MAX_OUTLIERS}, bounds={mask.getbbox()}"
    )
    if not matched:
        highlighted = actual.convert("RGB").point(lambda value: value // 2)
        highlighted.paste((255, 0, 128), mask=mask)
        diff_path.parent.mkdir(parents=True, exist_ok=True)
        highlighted.save(diff_path)
    return matched, details


def copy_artifact(source, destination):
    if source.is_file():
        destination.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(source, destination)


def check(baselines, captures, files, report):
    problems = []
    for file in files:
        relative = file.with_suffix(".webp")
        baseline = baselines / relative
        capture = captures / file
        details = ""
        if not capture.is_file() or not capture.stat().st_size:
            problem = "Missing capture"
        elif not baseline.is_file() or not baseline.stat().st_size:
            problem = "Missing baseline"
        else:
            try:
                with (
                    Image.open(baseline, formats=["WEBP"]) as expected,
                    Image.open(capture, formats=["PNG"]) as actual,
                ):
                    matched, details = compare(expected, actual, report / "diff" / file)
                if matched:
                    if details:
                        print(f"Matched screenshot: {file} ({details})")
                    continue
                problem = "Changed screenshot"
            except (OSError, Image.DecompressionBombError) as error:
                problem, details = "Comparison failed", str(error)

        problems.append((file, problem, details))
        copy_artifact(baseline, report / "expected" / relative)
        copy_artifact(capture, report / "actual" / file)

    extras = {path.relative_to(captures) for path in captures.rglob("*.png") if path.is_file()} - set(files)
    for file in sorted(extras):
        problems.append((file, "Unexpected capture", ""))
        copy_artifact(captures / file, report / "actual" / file)

    if not problems:
        print(f"Verified {len(files)} screenshots against docs/public/images/")
        return 0

    for file, problem, details in problems:
        suffix = f" ({details})" if details else ""
        print(f"{problem}: {file}{suffix}", file=sys.stderr)
    if summary := os.environ.get("GITHUB_STEP_SUMMARY"):
        with Path(summary).open("a") as out:
            print("\n| Screenshot | Problem | Details |\n| --- | --- | --- |", file=out)
            for file, problem, details in problems:
                print(f"| {file} | {problem} | {details} |", file=out)
    print(f"Screenshot differences saved to {report}", file=sys.stderr)
    return 1


def refresh(baselines, captures, files):
    # Stage all encodes first so a missing or invalid PNG cannot partially refresh a suite.
    updates = []
    baselines.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=baselines) as tmp:
        for file in files:
            capture = captures / file
            if not capture.is_file() or not capture.stat().st_size:
                sys.exit(f"Missing screenshot: {file}")
            relative = file.with_suffix(".webp")
            baseline = baselines / relative
            with Image.open(capture, formats=["PNG"]) as actual:
                if baseline.is_file():
                    with Image.open(baseline, formats=["WEBP"]) as expected:
                        matched, _ = compare(expected, actual)
                    if matched:
                        continue
                staged = Path(tmp) / relative
                staged.parent.mkdir(parents=True, exist_ok=True)
                # PNG is faster for repeated stability checks. Encode only changed baselines as WebP.
                actual.save(staged, lossless=True, exact=True)
                updates.append((staged, baseline))

        for staged, baseline in updates:
            baseline.parent.mkdir(parents=True, exist_ok=True)
            staged.replace(baseline)
    print(f"Updated {len(updates)} of {len(files)} images in docs/public/images/")
    return 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--check", type=Path, metavar="REPORT_DIR")
    mode.add_argument("--refresh", action="store_true")
    parser.add_argument("baselines", type=Path)
    parser.add_argument("captures", type=Path)
    parser.add_argument("files", nargs="+", type=Path)
    args = parser.parse_args()
    for file in args.files:
        if file.is_absolute() or ".." in file.parts or file.suffix != ".png":
            parser.error(f"Expected a relative PNG capture path: {file}")
    if args.refresh:
        return refresh(args.baselines, args.captures, args.files)
    return check(args.baselines, args.captures, args.files, args.check)


if __name__ == "__main__":
    sys.exit(main())
