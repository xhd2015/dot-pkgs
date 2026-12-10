/**
 * drawio's named stylesheet: the bare-token shapes it resolves.
 * Run: bun src/drawio/drawioStyles.test.ts
 */
import { parseDrawioStyles } from './drawioStyles'
import { DRAWIO_DEFAULT_STYLES } from './drawio-default-styles'

let failed = 0

function assert(cond: unknown, msg: string) {
  if (!cond) {
    failed++
    console.error('FAIL:', msg)
  } else {
    console.log('ok:', msg)
  }
}

const styles = parseDrawioStyles(DRAWIO_DEFAULT_STYLES)
const style = (name: string) => styles.get(name) as Record<string, unknown> | undefined

assert(styles.size >= 30, `parses the whole table (${styles.size} named styles)`)
assert(style('ellipse')?.shape === 'ellipse', 'bare `ellipse` resolves to the ellipse shape')
assert(style('rhombus')?.shape === 'rhombus', 'bare `rhombus` resolves to the rhombus shape')
assert(style('triangle')?.shape === 'triangle', 'bare `triangle` resolves to the triangle shape')
assert(style('swimlane')?.shape === 'swimlane', 'bare `swimlane` resolves to the swimlane shape')
assert(style('swimlane')?.startSize === '23', 'the swimlane keeps drawio default header size')
assert(style('ellipse')?.perimeter === 'ellipsePerimeter', 'the named styles carry their perimeter')
assert(style('edgeLabel')?.fontSize === '11', 'extend inherits from the parent style')
assert(style('edgeLabel')?.align === 'left', 'extend inherits every parent key')
assert(style('blue')?.fillColor === '#DAE8FC', 'colour presets are named styles too')
assert(!styles.has('defaultVertex'), 'drawio defaultVertex is not applied (it would paint rectangles black)')
assert(!styles.has('defaultEdge'), 'drawio defaultEdge is not applied')

// A style the table does not name stays unresolved rather than becoming a rectangle.
assert(style('no-such-style') === undefined, 'unknown names are not invented')

if (failed > 0) {
  console.error(`\n${failed} assertion(s) failed`)
  process.exit(1)
}
console.log('\ndrawioStyles: all assertions passed')
