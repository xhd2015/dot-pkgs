import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
    cmdEscCancels,
    cmdPickAcceptable,
    cmdSearchAccepted,
    cmdSearchAppended,
    cmdSearchIdle,
    cmdSearchStart,
    cmdSuggestShown,
} from '../src/cmdPaletteSearch.ts'

const item = (command) => ({ command, source: 'history' })
const page = (items, total = items.length, candidates = 50) => ({
    items, offset: 0, limit: 20, total, candidates,
})

test('the current generation replaces the rows', () => {
    let state = cmdSearchStart(cmdSearchIdle(0), 3)
    state = cmdSearchAccepted(state, 3, page([item('gs'), item('git status')]))
    assert.deepEqual(state.items.map((row) => row.command), ['gs', 'git status'])
    assert.equal(state.total, 2)
    assert.equal(state.candidates, 50)
    assert.equal(state.searching, false)
})

test('a stale generation is rejected even when the query came back (A -> B -> A)', () => {
    // A: first query's answer is in flight.
    let state = cmdSearchStart(cmdSearchIdle(0), 1)
    // B: the user keeps typing, so the visible rows still belong to A.
    state = cmdSearchStart(state, 2)
    // A: the user deletes back to A. Same text, same offset, new generation.
    state = cmdSearchStart(state, 3)
    // The first A answer lands now. Its generation is 1, so it must not win.
    const next = cmdSearchAccepted(state, 1, page([item('stale')]))
    assert.equal(next, state)
    assert.equal(next.searching, true)
})

test('paging appends only the current generation at the current offset', () => {
    let state = cmdSearchAccepted(cmdSearchStart(cmdSearchIdle(0), 4), 4, page([item('a'), item('b')], 4))
    state = cmdSearchAppended(state, 4, 2, page([item('c')], 3, 50))
    assert.deepEqual(state.items.map((row) => row.command), ['a', 'b', 'c'])

    // Wrong offset: a page requested from another list cannot interleave.
    const wrongOffset = cmdSearchAppended(state, 4, 1, page([item('z')]))
    assert.equal(wrongOffset, state)

    // Stale generation: the page was requested before a refresh.
    const stale = cmdSearchAppended(state, 2, 3, page([item('z')]))
    assert.equal(stale, state)
})

test('a refresh keeps the previous rows visible while searching', () => {
    let state = cmdSearchAccepted(cmdSearchStart(cmdSearchIdle(0), 1), 1, page([item('gs')]))
    state = cmdSearchStart(state, 2)
    assert.deepEqual(state.items.map((row) => row.command), ['gs'])
    assert.equal(state.searching, true)
    assert.equal(state.gen, 2)
})

test('appending does not duplicate a command', () => {
    let state = cmdSearchAccepted(cmdSearchStart(cmdSearchIdle(0), 1), 1, page([item('gs')], 2))
    state = cmdSearchAppended(state, 1, 1, page([item('gs'), item('gsa')], 2))
    assert.deepEqual(state.items.map((row) => row.command), ['gs', 'gsa'])
})

test('Esc cancels a first page that has not answered yet', () => {
    // Nothing on screen yet, but the request is in flight: Esc must still
    // close the search instead of doing nothing until the answer arrives.
    assert.equal(cmdEscCancels(false, true), true)
    assert.equal(cmdEscCancels(false, false), false)
    assert.equal(cmdEscCancels(true, false), true)

    // After Esc the parent bumps the generation, so the late answer is
    // rejected by the same rule as a stale one.
    let state = cmdSearchStart(cmdSearchIdle(0), 1)
    state = cmdSearchIdle(2)
    assert.equal(cmdSearchAccepted(state, 1, page([item('gs')])), state)
    assert.equal(cmdSuggestShown('gs', 0, true), false)
})

test('a row kept on screen during a refresh is display-only', () => {
    assert.equal(cmdPickAcceptable(true), false)
    assert.equal(cmdPickAcceptable(false), true)
    assert.equal(cmdSuggestShown('gs', 3, false), true)
    assert.equal(cmdSuggestShown('', 3, false), false)
})
