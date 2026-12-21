import type { Frame } from './protocol.ts';

export type ChannelStatus = 'idle' | 'syncing' | 'live' | 'resyncing';

export type ChannelState<TDoc = unknown, TPatch = unknown> = {
    streamId: string | null;
    offset: number;
    doc: TDoc | null;
    status: ChannelStatus;
};

export type ApplyPatch<TDoc, TPatch> = (doc: TDoc, patch: TPatch) => TDoc;

export type FrameResult<TDoc, TPatch> = {
    state: ChannelState<TDoc, TPatch>;
    applied: boolean;
    needsResync: boolean;
};

export function initialChannelState<TDoc = unknown, TPatch = unknown>(): ChannelState<TDoc, TPatch> {
    return { streamId: null, offset: 0, doc: null, status: 'idle' };
}

export function applyFrame<TDoc, TPatch>(
    state: ChannelState<TDoc, TPatch>,
    frame: Frame,
    applyPatch: ApplyPatch<TDoc, TPatch>,
): FrameResult<TDoc, TPatch> {
    if (frame.kind === 'snapshot') {
        if (frame.doc === undefined || frame.streamId == null || frame.streamId === '') {
            return { state: { ...state, status: 'resyncing' }, applied: false, needsResync: true };
        }
        return {
            state: {
                streamId: frame.streamId,
                offset: frame.rev,
                doc: frame.doc as TDoc,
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
    const doc = applyPatch(state.doc, frame.patch as TPatch);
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
