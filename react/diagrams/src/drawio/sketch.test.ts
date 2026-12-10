/**
 * Which styles the hand-drawn port covers.
 * Run: bun src/drawio/sketch.test.ts
 */
import { modelUsesComic } from './sketch'

let failed = 0
function assert(cond: unknown, msg: string) {
  if (!cond) {
    failed++
    console.error('FAIL:', msg)
  } else {
    console.log('ok:', msg)
  }
}

assert(modelUsesComic('<mxCell style="rounded=0;comic=1;"/>') === true, 'comic=1 asks for the jiggle')
assert(modelUsesComic('<mxCell style="rounded=0;sketch=1;"/>') === false, 'sketch is not the comic path')
assert(modelUsesComic('<mxCell style="rounded=0;comic=0;"/>') === false, 'comic=0 does not')
assert(modelUsesComic('<mxCell style="rounded=0;"/>') === false, 'a plain style does not')

if (failed > 0) {
  console.error(`\n${failed} assertion(s) failed`)
  process.exit(1)
}
console.log('\nsketch: all assertions passed')
