import assert from 'node:assert/strict'
import test from 'node:test'
import {
    cmdFollowIds,
    cmdOptimisticRun,
    cmdRunDisplayStatus,
    cmdTranscriptRows,
} from '../src/cmdCatalog.ts'

const done = { command: 'git status', source: 'recent', runId: 'r-done', status: 'exited', exitCode: 0 }
const running = { command: 'wrk --push', source: 'recent', runId: 'r-run', status: 'running' }

/** The row a start puts on screen before the server has answered. */
function started(command, seq) {
    return cmdOptimisticRun(command, seq)
}

test('Enter puts a row on screen with no run id yet', () => {
    const row = started('wrk --push', 1)
    assert.equal(row.key, 'run-1')
    assert.equal(row.command, 'wrk --push')
    assert.equal(row.status, 'starting')
    assert.equal(row.runId, undefined, 'an optimistic row must not invent a run id')

    const rows = cmdTranscriptRows([], row)
    assert.equal(rows.length, 1)
    assert.equal(rows[0].key, 'run-1')
    assert.equal(rows[0].status, 'starting')
})

test('the row keeps its key when the run id arrives', () => {
    const row = { ...started('wrk --push', 1), runId: 'r-new', status: 'running' }
    const rows = cmdTranscriptRows([], row)
    assert.equal(rows.length, 1)
    assert.equal(rows[0].runId, 'r-new')
    assert.equal(rows[0].key, 'run-1', 'the key must not become the run id, or the card remounts')
})

test('the catalog catching up keeps one row and the client key', () => {
    const pending = { ...started('wrk --push', 1), runId: 'r-new', status: 'running' }
    const rows = cmdTranscriptRows([{ ...running, runId: 'r-new' }], pending)
    assert.equal(rows.length, 1, 'the catalog row and the optimistic row are the same run')
    assert.equal(rows[0].runId, 'r-new')
    assert.equal(rows[0].key, 'run-1')
    assert.equal(rows[0].status, 'running')
})

test('a settled run keeps the key it was born with after its pending row is gone', () => {
    const remembered = (runId) => (runId === 'r-new' ? 'run-1' : undefined)
    const rows = cmdTranscriptRows([{ ...running, runId: 'r-new' }], null, remembered)
    assert.equal(rows.length, 1)
    assert.equal(rows[0].key, 'run-1')
})

test('a failed start is not absorbed by an older run of the same command', () => {
    const history = { command: 'gs', source: 'recent', runId: 'r-old', status: 'exited', exitCode: 127 }
    const failed = { ...started('gs', 2), status: 'failed', error: 'request failed' }
    const rows = cmdTranscriptRows([history], failed)
    assert.equal(rows.length, 2, 'history is not this start')
    assert.equal(rows[0].runId, 'r-old')
    assert.equal(rows[1].key, 'run-2')
    assert.equal(rows[1].status, 'failed')
    assert.equal(rows[1].error, 'request failed')
})

test('a start whose answer was lost is swallowed by the newest running run of its command', () => {
    const lost = { ...started('wrk --push', 3), status: 'failed', error: 'timeout' }
    const rows = cmdTranscriptRows([{ ...running, runId: 'r-lost' }], lost)
    assert.equal(rows.length, 1, 'the run did start; one row, not two')
    assert.equal(rows[0].runId, 'r-lost')
    assert.equal(rows[0].key, 'run-3', 'the row the reader is watching does not remount')
})

test('transcript rows are painted oldest first', () => {
    const rows = cmdTranscriptRows([{ ...running, runId: 'r-new' }, done], null)
    assert.deepEqual(rows.map((row) => row.runId), ['r-done', 'r-new'])
    assert.deepEqual(rows.map((row) => row.key), ['r-done', 'r-new'])
})

test('follow ids are run ids only, never a client key', () => {
    const rows = cmdTranscriptRows([running], started('git status', 7))
    assert.deepEqual(cmdFollowIds(rows, ''), ['r-run'])
    assert.deepEqual(cmdFollowIds(rows, 'r-done'), ['r-run', 'r-done'])
    assert.ok(!cmdFollowIds(rows, '').includes('run-7'), 'a start with no id has nothing to follow')
    assert.deepEqual(cmdFollowIds([started('git status', 8)], ''), [])
})

test('a starting row paints as running', () => {
    assert.equal(cmdRunDisplayStatus({ status: 'starting' }), 'running')
    assert.equal(cmdRunDisplayStatus({ status: 'running' }), 'running')
    assert.equal(cmdRunDisplayStatus({ status: 'failed' }), 'failed')
})
