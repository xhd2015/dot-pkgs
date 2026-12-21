import type { Frame } from './protocol.js';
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
export declare function initialChannelState<TState = unknown, TPatch = unknown>(): ChannelState<TState, TPatch>;
export declare function applyFrame<TState, TPatch>(state: ChannelState<TState, TPatch>, frame: Frame, spec: ChannelSpec<TState, TPatch>): FrameResult<TState, TPatch>;
