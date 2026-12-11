import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// GraphiQL reads its colors as OKLCH triplets and the dashboard's tokens are
// HSL triplets, which CSS can't convert inside var(). globals.css gives each
// GraphiQL color the OKLCH value of the dashboard token named in its comment.
const css = readFileSync(
  resolve(process.cwd(), 'src/styles/globals.css'),
  'utf8',
);

interface Declaration {
  name: string;
  value: string;
  token?: string;
}

function getBlock(selector: RegExp) {
  const block = css.match(selector)?.[1];

  if (block === undefined) {
    throw new Error(`globals.css has no block matching ${selector}`);
  }

  return block;
}

// `--name: value;`, with the token it copies when a comment names one.
function getDeclarations(block: string): Declaration[] {
  return Array.from(
    block.matchAll(
      /(--[\w-]+):\s*([^;]+);(?:[ \t]*\/\*\s*(--[\w-]+)\s*\*\/)?/g,
    ),
    ([, name, value, token]) => ({ name, value: value.trim(), token }),
  );
}

function toLinear(channel: number) {
  return channel <= 0.04045
    ? channel / 12.92
    : ((channel + 0.055) / 1.055) ** 2.4;
}

/**
 * An HSL triplet (`210 5.71% 11%`) as the OKLCH triplet GraphiQL reads, written
 * the way globals.css writes it: lightness to 2 decimals, chroma to 3, hue to
 * 1, and hue 0 without chroma. sRGB to OKLab uses Björn Ottosson's matrices.
 */
function hslToOklch(hsl: string) {
  const [hue, saturation, lightness] = hsl
    .replace('deg', '')
    .split(/\s+/)
    .map(Number.parseFloat);
  const s = saturation / 100;
  const l = lightness / 100;
  const amount = s * Math.min(l, 1 - l);
  const channel = (n: number) => {
    const k = (n + hue / 30) % 12;

    return toLinear(l - amount * Math.max(-1, Math.min(k - 3, 9 - k, 1)));
  };
  const [r, g, b] = [channel(0), channel(8), channel(4)];

  const lms = [
    0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b,
    0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b,
    0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b,
  ].map(Math.cbrt);
  const okL =
    0.2104542553 * lms[0] + 0.793617785 * lms[1] - 0.0040720468 * lms[2];
  const okA =
    1.9779984951 * lms[0] - 2.428592205 * lms[1] + 0.4505937099 * lms[2];
  const okB =
    0.0259040371 * lms[0] + 0.7827717662 * lms[1] - 0.808675766 * lms[2];

  const chroma = Number(Math.hypot(okA, okB).toFixed(3));
  const degrees = ((Math.atan2(okB, okA) * 180) / Math.PI + 360) % 360;
  const okHue = chroma === 0 ? 0 : Number(degrees.toFixed(1)) % 360;

  return `${Number((okL * 100).toFixed(2))}% ${chroma} ${okHue}`;
}

describe.each([
  {
    theme: 'light',
    graphiql: /^\.light \.graphiql-themed \.graphiql-container \{([^}]*)\}/m,
    dashboard: /^\s*:root \{([^}]*)\}/m,
  },
  {
    theme: 'dark',
    graphiql: /^\.dark \.graphiql-themed \.graphiql-container \{([^}]*)\}/m,
    dashboard: /^\s*\.dark \{([^}]*)\}/m,
  },
])('GraphiQL colors in the $theme theme', ({ graphiql, dashboard }) => {
  const tokens = new Map(
    getDeclarations(getBlock(dashboard)).map(({ name, value }) => [
      name,
      value,
    ]),
  );

  it.each(getDeclarations(getBlock(graphiql)))(
    '$name is $token in OKLCH',
    ({ value, token }) => {
      // Each value names its token, or nothing would check it.
      expect(token).toBeDefined();
      expect([...tokens.keys()]).toContain(token);
      expect(value).toBe(hslToOklch(tokens.get(token ?? '') ?? ''));
    },
  );
});
