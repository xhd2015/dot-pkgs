import { appendEventsQuery, parseFrame } from "./protocol.js";
import { applyFrame, initialChannelState } from "./reducer.js";
function defaultMergeExtraQuery(queries) {
    const out = {};
    for (const query of queries) {
        for (const [key, value] of Object.entries(query)) {
            if (!value)
                continue;
            if (!(key in out)) {
                out[key] = value;
            }
            else if (out[key] !== value) {
                const parts = out[key].split(',').filter(Boolean);
                for (const part of value.split(',')) {
                    if (part && !parts.includes(part))
                        parts.push(part);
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
export function createSharedEventsHub(options) {
    const clients = new Map();
    const connections = new Map();
    const mergeExtra = options.mergeExtraQuery ?? defaultMergeExtraQuery;
    const reconnectDelayMs = options.reconnectDelayMs ?? 1000;
    function broadcast(baseUrl, channel, frame) {
        const message = { type: 'frame', channel, frame };
        for (const [port, client] of clients) {
            if (client.baseUrl !== baseUrl)
                continue;
            if (!client.channels.includes(channel))
                continue;
            port.postMessage(message);
        }
    }
    function broadcastError(baseUrl) {
        const message = { type: 'status', state: 'error' };
        for (const [port, client] of clients) {
            if (client.baseUrl === baseUrl)
                port.postMessage(message);
        }
    }
    const specByName = new Map(options.specs.map((spec) => [spec.name, spec]));
    function specFor(channel) {
        return specByName.get(channel) ?? { name: channel, applyPatch: (state) => state };
    }
    function closeConnection(baseUrl, keepStates = false) {
        const existing = connections.get(baseUrl);
        if (!existing)
            return;
        existing.closed = true;
        if (existing.timer != null)
            clearTimeout(existing.timer);
        existing.source?.close();
        if (!keepStates)
            connections.delete(baseUrl);
    }
    function wantedFor(baseUrl) {
        const channelSet = new Set();
        const queries = [];
        for (const client of clients.values()) {
            if (client.baseUrl !== baseUrl)
                continue;
            for (const channel of client.channels)
                channelSet.add(channel);
            if (Object.keys(client.extraQuery).length)
                queries.push(client.extraQuery);
        }
        if (!channelSet.size)
            return null;
        return { channels: [...channelSet].sort(), extraQuery: mergeExtra(queries) };
    }
    function cursorsFor(conn) {
        const cursors = {};
        for (const channel of conn.channels) {
            const state = conn.states.get(channel);
            if (state?.streamId != null && state.offset > 0) {
                cursors[channel] = { streamId: state.streamId, rev: state.offset };
            }
        }
        return cursors;
    }
    function urlFor(conn, extraQuery) {
        return appendEventsQuery(conn.baseUrl, {
            channels: conn.channels,
            cursors: cursorsFor(conn),
            extraQuery,
        });
    }
    function scheduleReconnect(baseUrl) {
        const conn = connections.get(baseUrl);
        if (!conn || conn.closed || conn.timer != null)
            return;
        conn.timer = setTimeout(() => {
            conn.timer = null;
            if (conn.closed)
                return;
            conn.source?.close();
            conn.source = null;
            openSourceFor(baseUrl, conn.channels);
        }, reconnectDelayMs);
    }
    function openSourceFor(baseUrl, channels) {
        const conn = connections.get(baseUrl);
        if (!conn || conn.closed)
            return;
        const url = urlFor(conn, conn.extraQuery);
        if (conn.source && conn.url === url)
            return;
        conn.source?.close();
        conn.url = url;
        const source = options.openSource(url);
        conn.source = source;
        for (const channel of conn.channels) {
            if (!channels.includes(channel))
                continue;
            source.addEventListener(channel, (event) => {
                if (conn.source !== source)
                    return;
                handleData(baseUrl, channel, String(event.data ?? ''));
            });
        }
        source.setErrorHandler(() => {
            if (conn.source !== source)
                return;
            broadcastError(baseUrl);
            source.close();
            conn.source = null;
            scheduleReconnect(baseUrl);
        });
    }
    function handleData(baseUrl, channel, raw) {
        const conn = connections.get(baseUrl);
        if (!conn)
            return;
        let frame;
        try {
            frame = parseFrame(raw);
        }
        catch {
            return;
        }
        const state = conn.states.get(channel) ?? initialChannelState();
        const result = applyFrame(state, frame, specFor(channel));
        if (result.needsResync) {
            conn.states.set(channel, result.state);
            conn.source?.close();
            conn.source = null;
            const wanted = wantedFor(baseUrl);
            if (wanted)
                openSourceFor(baseUrl, conn.channels);
            return;
        }
        if (!result.applied)
            return;
        conn.states.set(channel, result.state);
        broadcast(baseUrl, channel, frame);
    }
    function sendSnapshots(port, client) {
        const conn = connections.get(client.baseUrl);
        if (!conn)
            return;
        for (const channel of client.channels) {
            const state = conn.states.get(channel);
            if (state?.doc == null || state.streamId == null)
                continue;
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
                },
            });
        }
    }
    function sync() {
        const baseUrls = new Set();
        for (const client of clients.values())
            baseUrls.add(client.baseUrl);
        for (const baseUrl of [...connections.keys()]) {
            if (!baseUrls.has(baseUrl))
                closeConnection(baseUrl);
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
    function handleMessage(port, raw) {
        if (!raw || typeof raw !== 'object')
            return;
        const message = raw;
        if (message.type === 'watch') {
            const baseUrl = typeof message.baseUrl === 'string' ? message.baseUrl.trim() : '';
            if (!baseUrl)
                return;
            const channels = Array.isArray(message.channels)
                ? message.channels.filter((item) => typeof item === 'string' && item !== '')
                : [];
            const extraQuery = message.extraQuery && typeof message.extraQuery === 'object'
                ? Object.fromEntries(Object.entries(message.extraQuery)
                    .filter(([, value]) => typeof value === 'string')
                    .map(([key, value]) => [key, value]))
                : {};
            clients.set(port, { baseUrl, channels, extraQuery });
            sync();
            sendSnapshots(port, clients.get(port));
        }
        else if (message.type === 'resync') {
            const client = clients.get(port);
            if (!client)
                return;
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
                        },
                    });
                }
                else if (conn) {
                    openSourceFor(client.baseUrl, conn.channels);
                }
            }
            else {
                sendSnapshots(port, client);
            }
        }
        else if (message.type === 'bye') {
            if (clients.delete(port))
                sync();
        }
    }
    return {
        attach(port) {
            port.onmessage = (event) => handleMessage(port, event.data);
        },
        detach(port) {
            port.onmessage = null;
            if (clients.delete(port))
                sync();
        },
        connectionUrls() {
            return [...connections.values()].filter((conn) => conn.url).map((conn) => conn.url);
        },
        clientCount() {
            return clients.size;
        },
    };
}
