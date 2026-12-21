import type { Frame } from './protocol.ts';

export type ChannelStatus = 'idle' | 'syncing' | 'live' | 'resyncing';

export type ChannelState<TState = unknown, TPatch = unknown> = {
    streamId: string | null;
    offset: number;
    doc: TState | null;
    status: ChannelStatus;
};

export type ApplyPatch<TState, TPatch> = (state: TState, patch: TPatch) => TState;

export type ChannelSpec<TState = any, TPatch = any> = {
    name: string;
    fromSnapshot?: (doc: unknown) => TState;
    applyPatch: ApplyPatch<TState, TPatch>;
    toSnapshot?: (state: TState) => unknown;
};

export type StreamEvent<TState = any, TPatch = any> = {
    kind: 'snapshot' | 'patch' | 'sync';
    frame: Frame;
    state: ChannelState<TState, TPatch>;
};

export type FrameResult<TState, TPatch> = {
    state: ChannelState<TState, TPatch>;
    applied: boolean;
    needsResync: boolean;
};

export function initialChannelState<TState = unknown, TPatch = unknown>(): ChannelState<TState, TPatch> {
    return { streamId: null, offset: 0, doc: null, status: 'idle' };
}

export function applyFrame<TState, TPatch>(
    state: ChannelState<TState, TPatch>,
    frame: Frame,
    spec: ChannelSpec<TState, TPatch>,
): FrameResult<TState, TPatch> {
    if (frame.kind === 'snapshot') {
        if (frame.doc === undefined || frame.streamId == null || frame.streamId === '') {
            return { state: { ...state, status: 'resyncing' }, applied: false, needsResync: true };
        }
        const value = spec.fromSnapshot ? spec.fromSnapshot(frame.doc) : frame.doc as TState;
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
    if (
        state.doc == null ||
        state.streamId == null ||
        frame.streamId !== state.streamId ||
        typeof frame.base !== 'number' ||
        frame.base !== state.offset ||
        frame.rev !== state.offset + 1 ||
        frame.patch === undefined
    ) {
        return { state: { ...state, status: 'resyncing' }, applied: false, needsResync: true };
    }
    const doc = spec.applyPatch(state.doc, frame.patch as TPatch);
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
