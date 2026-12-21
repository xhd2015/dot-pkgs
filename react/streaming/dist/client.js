import { appendEventsQuery, parseFrame } from "./protocol.js";
import { applyFrame, initialChannelState } from "./reducer.js";
/**
 * A direct (non-shared-worker) stream client. It owns the EventSource and its
 * reconnect loop so every reconnect uses the latest per-channel cursors.
 */
export function createDirectStreamClient(options) {
    const specs = new Map(options.specs.map((spec) => [spec.name, spec]));
    const states = new Map();
    for (const spec of options.specs)
        states.set(spec.name, initialChannelState());
    const docListeners = new Set();
    const eventListeners = new Set();
    const errorListeners = new Set();
    let activeChannels = [];
    let extraQuery = { ...(options.extraQuery ?? {}) };
    let source = null;
    let sourceUrl = '';
    let timer = null;
    let closed = false;
    const EventSourceCtor = options.EventSourceImpl ?? EventSource;
    const reconnectDelayMs = options.reconnectDelayMs ?? 1000;
    function cursors() {
        const out = {};
        for (const name of activeChannels) {
            const state = states.get(name);
            if (state?.streamId != null && state.offset > 0) {
                out[name] = { streamId: state.streamId, rev: state.offset };
            }
        }
        return out;
    }
    function buildUrl() {
        if (!activeChannels.length)
            return '';
        return appendEventsQuery(options.baseUrl, {
            channels: activeChannels,
            cursors: cursors(),
            extraQuery,
        });
    }
    function notifyDocument(channel, state) {
        if (state.doc == null)
            return;
        for (const listener of [...docListeners])
            listener(channel, state.doc, state);
    }
    function notifyError(error) {
        for (const listener of [...errorListeners])
            listener(error);
    }
    function notifyEvent(channel, event) {
        for (const listener of [...eventListeners])
            listener(channel, event);
    }
    function closeSource() {
        if (source) {
            source.close();
            source = null;
        }
        sourceUrl = '';
    }
    function scheduleReconnect() {
        if (closed || timer != null || !activeChannels.length)
            return;
        timer = setTimeout(() => {
            timer = null;
            connect();
        }, reconnectDelayMs);
    }
    function reconnectNow() {
        if (closed)
            return;
        if (timer != null) {
            clearTimeout(timer);
            timer = null;
        }
        closeSource();
        connect();
    }
    function handleData(channel, raw) {
        const spec = specs.get(channel);
        if (!spec)
            return;
        let frame;
        try {
            frame = parseFrame(raw);
        }
        catch {
            return;
        }
        const current = states.get(channel) ?? initialChannelState();
        const result = applyFrame(current, frame, spec);
        if (result.needsResync) {
            states.set(channel, result.state);
            reconnectNow();
            return;
        }
        if (!result.applied)
            return;
        states.set(channel, result.state);
        notifyEvent(channel, { kind: frame.kind, frame, state: result.state });
        if (frame.kind === 'snapshot' || frame.kind === 'patch') {
            notifyDocument(channel, result.state);
        }
    }
    function connect() {
        if (closed)
            return;
        const url = buildUrl();
        if (!url) {
            closeSource();
            return;
        }
        if (source && url === sourceUrl)
            return;
        closeSource();
        sourceUrl = url;
        const next = new EventSourceCtor(url);
        source = next;
        for (const channel of activeChannels) {
            next.addEventListener(channel, (event) => {
                if (source !== next)
                    return;
                handleData(channel, String(event.data));
            });
        }
        next.onerror = (event) => {
            if (source !== next)
                return;
            notifyError(event);
            closeSource();
            scheduleReconnect();
        };
    }
    return {
        setWatch(channels, nextExtraQuery) {
            if (nextExtraQuery)
                extraQuery = { ...nextExtraQuery };
            activeChannels = [...channels];
            if (!activeChannels.length) {
                closeSource();
                return;
            }
            const url = buildUrl();
            if (source && url === sourceUrl)
                return;
            reconnectNow();
        },
        onDocument(listener) {
            docListeners.add(listener);
            return () => { docListeners.delete(listener); };
        },
        onEvent(listener) {
            eventListeners.add(listener);
            return () => { eventListeners.delete(listener); };
        },
        onError(listener) {
            errorListeners.add(listener);
            return () => { errorListeners.delete(listener); };
        },
        getState(channel) {
            return states.get(channel);
        },
        resync(channel) {
            if (channel) {
                states.set(channel, initialChannelState());
            }
            else {
                for (const name of states.keys())
                    states.set(name, initialChannelState());
            }
            reconnectNow();
        },
        close() {
            closed = true;
            if (timer != null) {
                clearTimeout(timer);
                timer = null;
            }
            closeSource();
            docListeners.clear();
            eventListeners.clear();
            errorListeners.clear();
        },
    };
}
