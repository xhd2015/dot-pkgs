import { appendEventsQuery, parseFrame, type Frame } from './protocol.ts';
import { applyFrame, initialChannelState, type ChannelSpec, type ChannelState } from './reducer.ts';

export type WorkerClientMessage =
    | { type: 'watch'; baseUrl: string; channels: string[]; extraQuery?: Record<string, string> }
    | { type: 'bye' }
    | { type: 'resync'; channel?: string };

export type WorkerFrameMessage = { type: 'frame'; channel: string; frame: Frame };
export type WorkerStatusMessage = { type: 'status'; state: 'error' };
export type WorkerMessage = WorkerFrameMessage | WorkerStatusMessage;

export type EventsPort = {
    postMessage(message: unknown): void;
    onmessage: ((event: { data: unknown }) => void) | null;
};

export type EventsSourceHandle = {
    addEventListener(type: string, listener: (event: { data?: string }) => void): void;
    setErrorHandler(listener: (() => void) | null): void;
    close(): void;
};

export type SharedHubOptions = {
    specs: ChannelSpec[];
    openSource: (url: string) => EventsSourceHandle;
    mergeExtraQuery?: (queries: Record<string, string>[]) => Record<string, string>;
    reconnectDelayMs?: number;
};

type ClientState = {
    baseUrl: string;
    channels: string[];
    extraQuery: Record<string, string>;
};

type Connection = {
    baseUrl: string;
    source: EventsSourceHandle | null;
    url: string;
    states: Map<string, ChannelState>;
    channels: string[];
    extraQuery: Record<string, string>;
    timer: ReturnType<typeof setTimeout> | null;
    closed: boolean;
};

export type SharedEventsHub = {
    attach(port: EventsPort): void;
    detach(port: EventsPort): void;
    connectionUrls(): string[];
    clientCount(): number;
};

function defaultMergeExtraQuery(queries: Record<string, string>[]): Record<string, string> {
    const out: Record<string, string> = {};
    for (const query of queries) {
        for (const [key, value] of Object.entries(query)) {
            if (!value) continue;
            if (!(key in out)) {
                out[key] = value;
            } else if (out[key] !== value) {
                const parts = out[key].split(',').filter(Boolean);
                for (const part of value.split(',')) {
                    if (part && !parts.includes(part)) parts.push(part);
                }
                out[key] = parts.join(',');
            }
        }
    }
    return out;
}

/**
 * The pure SharedWorker hub: one EventSource per base URL, shared by every
 * tab. It maintains the materialized document and offset per channel, serves
 * a new tab a synthetic snapshot at the current revision, and reconnects with
 * its current cursors after an error or a gap.
 */
export function createSharedEventsHub(options: SharedHubOptions): SharedEventsHub {
    const clients = new Map<EventsPort, ClientState>();
    const connections = new Map<string, Connection>();
    const mergeExtra = options.mergeExtraQuery ?? defaultMergeExtraQuery;
    const reconnectDelayMs = options.reconnectDelayMs ?? 1000;

    function broadcast(baseUrl: string, channel: string, frame: Frame) {
        const message: WorkerFrameMessage = { type: 'frame', channel, frame };
        for (const [port, client] of clients) {
            if (client.baseUrl !== baseUrl) continue;
            if (!client.channels.includes(channel)) continue;
            port.postMessage(message);
        }
    }

    function broadcastError(baseUrl: string) {
        const message: WorkerStatusMessage = { type: 'status', state: 'error' };
        for (const [port, client] of clients) {
            if (client.baseUrl === baseUrl) port.postMessage(message);
        }
    }

    const specByName = new Map(options.specs.map((spec) => [spec.name, spec]));
    function specFor(channel: string): ChannelSpec {
        return specByName.get(channel) ?? { name: channel, applyPatch: (state: any) => state };
    }

    function closeConnection(baseUrl: string, keepStates = false) {
        const existing = connections.get(baseUrl);
        if (!existing) return;
        existing.closed = true;
        if (existing.timer != null) clearTimeout(existing.timer);
        existing.source?.close();
        if (!keepStates) connections.delete(baseUrl);
    }

    function wantedFor(baseUrl: string): { channels: string[]; extraQuery: Record<string, string> } | null {
        const channelSet = new Set<string>();
        const queries: Record<string, string>[] = [];
        for (const client of clients.values()) {
            if (client.baseUrl !== baseUrl) continue;
            for (const channel of client.channels) channelSet.add(channel);
            if (Object.keys(client.extraQuery).length) queries.push(client.extraQuery);
        }
        if (!channelSet.size) return null;
        return { channels: [...channelSet].sort(), extraQuery: mergeExtra(queries) };
    }

    function cursorsFor(conn: Connection): Record<string, { streamId: string; rev: number }> {
        const cursors: Record<string, { streamId: string; rev: number }> = {};
        for (const channel of conn.channels) {
            const state = conn.states.get(channel);
            if (state?.streamId != null && state.offset > 0) {
                cursors[channel] = { streamId: state.streamId, rev: state.offset };
            }
        }
        return cursors;
    }

    function urlFor(conn: Connection, extraQuery: Record<string, string>): string {
        return appendEventsQuery(conn.baseUrl, {
            channels: conn.channels,
            cursors: cursorsFor(conn),
            extraQuery,
        });
    }

    function scheduleReconnect(baseUrl: string) {
        const conn = connections.get(baseUrl);
        if (!conn || conn.closed || conn.timer != null) return;
        conn.timer = setTimeout(() => {
            conn.timer = null;
            if (conn.closed) return;
            conn.source?.close();
            conn.source = null;
            openSourceFor(baseUrl, conn.channels);
        }, reconnectDelayMs);
    }

    function openSourceFor(baseUrl: string, channels: string[]) {
        const conn = connections.get(baseUrl);
        if (!conn || conn.closed) return;
        const url = urlFor(conn, conn.extraQuery);
        if (conn.source && conn.url === url) return;
        conn.source?.close();
        conn.url = url;
        const source = options.openSource(url);
        conn.source = source;
        for (const channel of conn.channels) {
            if (!channels.includes(channel)) continue;
            source.addEventListener(channel, (event) => {
                if (conn.source !== source) return;
                handleData(baseUrl, channel, String(event.data ?? ''));
            });
        }
        source.setErrorHandler(() => {
            if (conn.source !== source) return;
            broadcastError(baseUrl);
            source.close();
            conn.source = null;
            scheduleReconnect(baseUrl);
        });
    }

    function handleData(baseUrl: string, channel: string, raw: string) {
        const conn = connections.get(baseUrl);
        if (!conn) return;
        let frame: Frame;
        try {
            frame = parseFrame(raw);
        } catch {
            return;
        }
        const state = conn.states.get(channel) ?? initialChannelState();
        const result = applyFrame(state, frame, specFor(channel));
        if (result.needsResync) {
            conn.states.set(channel, result.state);
            conn.source?.close();
            conn.source = null;
            const wanted = wantedFor(baseUrl);
            if (wanted) openSourceFor(baseUrl, conn.channels);
            return;
        }
        if (!result.applied) return;
        conn.states.set(channel, result.state);
        broadcast(baseUrl, channel, frame);
    }

    function sendSnapshots(port: EventsPort, client: ClientState) {
        const conn = connections.get(client.baseUrl);
        if (!conn) return;
        for (const channel of client.channels) {
            const state = conn.states.get(channel);
            if (state?.doc == null || state.streamId == null) continue;
            const spec = specFor(channel);
            const doc = spec.toSnapshot ? spec.toSnapshot(state.doc) : state.doc;
            port.postMessage({
                type: 'frame',
                channel,
                frame: {
                    v: 1,
                    kind: 'snapshot',
                    channel,
                    streamId: state.streamId,
                    rev: state.offset,
                    reason: 'worker',
                    doc,
                } satisfies Frame,
            });
        }
    }

    function sync() {
        const baseUrls = new Set<string>();
        for (const client of clients.values()) baseUrls.add(client.baseUrl);
        for (const baseUrl of [...connections.keys()]) {
            if (!baseUrls.has(baseUrl)) closeConnection(baseUrl);
        }
        for (const baseUrl of baseUrls) {
            const wanted = wantedFor(baseUrl);
            if (!wanted) {
                closeConnection(baseUrl);
                continue;
            }
            let conn = connections.get(baseUrl);
            if (!conn) {
                conn = {
                    baseUrl,
                    source: null,
                    url: '',
                    states: new Map(),
                    channels: wanted.channels,
                    extraQuery: wanted.extraQuery,
                    timer: null,
                    closed: false,
                };
                connections.set(baseUrl, conn);
            }
            const prevChannels = conn.channels;
            const prevExtra = conn.extraQuery ?? {};
            const channelsChanged = prevChannels.join(',') !== wanted.channels.join(',');
            const extraChanged = JSON.stringify(prevExtra) !== JSON.stringify(wanted.extraQuery);
            conn.channels = wanted.channels;
            conn.extraQuery = wanted.extraQuery;
            if (!conn.source || channelsChanged || extraChanged) {
                conn.source?.close();
                conn.source = null;
                conn.url = '';
                openSourceFor(baseUrl, conn.channels);
            }
        }
    }

    function handleMessage(port: EventsPort, raw: unknown) {
        if (!raw || typeof raw !== 'object') return;
        const message = raw as {
            type?: unknown;
            baseUrl?: unknown;
            channels?: unknown;
            extraQuery?: unknown;
            channel?: unknown;
        };
        if (message.type === 'watch') {
            const baseUrl = typeof message.baseUrl === 'string' ? message.baseUrl.trim() : '';
            if (!baseUrl) return;
            const channels = Array.isArray(message.channels)
                ? message.channels.filter((item): item is string => typeof item === 'string' && item !== '')
                : [];
            const extraQuery = message.extraQuery && typeof message.extraQuery === 'object'
                ? Object.fromEntries(Object.entries(message.extraQuery as Record<string, unknown>)
                    .filter(([, value]) => typeof value === 'string')
                    .map(([key, value]) => [key, value as string]))
                : {};
            clients.set(port, { baseUrl, channels, extraQuery });
            sync();
            sendSnapshots(port, clients.get(port)!);
        } else if (message.type === 'resync') {
            const client = clients.get(port);
            if (!client) return;
            if (typeof message.channel === 'string') {
                const channel = message.channel;
                const conn = connections.get(client.baseUrl);
                const state = conn?.states.get(channel);
                if (conn && state?.doc != null && state.streamId != null) {
                    const spec = specFor(channel);
                    const doc = spec.toSnapshot ? spec.toSnapshot(state.doc) : state.doc;
                    port.postMessage({
                        type: 'frame',
                        channel,
                        frame: {
                            v: 1,
                            kind: 'snapshot',
                            channel,
                            streamId: state.streamId,
                            rev: state.offset,
                            reason: 'worker',
                            doc,
                        } satisfies Frame,
                    });
                } else if (conn) {
                    openSourceFor(client.baseUrl, conn.channels);
                }
            } else {
                sendSnapshots(port, client);
            }
        } else if (message.type === 'bye') {
            if (clients.delete(port)) sync();
        }
    }

    return {
        attach(port) {
            port.onmessage = (event) => handleMessage(port, event.data);
        },
        detach(port) {
            port.onmessage = null;
            if (clients.delete(port)) sync();
        },
        connectionUrls() {
            return [...connections.values()].filter((conn) => conn.url).map((conn) => conn.url);
        },
        clientCount() {
            return clients.size;
        },
    };
}
