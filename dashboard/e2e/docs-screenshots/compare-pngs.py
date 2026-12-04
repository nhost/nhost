"""Compare screenshot pixels while allowing small rendering differences."""

import sys

from PIL import Image, ImageChops

# Allow some margin around the observed x86_64 rendering noise: up to 66
# differing pixels per image, and a peak channel delta of 10.
MAX_CHANGED_PIXELS = 128
MAX_CHANNEL_DELTA = 12


def pixels_match(expected, actual):
    if expected.size != actual.size:
        return False

    diff = ImageChops.difference(expected.convert("RGBA"), actual.convert("RGBA"))
    red, green, blue, alpha = diff.split()
    largest_delta = ImageChops.lighter(
        ImageChops.lighter(red, green), ImageChops.lighter(blue, alpha)
    )
    histogram = largest_delta.histogram()
    return (
        sum(histogram[1:]) <= MAX_CHANGED_PIXELS
        and not any(histogram[MAX_CHANNEL_DELTA + 1 :])
    )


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
