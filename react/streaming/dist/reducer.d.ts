import type { Frame } from './protocol.js';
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
export declare function initialChannelState<TDoc = unknown, TPatch = unknown>(): ChannelState<TDoc, TPatch>;
export declare function applyFrame<TDoc, TPatch>(state: ChannelState<TDoc, TPatch>, frame: Frame, applyPatch: ApplyPatch<TDoc, TPatch>): FrameResult<TDoc, TPatch>;
