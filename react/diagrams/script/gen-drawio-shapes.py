#!/usr/bin/env python3
"""Generate src/drawio/vendor/drawio-shapes.ts from draw.io's Shapes.js.

The classes are draw.io's own drawing code (Apache-2.0). They are rewritten from
mxGraph function-style classes into ES6 classes extending the maxGraph base
shapes, because an ES6 class constructor cannot be called with `.call(this)`.
Everything else stays as draw.io wrote it: the geometry, the comments, the
style keys. `mx-compat.ts` supplies the mxGraph names they still use.
"""
import re, sys

SRC = sys.argv[1]
OUT = sys.argv[2]
REGISTRY_NAMES = sys.argv[3:] if len(sys.argv) > 3 else []

skip = {'table','tableRow','tableLine','taperedArrow','mermaidBlockArrow','mermaidOdd','mermaidPerson',
        'mermaidSankeyLink','mermaidUsecaseActor','gitCherryPick','gitMergeCommit','gitTag','ishikawaHead',
        'smileyFace','mindmapBang'}

src = open(SRC).read()

def match_brace(s, open_idx):
    depth = 0; i = open_idx; n = len(s)
    while i < n:
        ch = s[i]
        if ch in '\'"':
            q = ch; i += 1
            while i < n:
                if s[i] == '\\': i += 2; continue
                if s[i] == q: break
                i += 1
        elif ch == '/' and i + 1 < n and s[i+1] == '/':
            nl = s.find('\n', i)
            if nl < 0: raise ValueError('unbalanced')
            i = nl; continue
        elif ch == '/' and i + 1 < n and s[i+1] == '*':
            end = s.find('*/', i + 2)
            if end < 0: raise ValueError('unbalanced')
            i = end + 1
        elif ch == '{':
            depth += 1
        elif ch == '}':
            depth -= 1
            if depth == 0: return open_idx, i
        i += 1
    raise ValueError('unbalanced braces')

def indent(text, tabs):
    pad = '\t' * tabs
    return ''.join((pad + line if line.strip() else '') + '\n' for line in text.strip('\n').split('\n'))

def dedent(text):
    lines = text.split('\n')
    while lines and not lines[0].strip():
        lines.pop(0)
    while lines and not lines[-1].strip():
        lines.pop()
    widths = [len(line) - len(line.lstrip('\t')) for line in lines if line.strip()]
    cut = min(widths) if widths else 0
    return '\n'.join(line[cut:] for line in lines)

regs = [(m.start(), m.group(1)) for m in re.finditer(r"mxCellRenderer\.registerShape\('([^']+)'", src)]

blocks = []
seen = {}
order = []
entries = []
for pos, registered in regs:
    fn = None
    for m in re.finditer(r"^\tfunction ([A-Za-z0-9_]+)\(", src[:pos], re.M):
        fn = m
    if not fn or registered in skip:
        continue
    name = fn.group(1)
    if name in seen:
        seen[name].append(registered)
        continue
    seen[name] = [registered]
    order.append(name)
    region_start = fn.start()
    region_end = src.index('\n', pos)
    region = src[region_start:region_end]

    # constructor
    cm = re.search(r'^\tfunction ' + name + r'\(([^)]*)\)', region, re.M)
    open_i = region.index('{', cm.end())
    body_start, body_end = match_brace(region, open_i)
    ctor_body = region[body_start + 1:body_end]

    ext = re.search(r'mxUtils\.extend\(' + name + r',\s*([A-Za-z0-9_.]+)\);', region)
    base = ext.group(1) if ext else None

    ctor_body = re.sub(r'\b(?:mx[A-Za-z0-9_]+|[A-Z][A-Za-z0-9_]*)\.call\(this\);[ \t]*\n?', '', ctor_body)

    rest = region[body_end + 1:]
    if base:
        rest = re.sub(r'\n\tmxUtils\.extend\(' + name + r',\s*[A-Za-z0-9_.]+\);\n', '\n', rest, count=1)
    rest = rest.split('mxCellRenderer.registerShape(')[0]

    members = []
    fields = []
    i = 0
    while True:
        mm = re.search(r'^\t' + name + r'\.prototype\.([A-Za-z0-9_]+)\s*=\s*', rest[i:], re.M)
        if not mm:
            break
        start = i + mm.start()
        between = rest[i:start]
        for line in between.split('\n'):
            if line.strip().startswith('//') or line.strip().startswith('*') or line.strip().startswith('/*'):
                members.append('\t' + line.strip().replace('\t', ' ' * 4))
        key = mm.group(1)
        pos2 = i + mm.end()
        if rest.startswith('function', pos2):
            fm = re.match(r'function\s*\(([^)]*)\)\s*', rest[pos2:])
            args = fm.group(1)
            ob = pos2 + fm.end()
            if rest[ob] != '{':
                ob = rest.index('{', ob)
            b0, b1 = match_brace(rest, ob)
            body = rest[b0 + 1:b1]
            after = b1 + 1
            if rest[after:after + 1] == ';':
                after += 1
            members.append('\t' + key + '(' + args + ') {')
            members.append(indent(dedent(body), 2))
            members.append('\t}')
            i = after
        else:
            semi = rest.index(';', pos2)
            value = rest[pos2:semi].strip()
            members.append('\t' + key + ' = ' + value + ';')
            fields.append((key, value))
            i = semi + 1

    ctor_args = cm.group(1)
    lines = []
    lines.append('\tclass ' + name + ((' extends ' + base) if base else '') + ' {')
    lines.append('\t\tconstructor(' + ctor_args + ') {')
    lines.append('\t\t\tsuper();')
    if ctor_body.strip():
        lines.append(indent(dedent(ctor_body), 3))
    lines.append('\t\t}')
    lines.extend(members)
    lines.append('\t}')
    if fields:
        # mxGraph kept these defaults on the prototype, and other classes read
        # them there (`SingleArrowShape.prototype.arrowWidth`); a class field
        # alone is instance-only, so the prototype copy is kept too.
        lines.append('')
        lines.append('\t// Prototype defaults: the values mxGraph shared across classes.')
        for field, field_value in fields:
            lines.append('\t' + name + '.prototype.' + field + ' = ' + field_value + ';')
    blocks.append('\n'.join(lines))

helpers = []

def grab_helper(name):
    m = re.search(r'^\tfunction ' + name + r'\(', src, re.M)
    if not m:
        return None
    open_i = src.index('{', m.end())
    b0, b1 = match_brace(src, open_i)
    return src[m.start():b1 + 1]

curved = grab_helper('addCurvedPath')
if curved:
    helpers.append(curved)

# Isometric shapes share two module constants in draw.io; their geometry is the
# constant, so it is copied with them.
helpers.append('\tconst tan30 = Math.tan(mxUtils.toRadians(30));')
helpers.append('\tconst tan30Dx = (0.5 - tan30) / 2;')

seq_icon = '''\t/** draw.io's makeSeqIcon: a lifeline icon drawn at a fixed size inside the
\t *  participant box. The original returns a function-style subclass; this is
\t *  the same drawing on an ES6 class. */
\tfunction makeSeqIcon(IconCtor, iconSize) {
\t\treturn class SeqIcon extends mxShape {
\t\t\ticonSize = iconSize;
\t\t\tpaintBackground(c, x, y, w, h) {
\t\t\t\tconst size = Math.min(this.iconSize, w, h);
\t\t\t\tconst cx = x + (w - size) / 2;
\t\t\t\tif (Object.prototype.hasOwnProperty.call(IconCtor.prototype, 'paintVertexShape')) {
\t\t\t\t\tIconCtor.prototype.paintVertexShape.call(this, c, cx, y, size, size);
\t\t\t\t} else {
\t\t\t\t\tIconCtor.prototype.paintBackground.call(this, c, cx, y, size, size);
\t\t\t\t\tif (typeof IconCtor.prototype.paintForeground === 'function') {
\t\t\t\t\t\tIconCtor.prototype.paintForeground.call(this, c, cx, y, size, size);
\t\t\t\t\t}
\t\t\t\t}
\t\t\t}
\t\t};
\t}
'''
if 'makeSeqIcon(' in '\n'.join(blocks):
    helpers.append(seq_icon)

header = '''// @ts-nocheck
/**
 * draw.io's own shape classes, vendored.
 *
 * GENERATED — do not edit. Regenerate with:
 *   python3 script/gen-drawio-shapes.py <path to drawio Shapes.js> src/drawio/vendor/drawio-shapes.ts
 *
 * Source: jgraph/drawio @ 9d42d1c, src/main/webapp/js/grapheditor/Shapes.js
 * (Apache-2.0; see NOTICE at the repository root).
 *
 * What changed in the port:
 *  - `function C() { Base.call(this); }; mxUtils.extend(C, Base)` became
 *    `class C extends Base { constructor() { super(); } }`, because an ES6 class
 *    constructor cannot be invoked with `.call(this)`.
 *  - `C.prototype.m = function () {}` became `m() {}` inside the class.
 *  - `mxCellRenderer.registerShape('name', C)` became the DRAWIO_SHAPES entry
 *    below, which `registerDrawioShapes()` applies to the shape registry.
 * The drawing code itself — geometry, comments, style keys — is untouched.
 */
import {
    mxActor, mxArrowConnector, mxCellRenderer, mxClient, mxConnector, mxConstants,
    mxCylinder, mxDoubleEllipse, mxEllipse, mxHexagon, mxObjectIdentity, mxPoint,
    mxRectangle, mxRectangleShape, mxRhombus, mxShape, mxSwimlane, mxUtils,
} from '../mx-compat';

'''

footer_prefix = '\nexport const DRAWIO_SHAPES: [string, any][] = [\n'
footer = '''];
'''
for name in order:
    for registered in seen[name]:
        entries.append("    ['" + registered + "', " + name + "],")
out = header + '\n'.join(helpers) + '\n\n' + '\n\n'.join(blocks) + footer_prefix + '\n'.join(entries) + '\n' + footer
open(OUT, 'w').write(out)
print('classes:', len(blocks), 'entries:', len(entries), 'bytes:', len(out))
