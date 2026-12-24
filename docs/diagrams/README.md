# README diagrams

| Diagram | Answers | Follows |
|---|---|---|
| `functional.svg`, `functional-dark.svg` | how a license reaches an employee | `internal/service/` (`request.go`, `fulfil.go`, `jobs.go`, `purge.go`, `admin.go`) |
| `architecture.svg`, `architecture-dark.svg` | what the portal is made of | the folders, `Dockerfile`, `.gitlab-ci.yml`, `.github/workflows/`, `deploy/terraform/`, `cmd/gcalm/main.go` |

**[`gen.py`](gen.py) is the source** (layout as code, fixed seeds: a second run gives the same scenes). It writes the
`.excalidraw` scenes, which open on [excalidraw.com](https://excalidraw.com) for a look; [`render.py`](render.py)
exports each one to a self-contained SVG with Excalidraw's own exporter in headless Chrome. Do not edit the scenes or
the SVG files by hand: the next run overwrites them.

## Regenerate

Requirements: Python 3, Chrome or Chromium, and a tools folder that is not committed. Build it once, outside the
repository (Node.js and npm):

```sh
export EXCALIDRAW_TOOLS=$HOME/.cache/excalidraw-tools
mkdir -p "$EXCALIDRAW_TOOLS" && cd "$EXCALIDRAW_TOOLS"
npm init -y >/dev/null
npm install --no-fund --no-audit --save-exact \
  @excalidraw/excalidraw@0.18.0 react@18.3.1 react-dom@18.3.1 esbuild@0.25.12
printf '%s\n' 'export { exportToSvg } from "@excalidraw/excalidraw";' >entry.js
npx esbuild entry.js --bundle --minify --format=iife --global-name=ExcalidrawLib \
  --define:process.env.NODE_ENV='"production"' --define:import.meta.env='{}' \
  --define:import.meta.url='"http://localhost/"' --loader:.css=empty \
  --outfile=excalidraw.bundle.js
mkdir -p fonts && cp -R node_modules/@excalidraw/excalidraw/dist/prod/fonts/Excalifont fonts/
```

Then, from the root of the repository (`CHROME` defaults to the macOS location):

```sh
CHROME=/path/to/chrome make visuals
```

It also writes a 2x `.png` preview of each diagram (ignored by git): look at all four, and at one shrunk to a phone's
width, before committing.

## Rules

- Update a diagram in the same pull request as the change it describes, with the text that follows it in the
  [README](../../README.md).
- Generic labels: no organization, person, domain, project or account identifier; no count or version that goes stale.
- No third-party logo or brand mark (a product name in text is fine).
