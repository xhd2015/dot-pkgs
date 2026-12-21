/**
 * draw.io mxfile unwrap + inflate.
 * Run: bun src/drawio/drawioXml.test.ts
 */
import { deflateSync } from 'fflate'
import { extractDrawioPages, extractMxGraphModel, inflateDrawioPayload, plainLabelModel } from './drawioXml'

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

const pageModel = (label: string) =>
  `<mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/><mxCell id="c" value="${label}" vertex="1" parent="1"/></root></mxGraphModel>`
const pagePacked = (label: string) => btoa(String.fromCharCode(...deflateSync(new TextEncoder().encode(pageModel(label)))))

// Every <diagram> is a page: compressed pages inflate independently, plain
// pages never bleed into the next page's model.
const compressedPages = extractDrawioPages(
  `<mxfile>` +
    `<diagram id="p1" name="Overview">${pagePacked('PAGE-ONE')}</diagram>` +
    `<diagram id="p2" name="A &amp; B">${pagePacked('PAGE-TWO')}</diagram>` +
    `<diagram id="p3">${pagePacked('PAGE-THREE')}</diagram>` +
  `</mxfile>`,
)
assert(compressedPages.length === 3, 'a three-page compressed mxfile yields three pages')
assert(compressedPages[0].id === 'p1' && compressedPages[0].name === 'Overview', 'page id and name are kept')
assert(compressedPages[1].name === 'A & B', 'page name entities are decoded')
assert(compressedPages[2].name === 'Page 3', 'an unnamed page keeps a readable fallback name')
assert(compressedPages[1].model.includes('PAGE-TWO') && !compressedPages[1].model.includes('PAGE-ONE'), 'each compressed page inflates its own model')
assert(extractMxGraphModel(`<mxfile><diagram id="only">${pagePacked('FIRST')}</diagram><diagram id="next">${pagePacked('SECOND')}</diagram></mxfile>`).includes('FIRST'), 'extractMxGraphModel stays the first page')

const plainPages = extractDrawioPages(
  `<mxfile>` +
    Array.from({ length: 7 }, (_, index) => `<diagram id="d${index + 1}" name="Page-${index + 1}">${pageModel(`PLAIN-${index + 1}`)}</diagram>`).join('') +
  `</mxfile>`,
)
assert(plainPages.length === 7, 'a seven-page plain mxfile yields seven pages')
assert(plainPages.every((page, index) => page.model.includes(`PLAIN-${index + 1}`) && page.model.includes('<mxGraphModel')), 'every plain page has its own complete model')
assert(plainPages[3].model.split('<mxGraphModel').length === 2, 'a plain page model does not span into the next page')
assert(extractDrawioPages(inner).length === 1 && extractDrawioPages(inner)[0].model === inner, 'a bare mxGraphModel is one page')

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
