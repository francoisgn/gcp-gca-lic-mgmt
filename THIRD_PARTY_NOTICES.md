# Third-party notices

| Component | Usage | License |
|---|---|---|
| [Chart.js](https://www.chartjs.org) 4.5.0 | Vendored in `internal/web/static/vendor/` (charts of the observability page) | MIT — see `internal/web/static/vendor/chart.js-LICENSE.md` |
| [Catppuccin](https://catppuccin.com) Mocha palette | Colour values of the design system (`app.css`, `DESIGN.md`), style of the illustration | MIT |
| [belayline-agentic-harness](https://github.com/francoisgn/belayline-agentic-harness) `scripts/repo-settings.py` | Ported and extended as `scripts/repo-settings.py` (repository settings applied by CI; not part of the binary or the image) | MIT — Copyright (c) 2026 francoisgn and Belayline contributors; license text below |
| Roboto, Open Sans, Lato, Roboto Mono | Loaded at runtime from Google Fonts (not redistributed) | Apache-2.0 / SIL OFL 1.1 |
| [JetBrains Mono](https://github.com/JetBrains/JetBrainsMono) (Latin subset) | Redistributed in `docs/assets/src/fonts/` and embedded in `docs/assets/banner.svg` and `docs/assets/social-preview.html` (README banner and social preview; not part of the binary or the image) | SIL OFL 1.1 — see `docs/assets/src/fonts/OFL.txt` |
| [Excalifont](https://plus.excalidraw.com/excalifont) (glyph subset), Copyright (c) 2024 by Excalidraw | Embedded in the SVG files of `docs/diagrams/` (README diagrams; not part of the binary or the image) | [SIL OFL 1.1](https://openfontlicense.org) |
| Go modules listed in `go.mod` (Google Cloud client libraries, pgx, yaml.v3, golang.org/x/…) | Compiled into the binary | Apache-2.0, BSD-3-Clause or MIT — see each module |

`go-licenses report ./...` lists the exact license of every Go dependency.

## MIT license of `scripts/repo-settings.py` (belayline-agentic-harness)

`scripts/repo-settings.py` is derived from the file of the same name of belayline-agentic-harness. The original parts are used under the following license; the changes made here are under Apache-2.0.

```text
MIT License

Copyright (c) 2026 francoisgn and Belayline contributors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
