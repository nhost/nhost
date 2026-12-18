/**
 * A country's flag as an emoji, from its two letter code ("DE" → 🇩🇪). Every
 * region gets a flag without anyone having to design one.
 */
export default function getFlagEmoji(countryCode: string) {
  return countryCode
    .toUpperCase()
    .replace(/[A-Z]/g, (letter) =>
      String.fromCodePoint(0x1f1e6 + letter.charCodeAt(0) - 65),
    );
}
