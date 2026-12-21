import test from 'node:test';
import assert from 'node:assert/strict';
import { applyFrame, initialChannelState, type ChannelSpec } from './reducer.ts';

const patch = (doc: { n: number }, p: { n: number }) => ({ n: doc.n + p.n });
const spec: ChannelSpec<{ n: number }, { n: number }> = { name: 'c', applyPatch: patch };
const snapshot = { v: 1, kind: 'snapshot' as const, streamId: 's1', rev: 1, doc: { n: 1 } };
const patchFrame = (base: number, rev: number) => ({ v: 1, kind: 'patch' as const, streamId: 's1', base, rev, patch: { n: 1 } });

test('snapshot establishes offset and patch applies only contiguously', () => {
    let r = applyFrame(initialChannelState(), snapshot, spec);
    assert.equal(r.applied, true);
    assert.equal(r.state.offset, 1);
    r = applyFrame(r.state, patchFrame(1, 2), spec);
    assert.equal(r.applied, true);
    assert.deepEqual(r.state.doc, { n: 2 });
    assert.equal(r.state.offset, 2);
    // duplicate rev ignored
    const dup = applyFrame(r.state, patchFrame(1, 2), spec);
    assert.equal(dup.applied, false);
    assert.equal(dup.needsResync, false);
    // gap keeps old doc and asks for resync
    const gap = applyFrame(r.state, patchFrame(3, 4), spec);
    assert.equal(gap.applied, false);
    assert.equal(gap.needsResync, true);
    assert.deepEqual(gap.state.doc, { n: 2 });
    assert.equal(gap.state.offset, 2);
});

test('sync validates the current revision', () => {
    const first = applyFrame(initialChannelState(), snapshot, spec).state;
    const ok = applyFrame(first, { kind: 'sync', streamId: 's1', rev: 1 }, spec);
    assert.equal(ok.applied, true);
    const bad = applyFrame(first, { kind: 'sync', streamId: 's1', rev: 2 }, spec);
    assert.equal(bad.needsResync, true);
});

test('a new streamId snapshot resets the state', () => {
    const first = applyFrame(initialChannelState(), snapshot, spec).state;
    const second = applyFrame(first, { kind: 'snapshot', streamId: 's2', rev: 10, doc: { n: 9 } }, spec);
    assert.equal(second.applied, true);
    assert.equal(second.state.streamId, 's2');
    assert.equal(second.state.offset, 10);
    assert.deepEqual(second.state.doc, { n: 9 });
});

test('a state codec converts snapshots, applies semantic patches and re-encodes snapshots', () => {
    const spec = {
        name: 'c',
        fromSnapshot: (doc: unknown) => ({ n: (doc as { n: number }).n }),
        applyPatch: (state: { n: number }, p: { add: number }) => ({ n: state.n + p.add }),
        toSnapshot: (state: { n: number }) => ({ n: state.n }),
    };
    let r = applyFrame(initialChannelState<{ n: number }, { add: number }>(), snapshot, spec);
    assert.deepEqual(r.state.doc, { n: 1 });
    r = applyFrame(r.state, { v: 1, kind: 'patch', streamId: 's1', base: 1, rev: 2, patch: { add: 4 } }, spec);
    assert.deepEqual(r.state.doc, { n: 5 });
    assert.deepEqual(spec.toSnapshot!(r.state.doc!), { n: 5 });
});
