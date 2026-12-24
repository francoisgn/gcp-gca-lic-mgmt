# README banner and social preview

| Output | Used by |
|---|---|
| [`../banner.png`](../banner.png) (2560×720, a 1280×360 source at 2x, transparent corners) | the top of the [README](../../../README.md) |
| [`../social-preview.png`](../social-preview.png) (1280×640) | the repository's social preview, uploaded by hand: *Settings → General → Social preview* |

Both show the same drawing and the same name: an isometric desk in the family of the portal's landing illustration
([`scripts/gen-hero.mjs`](../../../scripts/gen-hero.mjs): same projection, palette and beige 1980s hardware). The
pawns are the employees, the CRT is the portal, the tray of keycaps is the seat pool; one seat is on its way to an
employee.

## Source of truth

**[`gen-visuals.mjs`](gen-visuals.mjs) is the source.** It writes `../banner.svg` and `../social-preview.html`
(one drawing, two layouts), which are generated and self-contained: do not edit them by hand.

| File | Role |
|---|---|
| `gen-visuals.mjs` | The drawing, the texts and the two layouts (Node.js, no dependency) |
| `render-visuals.sh` | Runs the generator, then renders both PNGs with headless Chrome |
| `fonts/JetBrainsMono-latin.woff2`, `fonts/OFL.txt` | JetBrains Mono (Latin subset, variable weight) and its licence, SIL OFL 1.1; embedded in both sources, so nothing is fetched at render time |

## Regenerate

Requirements: Node.js 20 or later, and Chrome or Chromium.

```sh
docs/assets/src/render-visuals.sh        # CHROME=/path/to/chrome to override the browser
```

Then look at both PNGs, and at the social preview shrunk to 400×200: it must stay readable at that size.

## Rules

- English; no secret, no personal data, no real organization or person.
- No third-party logo or brand mark (a product name in text is fine).
- No count, version or feature list: the images change when the intent of the project changes, not at a release.
- The banner is a dark card with transparent corners, so it reads on GitHub's light and dark pages.
