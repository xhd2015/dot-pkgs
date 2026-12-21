import { type ChannelState } from './reducer.js';
export type ChannelSpec = {
    name: string;
    applyPatch: (doc: any, patch: any) => any;
};
export type DocumentListener = (channel: string, doc: unknown, state: ChannelState) => void;
export type ErrorListener = (error?: unknown) => void;
export type DirectStreamOptions = {
    baseUrl: string;
    specs: ChannelSpec[];
    EventSourceImpl?: typeof EventSource;
    reconnectDelayMs?: number;
    extraQuery?: Record<string, string>;
};
export type StreamClient = {
    setWatch: (channels: string[], extraQuery?: Record<string, string>) => void;
    onDocument: (listener: DocumentListener) => () => void;
    onError: (listener: ErrorListener) => () => void;
    getState: (channel: string) => ChannelState | undefined;
    resync: (channel?: string) => void;
    close: () => void;
};
/**
 * A direct (non-shared-worker) stream client. It owns the EventSource and its
 * reconnect loop so every reconnect uses the latest per-channel cursors.
 */
export declare function createDirectStreamClient(options: DirectStreamOptions): StreamClient;
