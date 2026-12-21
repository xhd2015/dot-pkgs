import test from 'node:test';
import assert from 'node:assert/strict';
import { createSharedEventsHub, type EventsPort, type EventsSourceHandle } from './sharedWorkerCore.ts';

class FakeSource implements EventsSourceHandle {
    static opened: FakeSource[] = [];
    url: string;
    listeners = new Map<string, Array<(e: { data?: string }) => void>>();
    error: (() => void) | null = null;
    closed = false;
    constructor(url: string) { this.url = url; FakeSource.opened.push(this); }
    addEventListener(type: string, fn: (e: { data?: string }) => void) {
        if (!this.listeners.has(type)) this.listeners.set(type, []);
        this.listeners.get(type)!.push(fn);
    }
    emit(type: string, data: unknown) {
        for (const fn of this.listeners.get(type) ?? []) fn({ data: JSON.stringify(data) });
    }
    setErrorHandler(fn: (() => void) | null) { this.error = fn; }
    close() { this.closed = true; }
}

function port() {
    return {
        sent: [] as any[],
        onmessage: null as ((e: { data: unknown }) => void) | null,
        postMessage(message: unknown) { this.sent.push(message); },
        receive(message: unknown) { this.onmessage?.({ data: message }); },
    };
}

const spec = { c: (doc: { n: number }, p: { n: number }) => ({ n: doc.n + p.n }) };

test('one connection serves all tabs; a new tab gets a synthetic snapshot', () => {
    FakeSource.opened = [];
    const hub = createSharedEventsHub({ specs: [{ name: 'c', applyPatch: spec.c }], openSource: (url) => new FakeSource(url) });
    const a = port();
    const b = port();
    hub.attach(a);
    hub.attach(b);
    a.receive({ type: 'watch', baseUrl: '/api/events', channels: ['c'], extraQuery: { ids: '1' } });
    assert.equal(hub.connectionUrls()[0], '/api/events?channels=c&ids=1');
    const src = FakeSource.opened[0];
    src.emit('c', { v: 1, kind: 'snapshot', channel: 'c', streamId: 's1', rev: 1, doc: { n: 1 } });
    assert.equal(a.sent.filter((m) => m.type === 'frame').length, 1);

    b.receive({ type: 'watch', baseUrl: '/api/events', channels: ['c'], extraQuery: { ids: '2' } });
    assert.match(hub.connectionUrls()[0], /^\/api\/events\?channels=c&cursors=/);
    assert.match(hub.connectionUrls()[0], /&ids=1,2$/);
    assert.equal(b.sent.filter((m) => m.type === 'frame').length, 1);
    assert.equal(b.sent[0].frame.kind, 'snapshot');

    a.receive({ type: 'bye' });
    b.receive({ type: 'bye' });
    assert.equal(hub.clientCount(), 0);
    assert.deepEqual(hub.connectionUrls(), []);
});

test('a gap triggers a reconnect with the last applied cursor', async () => {
    FakeSource.opened = [];
    const hub = createSharedEventsHub({ specs: [{ name: 'c', applyPatch: spec.c }], openSource: (url) => new FakeSource(url), reconnectDelayMs: 5 });
    const p = port();
    hub.attach(p);
    p.receive({ type: 'watch', baseUrl: '/api/events', channels: ['c'] });
    const src = FakeSource.opened[0];
    src.emit('c', { v: 1, kind: 'snapshot', channel: 'c', streamId: 's1', rev: 1, doc: { n: 0 } });
    // patch with wrong base triggers reconnect using rev 1
    src.emit('c', { v: 1, kind: 'patch', channel: 'c', streamId: 's1', base: 5, rev: 6, patch: { n: 1 } });
    assert.equal(src.closed, true);
    await new Promise((resolve) => setTimeout(resolve, 20));
    assert.equal(FakeSource.opened.length, 2);
    assert.match(FakeSource.opened[1].url, /cursors=/);
});

test('a new tab snapshot is encoded from the codec state', () => {
    FakeSource.opened = [];
    const stateSpec = {
        name: 'c',
        fromSnapshot: (doc: unknown) => ({ n: (doc as { n: number }).n }),
        applyPatch: (state: { n: number }, p: { add: number }) => ({ n: state.n + p.add }),
        toSnapshot: (state: { n: number }) => ({ n: state.n }),
    };
    const hub = createSharedEventsHub({ specs: [stateSpec as any], openSource: (url) => new FakeSource(url) });
    const a = port();
    const b = port();
    hub.attach(a);
    a.receive({ type: 'watch', baseUrl: '/api/events', channels: ['c'] });
    const src = FakeSource.opened[0];
    src.emit('c', { v: 1, kind: 'snapshot', channel: 'c', streamId: 's1', rev: 1, doc: { n: 2 } });
    src.emit('c', { v: 1, kind: 'patch', channel: 'c', streamId: 's1', base: 1, rev: 2, patch: { add: 3 } });
    hub.attach(b);
    b.receive({ type: 'watch', baseUrl: '/api/events', channels: ['c'] });
    const frame = b.sent.find((m) => m.type === 'frame');
    assert.deepEqual(frame.frame.doc, { n: 5 });
    assert.equal(frame.frame.kind, 'snapshot');
});
