# @xhd2015/dot-pkgs-react-diagrams

Source-only React renderers for UML sequence diagrams, process flowcharts, and
draw.io mxfiles. Consumers import TypeScript; Vite compiles it. There is no
prebuilt ESM.

```ts
import { SequenceDiagram } from '@xhd2015/dot-pkgs-react-diagrams/sequence'
import { ProcessDiagram } from '@xhd2015/dot-pkgs-react-diagrams/process'
import { DrawioDiagram } from '@xhd2015/dot-pkgs-react-diagrams/drawio'
```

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
