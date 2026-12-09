/**
 * draw.io mxfile unwrap + inflate.
 * Run: bun src/drawio/drawioXml.test.ts
 */
import { deflateSync } from 'fflate'
import { extractMxGraphModel, inflateDrawioPayload, plainLabelModel } from './drawioXml'

let failed = 0

function assert(cond: unknown, msg: string) {
  if (!cond) {
    failed++
    console.error('FAIL:', msg)
  } else {
    console.log('ok:', msg)
  }
}

const inner = '<mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/></root></mxGraphModel>'
const packed = btoa(String.fromCharCode(...deflateSync(new TextEncoder().encode(inner))))
assert(inflateDrawioPayload(packed).includes('<mxGraphModel'), 'inflates draw.io deflate+base64')
assert(
  extractMxGraphModel(`<mxfile><diagram id="x">${packed}</diagram></mxfile>`).includes('<mxCell id="0"'),
  'compressed diagram element inflates',
)

assert(extractMxGraphModel(inner) === inner, 'bare mxGraphModel passes through')
assert(
  extractMxGraphModel(`<mxfile><diagram>${inner}</diagram></mxfile>`).startsWith('<mxGraphModel'),
  'plain mxfile unwraps',
)
assert(!extractMxGraphModel(`<mxfile><diagram>${inner}</diagram></mxfile>`).includes('<mxfile'), 'strips mxfile wrapper')

// Labels as text: markup goes, line breaks stay, no tag can survive.
const cell = (value: string) => `<mxCell id="a" value="${value}" vertex="1" parent="1"/>`

assert(
  plainLabelModel(cell('Hello')).includes('value="Hello"'),
  'plain labels pass through',
)
assert(
  plainLabelModel(cell('line one&lt;br&gt;line two')).includes('value="line one&#10;line two"'),
  'a <br> becomes a line break',
)
assert(
  plainLabelModel(cell('&lt;b&gt;bold&lt;/b&gt; &lt;i&gt;italic&lt;/i&gt;')).includes('value="bold italic"'),
  'inline markup is dropped, its text kept',
)
assert(
  plainLabelModel(cell('&lt;script&gt;alert(1)&lt;/script&gt;kept')).includes('value="kept"'),
  'a script block is removed with its body',
)
assert(
  plainLabelModel(cell('&lt;img src=x onerror=&quot;alert(1)&quot;&gt;')).includes('value=""'),
  'an event-handler tag leaves no markup behind',
)
assert(
  plainLabelModel(cell('a &amp; b &quot;c&quot;')).includes('value="a &amp; b &quot;c&quot;"'),
  'entities are decoded once and re-escaped',
)
assert(
  plainLabelModel(cell('&lt;div&gt;one&lt;/div&gt;&lt;div&gt;two&lt;/div&gt;')).includes('value="one&#10;two"'),
  'blocks become their own lines',
)

try {
  extractMxGraphModel('not a diagram')
  assert(false, 'junk xml should throw')
} catch {
  assert(true, 'junk xml throws')
}

try {
  extractMxGraphModel('')
  assert(false, 'empty xml should throw')
} catch {
  assert(true, 'empty xml throws')
}

if (failed > 0) {
  console.error(`\n${failed} assertion(s) failed`)
  process.exit(1)
}
console.log('\ndrawioXml: all assertions passed')
