"""Compare screenshot dimensions and RGBA pixels, not PNG encoding."""

import sys

from PIL import Image


def main(expected_path, actual_path):
    try:
        with (
            Image.open(expected_path, formats=["PNG"]) as expected,
            Image.open(actual_path, formats=["PNG"]) as actual,
        ):
            same = (
                expected.size == actual.size
                and expected.convert("RGBA").tobytes() == actual.convert("RGBA").tobytes()
            )
            return 0 if same else 1
    except (OSError, Image.DecompressionBombError) as error:
        print(f"Cannot compare screenshot PNGs: {error}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main(*sys.argv[1:]))
