/**
 * The draw.io shape registry and the names it draws.
 * Run: bun src/drawio/shapes.test.ts
 */
import { registerDefaultShapes, ShapeRegistry } from '@maxgraph/core'
import { drawioShapeNames, registerDrawioShapes } from './shapes'
import { registerDrawioShapeAliases } from './drawioStyles'

let failed = 0

function assert(cond: unknown, msg: string) {
  if (!cond) {
    failed++
    console.error('FAIL:', msg)
  } else {
    console.log('ok:', msg)
  }
}

// `Graph` registers maxGraph's own shapes; the module alone does not.
registerDefaultShapes()
registerDrawioShapes()
registerDrawioShapeAliases()

const names = drawioShapeNames()
assert(names.length >= 80, `registers draw.io's shapes (${names.length})`)
for (const name of ['process', 'document', 'card', 'cube', 'step', 'trapezoid', 'note', 'callout', 'dataStorage', 'umlActor', 'umlLifeline', 'seqBoundary', 'singleArrow', 'doubleArrow', 'partialRectangle']) {
  assert(ShapeRegistry.get(name) != null, `draws ${name}`)
}
assert(ShapeRegistry.get('umlBoundary') != null, 'draws umlBoundary')
assert(ShapeRegistry.get('process2') != null, 'a second registration of one class is kept')
assert(names.includes('cylinder3'), 'draw.io cylinder spelling is registered')
assert(ShapeRegistry.get('mxgraph.basic.document') == null, 'stencil names are not shape names')
// The maxGraph base shapes still draw.
for (const name of ['rectangle', 'ellipse', 'rhombus', 'cloud', 'actor']) {
  assert(ShapeRegistry.get(name) != null, `keeps ${name}`)
}

if (failed > 0) {
  console.error(`\n${failed} assertion(s) failed`)
  process.exit(1)
}
console.log('\nshapes: all assertions passed')
