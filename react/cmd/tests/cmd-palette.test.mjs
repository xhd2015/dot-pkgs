import assert from 'node:assert/strict'
import test from 'node:test'
import {
    cmdCdRunPath,
    cmdChronologicalRecent,
    cmdHighlight,
    cmdHistoryEmptyLimit,
    cmdIsCdQuery,
    cmdLastPathToken,
    cmdFollowIds,
    cmdLiveRun,
    cmdPaletteRows,
    cmdRecentText,
    cmdReplaceLastToken,
    cmdRunStatusClass,
    cmdRunStatusText,
    filterCmdCatalog,
    freeCmdCommand,
    mergeCmdCatalog,
} from '../src/cmdCatalog.ts'

const recent = [
    { command: 'npm test', source: 'recent', status: 'exited', exitCode: 0 },
    { command: 'wrk --bring dot-pkgs', source: 'recent', status: 'exited', exitCode: 2 },
]

const commands = [
    { command: 'npm run build', source: 'commands', detail: 'eluc-react' },
    { command: 'npm test', source: 'commands', detail: 'root' },
    { command: 'make check', source: 'commands', detail: 'Makefile' },
]

test('shell history sits between recent runs and workspace commands', () => {
    const history = [
        { command: 'git status', source: 'history', detail: 'zsh' },
        { command: 'npm test', source: 'history', detail: 'zsh' },
    ]
    const merged = mergeCmdCatalog(recent, commands, history)
    assert.deepEqual(merged.map((item) => item.command), [
        'npm test',
        'wrk --bring dot-pkgs',
        'git status',
        'npm run build',
        'make check',
    ])
    assert.equal(merged[0].source, 'recent')
    assert.equal(merged[2].source, 'history')
})

test('an empty query keeps only the newest history rows', () => {
    const history = Array.from({ length: cmdHistoryEmptyLimit + 5 }, (_, i) => (
        { command: 'h-' + i, source: 'history' }
    ))
    const merged = mergeCmdCatalog([], [{ command: 'npm run build', source: 'commands' }], history)
    const empty = filterCmdCatalog(merged, '')
    assert.equal(empty.filter((item) => item.source === 'history').length, cmdHistoryEmptyLimit)
    assert.equal(empty[0].command, 'h-0')
    assert.equal(empty[cmdHistoryEmptyLimit - 1].command, 'h-' + (cmdHistoryEmptyLimit - 1))
    assert.ok(empty.some((item) => item.command === 'npm run build'))
    assert.deepEqual(filterCmdCatalog(merged, 'h-24').map((item) => item.command), ['h-24'])
})

test('each cmd execution keeps its own row', () => {
    const merged = mergeCmdCatalog(
        [
            { command: 'echo twice', source: 'recent', runId: 'b', status: 'exited' },
            { command: 'echo twice', source: 'recent', runId: 'a', status: 'exited' },
        ],
        [{ command: 'echo twice', source: 'commands' }],
    )
    assert.equal(merged.length, 2)
    assert.equal(merged[0].runId, 'b')
    assert.equal(merged[1].runId, 'a')
})

test('recent runs paint oldest-first in the transcript', () => {
    const rows = cmdChronologicalRecent([
        { command: 'newer', source: 'recent', runId: 'b' },
        { command: 'older', source: 'recent', runId: 'a' },
        { command: 'ghost', source: 'recent' },
    ])
    assert.deepEqual(rows.map((item) => item.runId), ['a', 'b'])
})

test('the live run is the running recent row, or the one matching lastRunId', () => {
    const items = [
        { command: 'sleep 1', source: 'recent', runId: 'live', status: 'running' },
        { command: 'echo done', source: 'recent', runId: 'old', status: 'exited', exitCode: 0 },
    ]
    assert.equal(cmdLiveRun(items)?.runId, 'live')
    assert.equal(cmdLiveRun(items, 'old')?.runId, 'old')
})

test('follow ids cover every running run plus the expanded card', () => {
    const items = [
        { command: 'a', source: 'recent', runId: 'one', status: 'running' },
        { command: 'b', source: 'recent', runId: 'two', status: 'running' },
        { command: 'c', source: 'recent', runId: 'done', status: 'exited', exitCode: 0 },
    ]
    assert.deepEqual(cmdFollowIds(items, ''), ['one', 'two'])
    assert.deepEqual(cmdFollowIds(items, 'done'), ['one', 'two', 'done'])
    assert.deepEqual(cmdFollowIds(items, 'one'), ['one', 'two'])
})

test('recent commands come first and are listed once', () => {
    const merged = mergeCmdCatalog(recent, commands)
    assert.deepEqual(merged.map((item) => item.command), [
        'npm test',
        'wrk --bring dot-pkgs',
        'npm run build',
        'make check',
    ])
    // The recent row wins, so its status survives the merge.
    assert.equal(merged[0].source, 'recent')
    assert.equal(merged[0].status, 'exited')
})

test('merging trims commands and drops empty ones', () => {
    const merged = mergeCmdCatalog(
        [{ command: '  npm test  ', source: 'recent' }],
        [{ command: 'npm test', source: 'commands' }, { command: '   ', source: 'commands' }],
    )
    assert.equal(merged.length, 1)
    assert.equal(merged[0].command, 'npm test')
})

test('an empty query lists everything', () => {
    const merged = mergeCmdCatalog(recent, commands)
    assert.equal(filterCmdCatalog(merged, '').length, merged.length)
    assert.equal(filterCmdCatalog(merged, '   ').length, merged.length)
})

test('fuzzy search matches characters in order across the command', () => {
    const merged = mergeCmdCatalog(recent, commands)
    // w-r-k then b: the space in the query is part of the subsequence.
    assert.deepEqual(filterCmdCatalog(merged, 'wrk b').map((item) => item.command), ['wrk --bring dot-pkgs'])
    assert.deepEqual(filterCmdCatalog(merged, 'npb').map((item) => item.command), ['npm run build'])
    assert.deepEqual(filterCmdCatalog(merged, 'zzz'), [])
})

test('highlighting marks exactly the matched characters', () => {
    const segments = cmdHighlight('wrk b', 'wrk --bring dot-pkgs')
    assert.equal(segments.map((segment) => segment.text).join(''), 'wrk --bring dot-pkgs')
    assert.deepEqual(
        segments.filter((segment) => segment.hit).map((segment) => segment.text).join(''),
        'wrk b',
    )
    // One segment per run, not per character.
    assert.ok(segments.length <= 4)
})

test('highlighting falls back to the plain text', () => {
    assert.deepEqual(cmdHighlight('', 'npm test'), [{ text: 'npm test', hit: false }])
    assert.deepEqual(cmdHighlight('zzz', 'npm test'), [{ text: 'npm test', hit: false }])
    assert.deepEqual(cmdHighlight('npm', ''), [])
})

test('a typed command is runnable unless it is already listed', () => {
    const merged = mergeCmdCatalog(recent, commands)
    assert.equal(freeCmdCommand('', merged), '')
    assert.equal(freeCmdCommand('   ', merged), '')
    assert.equal(freeCmdCommand('npm test', merged), '')
    assert.equal(freeCmdCommand('  npm test  ', merged), '')
    assert.equal(freeCmdCommand('git status', merged), 'git status')
})

test('palette rows carry their highlight segments', () => {
    const rows = cmdPaletteRows([{ command: 'make check', source: 'commands' }], 'make')
    assert.equal(rows.length, 1)
    assert.equal(rows[0].command, 'make check')
    assert.equal(rows[0].segments.filter((segment) => segment.hit).map((segment) => segment.text).join(''), 'make')
    // The server already matched and ranked the rows, so the palette renders
    // them as given: no second filter, and an empty query marks nothing.
    const all = cmdPaletteRows(mergeCmdCatalog(recent, commands), '')
    assert.equal(all.length, 4)
    assert.ok(all.every((row) => row.segments.every((segment) => !segment.hit)))
})

test('server spans are the highlight, even for anchored queries', () => {
    // `'gs` contains no apostrophe in any command: re-filtering on the client
    // would drop every row and move the marker off the occurrence that scored.
    const rows = cmdPaletteRows([{
        command: 'xgs gs', source: 'history',
        spans: [{ text: 'xgs ', matched: false }, { text: 'gs', matched: true }],
    }], "'gs")
    assert.equal(rows.length, 1)
    assert.deepEqual(rows[0].segments, [{ text: 'xgs ', hit: false }, { text: 'gs', hit: true }])
})

test('run status text distinguishes success from failure', () => {
    assert.equal(cmdRunStatusText({ status: 'running' }), 'Running')
    assert.equal(cmdRunStatusText({ status: 'exited', exitCode: 0 }), 'Done')
    assert.equal(cmdRunStatusText({ status: 'exited', exitCode: 1 }), 'Exited 1')
    assert.equal(cmdRunStatusText({ status: 'stopped' }), 'Stopped')
    assert.equal(cmdRunStatusText({ status: 'abandoned' }), 'Interrupted')
    assert.equal(cmdRunStatusText({ status: 'failed' }), 'Failed')
    assert.equal(cmdRunStatusText({ status: 'failed', exitCode: 127 }), 'Failed · 127')
    assert.equal(cmdRunStatusClass({ status: 'exited', exitCode: 0 }), 'exited')
    assert.equal(cmdRunStatusClass({ status: 'exited', exitCode: 1 }), 'failed')
    assert.equal(cmdRunStatusClass({ status: 'stopped' }), 'stopped')
})

test('recent rows summarise the last outcome', () => {
    assert.equal(cmdRecentText({ command: 'npm test', source: 'recent', status: 'exited', exitCode: 0 }), 'ok')
    assert.equal(cmdRecentText({ command: 'npm test', source: 'recent', status: 'exited', exitCode: 2 }), 'exit 2')
    assert.equal(cmdRecentText({ command: 'npm test', source: 'recent', status: 'running' }), 'running')
    assert.equal(cmdRecentText({ command: 'npm test', source: 'recent', status: 'stopped' }), 'stopped')
    assert.equal(cmdRecentText({ command: 'npm test', source: 'recent', status: 'abandoned' }), 'interrupted')
    assert.equal(cmdRecentText({ command: 'npm test', source: 'recent', status: 'failed' }), 'failed')
    // Project commands explain where they came from instead.
    assert.equal(cmdRecentText({ command: 'npm run build', source: 'commands', detail: 'eluc-react' }), 'eluc-react')
    assert.equal(cmdRecentText({ command: 'npm run build', source: 'commands' }), '')
    assert.equal(cmdRecentText({ command: 'git status', source: 'history', detail: 'zsh' }), 'zsh')
    assert.equal(cmdRecentText({ command: 'git status', source: 'history' }), 'history')
})

test('cd and last-token path completion keep the command prefix', () => {
    assert.equal(cmdIsCdQuery('cd src'), true)
    assert.equal(cmdIsCdQuery('go run ./cmd/'), false)
    assert.equal(cmdLastPathToken('cd src'), 'src')
    assert.equal(cmdLastPathToken('go run ./cmd/'), './cmd/')
    assert.equal(cmdReplaceLastToken('cd src', 'src/api'), 'cd src/api')
    assert.equal(cmdReplaceLastToken('go run ./cmd/', './cmd/server'), 'go run ./cmd/server')
    assert.equal(cmdCdRunPath('cd src'), 'src')
    assert.equal(cmdCdRunPath('cd src && ls'), undefined)
    const rows = cmdPaletteRows([
        { command: 'src', source: 'dir' },
        { command: 'git status', source: 'history' },
    ], 'cd src')
    assert.equal(rows[0].source, 'dir')
    assert.equal(rows.length, 2)
})
