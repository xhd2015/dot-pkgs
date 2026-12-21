import test from 'node:test';
import assert from 'node:assert/strict';
import { applyFrame, initialChannelState } from './reducer.ts';

const patch = (doc: { n: number }, p: { n: number }) => ({ n: doc.n + p.n });
const snapshot = { v: 1, kind: 'snapshot' as const, streamId: 's1', rev: 1, doc: { n: 1 } };
const patchFrame = (base: number, rev: number) => ({ v: 1, kind: 'patch' as const, streamId: 's1', base, rev, patch: { n: 1 } });

test('snapshot establishes offset and patch applies only contiguously', () => {
    let r = applyFrame(initialChannelState(), snapshot, patch);
    assert.equal(r.applied, true);
    assert.equal(r.state.offset, 1);
    r = applyFrame(r.state, patchFrame(1, 2), patch);
    assert.equal(r.applied, true);
    assert.deepEqual(r.state.doc, { n: 2 });
    assert.equal(r.state.offset, 2);
    // duplicate rev ignored
    const dup = applyFrame(r.state, patchFrame(1, 2), patch);
    assert.equal(dup.applied, false);
    assert.equal(dup.needsResync, false);
    // gap keeps old doc and asks for resync
    const gap = applyFrame(r.state, patchFrame(3, 4), patch);
    assert.equal(gap.applied, false);
    assert.equal(gap.needsResync, true);
    assert.deepEqual(gap.state.doc, { n: 2 });
    assert.equal(gap.state.offset, 2);
});

test('sync validates the current revision', () => {
    const first = applyFrame(initialChannelState(), snapshot, patch).state;
    const ok = applyFrame(first, { kind: 'sync', streamId: 's1', rev: 1 }, patch);
    assert.equal(ok.applied, true);
    const bad = applyFrame(first, { kind: 'sync', streamId: 's1', rev: 2 }, patch);
    assert.equal(bad.needsResync, true);
});

test('a new streamId snapshot resets the state', () => {
    const first = applyFrame(initialChannelState(), snapshot, patch).state;
    const second = applyFrame(first, { kind: 'snapshot', streamId: 's2', rev: 10, doc: { n: 9 } }, patch);
    assert.equal(second.applied, true);
    assert.equal(second.state.streamId, 's2');
    assert.equal(second.state.offset, 10);
    assert.deepEqual(second.state.doc, { n: 9 });
});
