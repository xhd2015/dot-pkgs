export function initialChannelState() {
    return { streamId: null, offset: 0, doc: null, status: 'idle' };
}
export function applyFrame(state, frame, spec) {
    if (frame.kind === 'snapshot') {
        if (frame.doc === undefined || frame.streamId == null || frame.streamId === '') {
            return { state: { ...state, status: 'resyncing' }, applied: false, needsResync: true };
        }
        const value = spec.fromSnapshot ? spec.fromSnapshot(frame.doc) : frame.doc;
        return {
            state: {
                streamId: frame.streamId,
                offset: frame.rev,
                doc: value,
                status: 'live',
            },
            applied: true,
            needsResync: false,
        };
    }
    if (frame.kind === 'sync') {
        if (state.doc == null || frame.streamId !== state.streamId || frame.rev !== state.offset) {
            return { state: { ...state, status: 'resyncing' }, applied: false, needsResync: true };
        }
        return { state: { ...state, status: 'live' }, applied: true, needsResync: false };
    }
    // patch
    if (frame.rev <= state.offset) {
        return { state, applied: false, needsResync: false };
    }
    if (state.doc == null ||
        state.streamId == null ||
        frame.streamId !== state.streamId ||
        typeof frame.base !== 'number' ||
        frame.base !== state.offset ||
        frame.rev !== state.offset + 1 ||
        frame.patch === undefined) {
        return { state: { ...state, status: 'resyncing' }, applied: false, needsResync: true };
    }
    const doc = spec.applyPatch(state.doc, frame.patch);
    return {
        state: {
            streamId: state.streamId,
            offset: frame.rev,
            doc,
            status: 'live',
        },
        applied: true,
        needsResync: false,
    };
}
