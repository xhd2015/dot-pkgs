import { type Frame } from './protocol.js';
import { type ChannelSpec } from './reducer.js';
export type WorkerClientMessage = {
    type: 'watch';
    baseUrl: string;
    channels: string[];
    extraQuery?: Record<string, string>;
} | {
    type: 'bye';
} | {
    type: 'resync';
    channel?: string;
};
export type WorkerFrameMessage = {
    type: 'frame';
    channel: string;
    frame: Frame;
};
export type WorkerStatusMessage = {
    type: 'status';
    state: 'error';
};
export type WorkerMessage = WorkerFrameMessage | WorkerStatusMessage;
export type EventsPort = {
    postMessage(message: unknown): void;
    onmessage: ((event: {
        data: unknown;
    }) => void) | null;
};
export type EventsSourceHandle = {
    addEventListener(type: string, listener: (event: {
        data?: string;
    }) => void): void;
    setErrorHandler(listener: (() => void) | null): void;
    close(): void;
};
export type SharedHubOptions = {
    specs: ChannelSpec[];
    openSource: (url: string) => EventsSourceHandle;
    mergeExtraQuery?: (queries: Record<string, string>[]) => Record<string, string>;
    reconnectDelayMs?: number;
};
export type SharedEventsHub = {
    attach(port: EventsPort): void;
    detach(port: EventsPort): void;
    connectionUrls(): string[];
    clientCount(): number;
};
/**
 * The pure SharedWorker hub: one EventSource per base URL, shared by every
 * tab. It maintains the materialized document and offset per channel, serves
 * a new tab a synthetic snapshot at the current revision, and reconnects with
 * its current cursors after an error or a gap.
 */
export declare function createSharedEventsHub(options: SharedHubOptions): SharedEventsHub;
