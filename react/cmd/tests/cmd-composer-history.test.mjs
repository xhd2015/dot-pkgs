import assert from 'node:assert/strict';
import test from 'node:test';
import {
    CMD_COMPOSER_HISTORY_CAP,
    cmdComposerHistoryKey,
    cmdComposerHistoryRecall,
    cmdComposerHistoryStash,
    parseCmdComposerHistory,
    readCmdComposerHistory,
    writeCmdComposerHistory,
} from '../src/cmdComposerHistory.ts';

test('stash prepends trim-nonempty commands and skips consecutive dupes', () => {
    assert.deepEqual(cmdComposerHistoryStash([], '  '), []);
    assert.deepEqual(cmdComposerHistoryStash([], ' git status '), ['git status']);
    assert.deepEqual(cmdComposerHistoryStash(['git status'], 'git status'), ['git status']);
    assert.deepEqual(cmdComposerHistoryStash(['git status'], 'ls'), ['ls', 'git status']);
    assert.deepEqual(cmdComposerHistoryStash(['ls', 'git status'], 'git status'), ['git status', 'ls', 'git status']);
});

test('stash keeps the newest 20 entries', () => {
    let history = [];
    for (let i = 0; i < CMD_COMPOSER_HISTORY_CAP + 5; i++) history = cmdComposerHistoryStash(history, 'cmd-' + i);
    assert.equal(history.length, CMD_COMPOSER_HISTORY_CAP);
    assert.equal(history[0], 'cmd-' + (CMD_COMPOSER_HISTORY_CAP + 4));
    assert.equal(history[CMD_COMPOSER_HISTORY_CAP - 1], 'cmd-5');
});

test('arrow up walks older history and down restores the live draft', () => {
    const history = ['ls', 'git status', 'npx tsc -b'];
    const up = cmdComposerHistoryRecall(history, 'draft', -1, 1);
    assert.deepEqual(up, { query: 'ls', index: 0 });
    const older = cmdComposerHistoryRecall(history, 'draft', 0, 1);
    assert.deepEqual(older, { query: 'git status', index: 1 });
    const down = cmdComposerHistoryRecall(history, 'draft', 0, -1);
    assert.deepEqual(down, { query: 'draft', index: -1 });
    const past = cmdComposerHistoryRecall(history, 'draft', -1, -1);
    assert.deepEqual(past, { query: 'draft', index: -1 });
    const end = cmdComposerHistoryRecall(history, 'draft', 2, 1);
    assert.deepEqual(end, { query: 'npx tsc -b', index: 2 });
    assert.deepEqual(cmdComposerHistoryRecall([], 'draft', -1, 1), { query: 'draft', index: -1 });
});

test('history storage key is per session, Cmd tab cwd and tab', () => {
    assert.equal(cmdComposerHistoryKey('dsh', 's1', '/tmp/a', 'cmd:1'), 'dotcmd.composerHistory\0dsh\0s1\0/tmp/a\0cmd:1');
    assert.notEqual(cmdComposerHistoryKey('dsh', 's1', '/tmp/a', 'cmd:1'), cmdComposerHistoryKey('dsh', 's1', '/tmp/a', 'cmd:2'));
    assert.notEqual(cmdComposerHistoryKey('dsh', 's1', '/tmp/a', 'cmd:1'), cmdComposerHistoryKey('dsh', 's1', '/tmp/b', 'cmd:1'));
    assert.deepEqual(parseCmdComposerHistory(null), []);
    assert.deepEqual(parseCmdComposerHistory('["ls","git status"]'), ['ls', 'git status']);
    assert.deepEqual(parseCmdComposerHistory('not json'), []);
});

/** A fresh localStorage per test: the ring round-trips through storage, not memory. */
function fakeStorage() {
    const store = new Map();
    globalThis.localStorage = {
        getItem: (key) => (store.has(key) ? store.get(key) : null),
        setItem: (key, value) => store.set(key, String(value)),
        removeItem: (key) => store.delete(key),
        clear: () => store.clear(),
    };
    return store;
}

test('two Cmd tabs recall their own rings, never each other', () => {
    fakeStorage();
    writeCmdComposerHistory('dsh', 's1', '/repo', 'cmd:1', ['git status']);
    writeCmdComposerHistory('dsh', 's1', '/repo', 'cmd:2', ['npm test']);
    assert.deepEqual(readCmdComposerHistory('dsh', 's1', '/repo', 'cmd:1'), ['git status']);
    assert.deepEqual(readCmdComposerHistory('dsh', 's1', '/repo', 'cmd:2'), ['npm test']);
    // A tab that was never used starts empty instead of inheriting a neighbour.
    assert.deepEqual(readCmdComposerHistory('dsh', 's1', '/repo', 'cmd:3'), []);
    // `cd` still starts a fresh ring inside the same tab.
    assert.deepEqual(readCmdComposerHistory('dsh', 's1', '/repo/sub', 'cmd:1'), []);
});

test('the first Cmd tab adopts a ring stored before tabs had an address', () => {
    const store = fakeStorage();
    // The pre-tab key: runner, sessionId and cwd only.
    store.set('dotcmd.composerHistory\0dsh\0s1\0/repo', JSON.stringify(['legacy run']));
    assert.deepEqual(readCmdComposerHistory('dsh', 's1', '/repo', 'cmd:1'), ['legacy run']);
    // Adopted once, write-through: the old key is no longer needed.
    assert.deepEqual(JSON.parse(store.get('dotcmd.composerHistory\0dsh\0s1\0/repo\0cmd:1')), ['legacy run']);
    // A later tab does not adopt it, so the upgrade does not seed a duplicate ring.
    assert.deepEqual(readCmdComposerHistory('dsh', 's1', '/repo', 'cmd:2'), []);
    // A tab that already has its own ring never falls back to the legacy one.
    writeCmdComposerHistory('dsh', 's1', '/repo', 'cmd:1', ['newer']);
    assert.deepEqual(readCmdComposerHistory('dsh', 's1', '/repo', 'cmd:1'), ['newer']);
});

test('a refused storage still leaves an in-memory ring to read back', () => {
    globalThis.localStorage = {
        getItem: () => { throw new Error('denied'); },
        setItem: () => { throw new Error('denied'); },
    };
    assert.deepEqual(readCmdComposerHistory('dsh', 's1', '/repo', 'cmd:1'), []);
    assert.doesNotThrow(() => writeCmdComposerHistory('dsh', 's1', '/repo', 'cmd:1', ['ls']));
});
