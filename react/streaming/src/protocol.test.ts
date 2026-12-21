import test from 'node:test';
import assert from 'node:assert/strict';
import { appendEventsQuery, decodeCursors, encodeCursors, parseFrame } from './protocol.ts';

test('cursors round-trip through the query value', () => {
    const cursors = { 'board.activity': { streamId: 's1', rev: 42 } };
    const raw = encodeCursors(cursors);
    assert.deepEqual(decodeCursors(raw), cursors);
    assert.equal(decodeCursors(''), null);
    assert.throws(() => decodeCursors('not-json'));
});

test('events query carries channels, cursors and extra query', () => {
    const url = appendEventsQuery('/api/events?x=1', {
        channels: ['board.activity', 'session.activity'],
        cursors: { 'board.activity': { streamId: 's1', rev: 3 } },
        extraQuery: { ids: '1,2' },
    });
    assert.match(url, /^\/api\/events\?x=1&channels=board.activity,session.activity/);
    assert.match(url, /&cursors=/);
    assert.match(url, /&ids=1,2$/);
});

test('parseFrame validates version, kind and rev', () => {
    assert.equal(parseFrame('{"v":1,"kind":"sync","rev":2}').kind, 'sync');
    assert.throws(() => parseFrame('{"kind":"nope","rev":1}'));
    assert.throws(() => parseFrame('{"kind":"sync","rev":-1}'));
});
