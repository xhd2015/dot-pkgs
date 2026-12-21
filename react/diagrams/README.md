# @xhd2015/dot-pkgs-react-diagrams

Source-only React renderers for UML sequence diagrams, process flowcharts, and
draw.io mxfiles. Consumers import TypeScript; Vite compiles it. There is no
prebuilt ESM.

```ts
import { SequenceDiagram } from '@xhd2015/dot-pkgs-react-diagrams/sequence'
import { ProcessDiagram } from '@xhd2015/dot-pkgs-react-diagrams/process'
import { DrawioDiagram, DrawioViewport } from '@xhd2015/dot-pkgs-react-diagrams/drawio'
```

## draw.io preview

`DrawioDiagram` draws a file at a scale you choose: `fitMode="width"` grows with
the drawing (inline previews in a scrolling page), `fitMode="contain"` fills a
bounded pane.

`DrawioViewport` is the pane-filling, interactive version: it renders
`DrawioDiagram` with `fitMode="contain"` and `interactive`, and owns the Fit
pill. A pinch zooms about the fingers, a drag pans once zoomed, a double-tap /
double-click toggles fit ↔ fill height, and Fit returns to the fitted scale.

```tsx
<div style={{ height: 480 }}>
  <DrawioViewport xml={xml} htmlLabels={false} />
</div>
```

The host gives `.dpd-drawio-viewport` a bounded height (a fixed-height parent or
a `flex: 1` slot in a flex column); the viewport fills it. The Fit pill's
colours can be overridden through `--dpd-drawio-fit-bg`, `--dpd-drawio-fit-ink`,
`--dpd-drawio-fit-zoom-ink`, `--dpd-drawio-fit-border` and
`--dpd-drawio-fit-shadow` on a `className` passed to the viewport.
`onViewportChange` reports `{ scale, fitScale, zoom, zoomed }` when the zoom
changes (panning does not re-fire it), and the ref exposes `fit()`, `zoomIn()`
and `zoomOut()`.

A multi-page `.drawio` file shows a wrapping page strip above the canvas (every
page is visible without horizontal scrolling, with an `N / total` count). The
selected page is drawn on its own and starts at the fitted scale; a single-page
file has no page strip. `DrawioDiagram` takes `pageId` to draw one chosen page;
`extractDrawioPages(xml)` returns every page (`{ id, name, model }`).

## Labels

A draw.io label is HTML in the file (`html=1` is draw.io's own default). The
renderer puts it into the page, so `DrawioDiagram` takes `htmlLabels`:

```tsx
<DrawioDiagram xml={xml} htmlLabels={false} />   // viewers for files you did not write
```

`false` draws every label as plain text (SVG `<text>`), keeping `<br>` as a line
break and dropping the markup. Without it, a label may carry
`<img src=x onerror=…>` and run script in the host page's origin — so any host
that shows arbitrary files must pass `false`.

## Install

Like `go.mod replace`, wrk worktrees point at the brought tree:

```json
"@xhd2015/dot-pkgs-react-diagrams": "file:../../external/dot-pkgs/react/diagrams"
```

GitHub (root package.json re-exports this directory; pin a tag):

```json
"@xhd2015/dot-pkgs-react-diagrams": "github:xhd2015/dot-pkgs#v0.0.12"
```

Keep a Vite alias to `external/dot-pkgs/react/diagrams` when that folder exists so npm `file:` still hot-reloads.

## Tests

```sh
bun install
bun test
```
