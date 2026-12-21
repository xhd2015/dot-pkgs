import { appendEventsQuery, parseFrame, type Cursor, type Frame } from './protocol.ts';
import { applyFrame, initialChannelState, type ChannelSpec, type ChannelState, type StreamEvent, type ApplyPatch } from './reducer.ts';

export type DocumentListener = (channel: string, doc: unknown, state: ChannelState) => void;
export type EventListener = (channel: string, event: StreamEvent) => void;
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
    onEvent: (listener: EventListener) => () => void;
    onError: (listener: ErrorListener) => () => void;
    getState: (channel: string) => ChannelState | undefined;
    resync: (channel?: string) => void;
    close: () => void;
};

/**
 * A direct (non-shared-worker) stream client. It owns the EventSource and its
 * reconnect loop so every reconnect uses the latest per-channel cursors.
 */
export function createDirectStreamClient(options: DirectStreamOptions): StreamClient {
    const specs = new Map(options.specs.map((spec) => [spec.name, spec]));
    const states = new Map<string, ChannelState>();
    for (const spec of options.specs) states.set(spec.name, initialChannelState());
    const docListeners = new Set<DocumentListener>();
    const eventListeners = new Set<EventListener>();
    const errorListeners = new Set<ErrorListener>();
    let activeChannels: string[] = [];
    let extraQuery: Record<string, string> = { ...(options.extraQuery ?? {}) };
    let source: EventSource | null = null;
    let sourceUrl = '';
    let timer: ReturnType<typeof setTimeout> | null = null;
    let closed = false;
    const EventSourceCtor = options.EventSourceImpl ?? EventSource;
    const reconnectDelayMs = options.reconnectDelayMs ?? 1000;

    function cursors(): Record<string, Cursor> {
        const out: Record<string, Cursor> = {};
        for (const name of activeChannels) {
            const state = states.get(name);
            if (state?.streamId != null && state.offset > 0) {
                out[name] = { streamId: state.streamId, rev: state.offset };
            }
        }
        return out;
    }

    function buildUrl(): string {
        if (!activeChannels.length) return '';
        return appendEventsQuery(options.baseUrl, {
            channels: activeChannels,
            cursors: cursors(),
            extraQuery,
        });
    }

    function notifyDocument(channel: string, state: ChannelState) {
        if (state.doc == null) return;
        for (const listener of [...docListeners]) listener(channel, state.doc, state);
    }

    function notifyError(error?: unknown) {
        for (const listener of [...errorListeners]) listener(error);
    }

    function notifyEvent(channel: string, event: StreamEvent) {
        for (const listener of [...eventListeners]) listener(channel, event);
    }

    function closeSource() {
        if (source) {
            source.close();
            source = null;
        }
        sourceUrl = '';
    }

    function scheduleReconnect() {
        if (closed || timer != null || !activeChannels.length) return;
        timer = setTimeout(() => {
            timer = null;
            connect();
        }, reconnectDelayMs);
    }

    function reconnectNow() {
        if (closed) return;
        if (timer != null) {
            clearTimeout(timer);
            timer = null;
        }
        closeSource();
        connect();
    }

    function handleData(channel: string, raw: string) {
        const spec = specs.get(channel);
        if (!spec) return;
        let frame: Frame;
        try {
            frame = parseFrame(raw);
        } catch {
            return;
        }
        const current = states.get(channel) ?? initialChannelState();
        const result = applyFrame(current, frame, spec);
        if (result.needsResync) {
            states.set(channel, result.state);
            reconnectNow();
            return;
        }
        if (!result.applied) return;
        states.set(channel, result.state);
        notifyEvent(channel, { kind: frame.kind, frame, state: result.state });
        if (frame.kind === 'snapshot' || frame.kind === 'patch') {
            notifyDocument(channel, result.state);
        }
    }

    function connect() {
        if (closed) return;
        const url = buildUrl();
        if (!url) {
            closeSource();
            return;
        }
        if (source && url === sourceUrl) return;
        closeSource();
        sourceUrl = url;
        const next = new EventSourceCtor(url);
        source = next;
        for (const channel of activeChannels) {
            next.addEventListener(channel, (event: Event) => {
                if (source !== next) return;
                handleData(channel, String((event as MessageEvent).data));
            });
        }
        next.onerror = (event: Event) => {
            if (source !== next) return;
            notifyError(event);
            closeSource();
            scheduleReconnect();
        };
    }

    return {
        setWatch(channels, nextExtraQuery) {
            if (nextExtraQuery) extraQuery = { ...nextExtraQuery };
            activeChannels = [...channels];
            if (!activeChannels.length) {
                closeSource();
                return;
            }
            const url = buildUrl();
            if (source && url === sourceUrl) return;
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
            } else {
                for (const name of states.keys()) states.set(name, initialChannelState());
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
