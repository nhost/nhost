"""Biome config schemas match the Biome version that Nix builds."""

import os
import re
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
SCHEMA = re.compile(
    r'"\$schema"\s*:\s*"https://biomejs\.dev/schemas/(?P<version>[^/"]+)/schema\.json"'
)


class BiomeVersionTests(unittest.TestCase):
    def test_config_schemas_match_the_nix_biome_version(self):
        # ci/ci.nix sets this from pkgs.nhost.biome.version, which
        # nixops/overlays/js.nix pins.
        version = os.environ["BIOME_VERSION"]
        configs = sorted(
            path
            for name in ("biome.json", "biome.jsonc")
            for path in REPO.rglob(name)
        )
        checked = 0
        for path in configs:
            match = SCHEMA.search(path.read_text())
            if not match:
                continue
            checked += 1
            with self.subTest(config=str(path.relative_to(REPO))):
                self.assertEqual(
                    match["version"],
                    version,
                    f"update $schema to https://biomejs.dev/schemas/{version}/schema.json",
                )
        self.assertGreater(checked, 0, "no Biome config with a $schema found")


if __name__ == "__main__":
    unittest.main()
