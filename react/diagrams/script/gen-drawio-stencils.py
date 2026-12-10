#!/usr/bin/env python3
"""Generate src/drawio/stencils/packs.generated.ts from draw.io's stencil packs.

The packs are draw.io's own shape definitions (Apache-2.0; see NOTICE). They are
fetched from the same origin draw.io serves them from, then embedded verbatim so
the renderer works offline.
"""
import sys, urllib.request

PACKS = sys.argv[1].split(',') if len(sys.argv) > 1 else ['basic', 'arrows', 'flowchart', 'bpmn']
OUT = sys.argv[2] if len(sys.argv) > 2 else 'src/drawio/stencils/packs.generated.ts'
BASE = 'https://app.diagrams.net/stencils/{name}.xml'

out = '''/**
 * draw.io's built-in stencil libraries, verbatim.
 *
 * GENERATED — do not edit. Regenerate with script/gen-drawio-stencils.py.
 * Source: https://app.diagrams.net/stencils/<name>.xml (jgraph/drawio, Apache-2.0;
 * see NOTICE). Each pack declares `<shapes name="mxgraph.<pack>">` and shapes by
 * name, which is exactly the key draw.io writes in a cell style:
 * `shape=mxgraph.basic.document`.
 */
export type DrawioStencilPack = { name: string; xml: string };

export const DRAWIO_STENCIL_PACKS: DrawioStencilPack[] = [
'''
for name in PACKS:
    xml = urllib.request.urlopen(BASE.format(name=name), timeout=60).read().decode()
    if '`' in xml or '${' in xml:
        raise SystemExit(f'{name}: XML contains a template-literal sequence')
    out += "    {\n        name: '%s',\n        xml: String.raw`%s`,\n    },\n" % (name, xml)
    print(name, len(xml), 'bytes')
out += '];\n'
open(OUT, 'w').write(out)
print('wrote', OUT, len(out), 'bytes')
