import test from 'node:test';
import assert from 'node:assert/strict';
import { createDirectStreamClient } from './client.ts';

class FakeSource {
    static opened: FakeSource[] = [];
    url: string;
    listeners = new Map<string, Array<(e: { data?: string }) => void>>();
    onerror: ((e?: unknown) => void) | null = null;
    closed = false;
    constructor(url: string) { this.url = url; FakeSource.opened.push(this); }
    addEventListener(type: string, fn: (e: { data?: string }) => void) {
        if (!this.listeners.has(type)) this.listeners.set(type, []);
        this.listeners.get(type)!.push(fn);
    }
    emit(type: string, data: unknown) {
        for (const fn of this.listeners.get(type) ?? []) fn({ data: JSON.stringify(data) });
    }
    close() { this.closed = true; }
}

const spec = { name: 'c', applyPatch: (doc: { n: number }, p: { n: number }) => ({ n: doc.n + p.n }) };


test('direct client uses cursor on reconnect and resets on snapshot', async () => {
    FakeSource.opened = [];
    const client = createDirectStreamClient({
        baseUrl: '/api/events',
        specs: [spec],
        EventSourceImpl: FakeSource as unknown as typeof EventSource,
        reconnectDelayMs: 5,
    });
    const docs: unknown[] = [];
    client.onDocument((_ch, doc) => docs.push(doc));
    client.setWatch(['c']);
    assert.equal(FakeSource.opened.length, 1);
    const src = FakeSource.opened[0];
    src.emit('c', { v: 1, kind: 'snapshot', channel: 'c', streamId: 's1', rev: 5, doc: { n: 1 } });
    src.emit('c', { v: 1, kind: 'patch', channel: 'c', streamId: 's1', base: 5, rev: 6, patch: { n: 2 } });
    assert.deepEqual(docs, [{ n: 1 }, { n: 3 }]);
    assert.equal(client.getState('c')?.offset, 6);

    src.onerror?.(new Error('drop'));
    await new Promise((resolve) => setTimeout(resolve, 20));
    assert.equal(FakeSource.opened.length, 2);
    assert.match(FakeSource.opened[1].url, /cursors=/);
    FakeSource.opened[1].emit('c', { v: 1, kind: 'snapshot', channel: 'c', streamId: 's1', rev: 8, doc: { n: 7 } });
    assert.deepEqual(docs.at(-1), { n: 7 });
    assert.equal(client.getState('c')?.offset, 8);
    client.close();
});

test('registry resync drops the cursor so the next frame is a snapshot', () => {
    FakeSource.opened = [];
    const client = createDirectStreamClient({
        baseUrl: '/api/events',
        specs: [spec],
        EventSourceImpl: FakeSource as unknown as typeof EventSource,
    });
    client.setWatch(['c']);
    FakeSource.opened[0].emit('c', { v: 1, kind: 'snapshot', channel: 'c', streamId: 's1', rev: 1, doc: { n: 0 } });
    client.resync('c');
    assert.equal(FakeSource.opened.length, 2);
    assert.doesNotMatch(FakeSource.opened[1].url, /cursors=/);
    client.close();
});

test('onEvent delivers the applied patch and state, not only the full document', () => {
    FakeSource.opened = [];
    const client = createDirectStreamClient({
        baseUrl: '/api/events',
        specs: [spec],
        EventSourceImpl: FakeSource as unknown as typeof EventSource,
    });
    const events: unknown[] = [];
    client.onEvent((channel, event) => events.push({ channel, kind: event.kind, state: event.state.doc, patch: event.frame.patch }));
    client.setWatch(['c']);
    FakeSource.opened[0].emit('c', { v: 1, kind: 'snapshot', channel: 'c', streamId: 's1', rev: 1, doc: { n: 1 } });
    FakeSource.opened[0].emit('c', { v: 1, kind: 'patch', channel: 'c', streamId: 's1', base: 1, rev: 2, patch: { n: 2 } });
    assert.deepEqual(events[0], { channel: 'c', kind: 'snapshot', state: { n: 1 }, patch: undefined });
    assert.deepEqual(events[1], { channel: 'c', kind: 'patch', state: { n: 3 }, patch: { n: 2 } });
    client.close();
});
