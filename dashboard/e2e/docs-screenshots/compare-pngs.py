"""Compare screenshot pixels while allowing small rendering differences."""

import sys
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


def pixels_match(expected, actual, diff_path=None):
    if expected.size != actual.size:
        if diff_path is not None:
            print(f"expected {expected.width}x{expected.height}, actual {actual.width}x{actual.height}")
        return False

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
        return matched

    # Log tolerated differences too, so repeat runs can measure rendering noise.
    changed = sum(histogram[NOISE_FLOOR + 1 :])
    mask = largest_delta.point([255 if value > NOISE_FLOOR else 0 for value in range(256)])
    print(
        f"{actual.width}x{actual.height}, changed={changed}, "
        f"total={total}/{MAX_TOTAL_DELTA}, peak={peak}/{MAX_CHANNEL_DELTA}, "
        f"above-{OUTLIER_THRESHOLD}={outliers}/{MAX_OUTLIERS}, bounds={mask.getbbox()}"
    )
    if not matched:
        highlighted = actual.convert("RGB").point(lambda value: value // 2)
        highlighted.paste((255, 0, 128), mask=mask)
        diff_path.parent.mkdir(parents=True, exist_ok=True)
        highlighted.save(diff_path)
    return matched


def main(expected_path, actual_path, diff_path=None):
    try:
        with (
            Image.open(expected_path, formats=["PNG"]) as expected,
            Image.open(actual_path, formats=["PNG"]) as actual,
        ):
            return 0 if pixels_match(expected, actual, diff_path) else 1
    except (OSError, Image.DecompressionBombError) as error:
        print(f"Cannot compare screenshot PNGs: {error}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main(*map(Path, sys.argv[1:])))
