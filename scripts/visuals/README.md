# Visuals

Regenerates the two images of the repository from code:

| Output | Used by |
|---|---|
| [`docs/architecture.svg`](../../docs/architecture.svg) | the README and the wiki |
| [`docs/social-preview.png`](../../docs/social-preview.png) | the repository's social preview (1280×640, uploaded by hand in the repository settings) |
| [`docs/architecture.excalidraw`](../../docs/architecture.excalidraw), [`docs/social-preview.excalidraw`](../../docs/social-preview.excalidraw) | anyone who wants to open the drawings on [excalidraw.com](https://excalidraw.com) |

## Regenerate

Requirements: Node.js 20 or later with `npm`, and the Chromium build of the pinned Playwright version.

```bash
cd scripts/visuals
npm ci                            # pinned versions, from package-lock.json
npx playwright install chromium   # once; skip it where Playwright's browsers are already installed
npm run render                    # updates the files of docs/ that changed
npm run check                     # renders again and compares with docs/, exit 1 on a difference
```

`make visuals` at the root of the repository runs `npm ci` and `npm run render`.

The script loads Playwright with `require('playwright')`: the copy installed by `npm ci` first, otherwise one
found through `NODE_PATH` (a global install). Nothing is downloaded while rendering: the page is served from
`127.0.0.1` with Excalidraw's fonts taken from `node_modules`.

## Source of truth

**The spec files are the source; everything in `docs/` listed above is generated.** Do not edit the `.excalidraw`
files or the SVG by hand: the next render overwrites them.

| File | Role |
|---|---|
| `architecture.spec.cjs`, `social-preview.spec.cjs` | The drawings: boxes, texts, arrows, colours, and what Excalidraw cannot store (below) |
| `lib.cjs` | Shared helpers and the palette (dark sketch, three-stop gradient accent, four-pointed sparkle) |
| `seeds.json` | The roughness seed of each element, in order: the exact wobble of every hand-drawn stroke |
| `render.cjs` | Bundles Excalidraw (`entry.js`) with esbuild, runs its own exporter in headless Chromium, post-processes, writes `docs/` |
| `package.json`, `package-lock.json` | Pinned versions of Excalidraw, esbuild, React and Playwright |

How one render goes:

1. A spec builds Excalidraw skeleton elements; `convertToExcalidrawElements` turns them into a scene.
2. Ids, seeds, version nonces and timestamps are fixed (Excalidraw would draw them at random or from the clock).
3. `exportToSvg` produces the SVG, Excalifont embedded; `serializeAsJSON` produces the `.excalidraw` scene.
4. Post-export step: gradients and the background wash are added to the SVG.
5. The social preview SVG is rasterised to PNG through an `<img>`; the SVG itself is not kept.

### What the `.excalidraw` files do not contain

Excalidraw has no gradient and no layered background, so two things exist only in the specs and in the exported
images:

- **Gradient strokes and fills** (title underline, sparkles, portal boxes). In the scene they carry a plain
  fallback colour (`#847ace`, or the one given to `grad()`).
- **The background wash** (soft radial glows behind the drawing). The scene only has the flat background colour.

An export made from excalidraw.com therefore gives the same drawing without these two effects. It is fine for a
quick look, not for the committed images.

## Determinism

With the pinned versions, two renders give the same bytes for the SVG and the `.excalidraw` files: nothing random
is left, the fonts come from the pinned Excalidraw package and the label sizes are measured with them. This was
checked with the pinned Chromium build on Linux; another browser version could measure a label differently.

The PNG is a browser screenshot: its pixels are stable for a given Chromium build, its bytes depend on the PNG
encoder of that build. So `render` and `check` compare PNG **pixels** and leave the committed file alone when
they are unchanged ("identical pixels, other PNG encoding"). After a Playwright upgrade, text anti-aliasing may
move a few pixels: look at the image, then commit it.

## Changing a drawing

Edit the spec, run `npm run render`, look at the result, commit the spec and the generated files together.

- An element added at the end of a spec gets a seed derived from its id; `seeds.json` needs no change.
- An element inserted in the middle shifts the seeds of the ones after it (they are matched by position): their
  strokes are redrawn with another wobble. Add a number at the same position in `seeds.json` to keep them.
- To redraw one stroke, change its number in `seeds.json`.
