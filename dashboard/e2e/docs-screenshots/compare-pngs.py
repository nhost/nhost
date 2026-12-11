"""Compare screenshot pixels while allowing small rendering differences."""

import sys

from PIL import Image, ImageChops

# Repeat x86_64 renders can differ at individual antialiased icon pixels
# by up to 38. Keep the aggregate budget small to catch wider changes.
MAX_TOTAL_DELTA = 512
MAX_CHANNEL_DELTA = 40


def pixels_match(expected, actual):
    if expected.size != actual.size:
        return False

    diff = ImageChops.difference(expected.convert("RGBA"), actual.convert("RGBA"))
    red, green, blue, alpha = diff.split()
    largest_delta = ImageChops.lighter(
        ImageChops.lighter(red, green), ImageChops.lighter(blue, alpha)
    )
    histogram = largest_delta.histogram()
    total_delta = sum(delta * count for delta, count in enumerate(histogram))
    return total_delta <= MAX_TOTAL_DELTA and not any(histogram[MAX_CHANNEL_DELTA + 1 :])


def main(expected_path, actual_path):
    try:
        with (
            Image.open(expected_path, formats=["PNG"]) as expected,
            Image.open(actual_path, formats=["PNG"]) as actual,
        ):
            return 0 if pixels_match(expected, actual) else 1
    except (OSError, Image.DecompressionBombError) as error:
        print(f"Cannot compare screenshot PNGs: {error}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main(*sys.argv[1:]))
