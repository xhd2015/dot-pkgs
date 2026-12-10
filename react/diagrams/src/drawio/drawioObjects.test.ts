/**
 * draw.io's <object>/<UserObject> wrappers, folded into their mxCell.
 * Run: bun src/drawio/drawioObjects.test.ts
 */
import { decodeLinkStyleValue, drawioObjectAttributes, linkStyleValue, normalizeDrawioObjects } from './drawioObjects'

let failed = 0
function assert(cond: unknown, msg: string) {
  if (!cond) {
    failed++
    console.error('FAIL:', msg)
  } else {
    console.log('ok:', msg)
  }
}

const attrs = drawioObjectAttributes({ id: 'cell-7', label: 'PM 需求', link: 'https://example.com/spec', tooltip: 'x' })
assert(attrs.id === 'cell-7', 'the wrapper id is kept')
assert(attrs.label === 'PM 需求', 'the label is the cell value')
assert(attrs.link === 'https://example.com/spec', 'the link is read from the wrapper')

assert(linkStyleValue('https://e.com/a;b') === 'https://e.com/a%3Bb', 'a semicolon cannot split the style')
assert(decodeLinkStyleValue('https://e.com/a%3Bb') === 'https://e.com/a;b', 'and it is decoded again')
assert(linkStyleValue('https://e.com/x"y') === 'https://e.com/x%22y', 'a quote cannot break the attribute')

// Without a DOM parser the model is passed through (SSR, tests).
assert(normalizeDrawioObjects('<mxGraphModel/>') === '<mxGraphModel/>', 'a model without wrappers is untouched')
assert(normalizeDrawioObjects('<object label="a"><mxCell/></object>').includes('object'), 'no DOM parser: unchanged')

if (failed > 0) {
  console.error(`\n${failed} assertion(s) failed`)
  process.exit(1)
}
console.log('\ndrawioObjects: all assertions passed')
