/**
 * Stencil packs and their registry keys.
 * Run: bun src/drawio/stencils/stencils.test.ts
 */
import { stencilKey } from './register'
import { DRAWIO_STENCIL_PACKS } from './packs.generated'

let failed = 0

function assert(cond: unknown, msg: string) {
  if (!cond) {
    failed++
    console.error('FAIL:', msg)
  } else {
    console.log('ok:', msg)
  }
}

assert(DRAWIO_STENCIL_PACKS.length === 4, 'four packs are vendored')
const names = DRAWIO_STENCIL_PACKS.map((pack) => pack.name).sort()
assert(names.join(',') === 'arrows,basic,bpmn,flowchart', `packs are ${names.join(',')}`)
for (const pack of DRAWIO_STENCIL_PACKS) {
  assert(pack.xml.includes('<shapes name="mxgraph.'), `${pack.name}: declares its mxgraph namespace`)
  assert((pack.xml.match(/<shape\b/g) ?? []).length > 20, `${pack.name}: holds its shapes`)
}

assert(stencilKey('mxgraph.basic', 'Document') === 'mxgraph.basic.document', 'a shape name is lower-cased')
assert(stencilKey('mxGraph.flowchart', 'Annotation 1') === 'mxgraph.flowchart.annotation_1', 'spaces become underscores')
assert(stencilKey('mxgraph.bpmn', 'Business Rule Task') === 'mxgraph.bpmn.business_rule_task', 'every word joins')
assert(stencilKey('mxgraph.basic.', 'start_2') === 'mxgraph.basic.start_2', 'a trailing dot is trimmed')

if (failed > 0) {
  console.error(`\n${failed} assertion(s) failed`)
  process.exit(1)
}
console.log('\nstencils: all assertions passed')
