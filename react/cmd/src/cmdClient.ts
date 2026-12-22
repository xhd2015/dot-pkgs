/** One reader for the cwd view's payloads, so `available` cannot be dropped. */
function cwdViewOf(data: Partial<CmdCwdView>): CmdCwdView {
    return {
        cwd: data.cwd ?? '',
        display: data.display ?? '',
        available: data.available !== false,
        recent: data.recent ?? [],
    };
}

export type CmdRunStatus = 'running' | 'exited' | 'stopped' | 'failed' | 'abandoned';

export type CmdRunMeta = {
    runId: string;
    command: string;
    cwd?: string;
    cwdDisplay?: string;
    startedAt?: string;
    endedAt?: string;
    status: CmdRunStatus;
    exitCode?: number;
    pid?: number;
    truncated?: boolean;
    error?: string;
    /** True while this run's terminal accepts input from the Cmd tab. */
    ttyInput?: boolean;
    /** The preview Cmd tab that started the run; empty for runs from before tabs carried one. */
    tab?: string;
    /** How long this run may live: "detached" keeps it running after Eluc exits. */
    lifetime?: string;
    /** True for a detached run the server adopted from the host of a previous server. */
    adopted?: boolean;
};

export type CmdRunChunk = CmdRunMeta & {
    /** Byte offset in the run log that `chunk` ends at. Send it back to get only newer bytes. */
    cursor: number;
    chunk: string;
    /** Total bytes in the log so far; catches up to `cursor` even while the run writes. */
    size: number;
};

export type CmdCatalogItem = {
    command: string;
    source: 'recent' | 'history' | 'commands' | 'dir' | 'file';
    detail?: string;
    runId?: string;
    status?: CmdRunStatus;
    exitCode?: number;
    /** When the run started; run metadata, not the ranking key. */
    at?: string;
    /** The newest moment the command was used, from a run or the shell history. */
    lastUsed?: string;
    tab?: string;
    /** How long the run behind this row may live, and whether this server adopted it. */
    lifetime?: string;
    adopted?: boolean;
    pid?: number;
    /** Match score that ordered the row, and the runes that produced it. */
    score?: number;
    spans?: { text: string; matched: boolean }[];
};

export type CmdCatalog = { recent: CmdCatalogItem[]; history: CmdCatalogItem[]; commands: CmdCatalogItem[]; cwd?: CmdCwdView };

export type CmdCwdItem = { path: string; display: string };

/**
 * The directory the tab uses and whether it is still there.
 *
 * `available` is false when that directory has gone (a worktree removed while
 * the tab pointed at it). The API never substitutes another directory for it:
 * the chip shows this path, and the composer refuses to run in it so the reader
 * picks one that exists.
 */
export type CmdCwdView = { cwd: string; display: string; available?: boolean; recent: CmdCwdItem[] };

export type CmdSuggestPage = {
    items: CmdCatalogItem[];
    offset: number;
    limit: number;
    /** Every command that matched. */
    total: number;
    /** Every command the query was matched against. */
    candidates: number;
    /** The query this page answers, echoed for diagnostics. */
    q?: string;
};

/**
 * Who owns a transcript. A preview Cmd tab names its agent session; a
 * `/terminal` tab names the directory it runs in instead (`dir`), because it
 * belongs to a checkout the user picked, not to a session.
 *
 * Exactly one of the two is sent. The server keys the transcript by whichever
 * arrives, so a directory's runs can never land in a session's history.
 */
export type CmdRef =
    | { internalSessionId: number; dir?: undefined }
    | { internalSessionId?: undefined; dir: string };

export type CmdDirEntry = { name: string; path: string; kind?: 'dir' | 'file' };

/** One host-provided API implementation. The package never calls fetch directly. */
export interface CmdClient {
    commands(ref: CmdRef & { cwd?: string; tab?: string }, signal?: AbortSignal): Promise<CmdCatalog>;
    history(ref: CmdRef, signal?: AbortSignal): Promise<CmdCatalogItem[]>;
    suggest(ref: CmdRef & { q: string; offset?: number; limit?: number; cd?: boolean; cwd?: string; tab?: string }, signal?: AbortSignal): Promise<CmdSuggestPage>;
    cwd(ref: CmdRef, signal?: AbortSignal): Promise<CmdCwdView>;
    putCwd(ref: CmdRef & { path?: string; main?: boolean; cwd?: string }, signal?: AbortSignal): Promise<CmdCwdView>;
    start(ref: CmdRef & { command: string; cwd?: string; tab?: string; lifetime?: string }, signal?: AbortSignal): Promise<CmdRunMeta>;
    /** Change how long a live run may live; only a detached run can go back to attached. */
    setLifetime?(ref: CmdRef & { runId: string; lifetime: string }, signal?: AbortSignal): Promise<CmdRunMeta>;
    run(ref: CmdRef & { runId: string; cursor: number }, signal?: AbortSignal): Promise<CmdRunChunk>;
    clear(ref: CmdRef & { tab?: string }, signal?: AbortSignal): Promise<CmdCatalog>;
    stop(ref: CmdRef & { runId: string }, signal?: AbortSignal): Promise<CmdRunMeta>;
    input(ref: CmdRef & { runId: string; data: string }, signal?: AbortSignal): Promise<CmdRunMeta>;
    terminalUrl?(ref: CmdRef, runId: string): string;
    listDir?(dir: string, signal?: AbortSignal): Promise<CmdDirEntry[]>;
}

export type CmdHttpClientOptions = {
    /** Optional route prefix, e.g. eluc's `/eluc`; defaults to same-origin root. */
    baseUrl?: string;
    /** Override fetch (tests, custom auth transport). */
    fetch?: typeof fetch;
    apiPath?: string;
    wsPath?: string;
};

export const defaultCmdApiPath = '/api/cmd';
export const defaultCmdWsPath = '/ws/cmd/terminal';

async function fail(res: Response): Promise<never> {
    let message = res.statusText || `HTTP ${res.status}`;
    try {
        const text = await res.text();
        if (text.trim()) {
            try {
                const parsed = JSON.parse(text) as { error?: string };
                message = parsed.error || text.trim();
            } catch {
                message = text.trim();
            }
        }
    } catch {
        // Keep the status line.
    }
    throw new Error(message);
}

function refParams(ref: CmdRef): URLSearchParams {
    if (ref.dir !== undefined) {
        return new URLSearchParams({ dir: ref.dir });
    }
    return new URLSearchParams({ sessionId: String(ref.internalSessionId) });
}

function refBody(ref: CmdRef): { sessionId?: number; dir?: string } {
    if (ref.dir !== undefined) {
        return { dir: ref.dir };
    }
    return { sessionId: ref.internalSessionId };
}

function scopeParams(ref: CmdRef & { cwd?: string; tab?: string }): URLSearchParams {
    const params = refParams(ref);
    if (ref.cwd) params.set('cwd', ref.cwd);
    if (ref.tab) params.set('tab', ref.tab);
    return params;
}

/** Pure path builder for one run's terminal WebSocket. */
export function cmdTerminalPath(wsPath: string, ref: CmdRef, runId: string): string {
    const params = refParams(ref);
    params.set('runId', runId);
    return `${wsPath}?${params.toString()}`;
}

/** Same-origin WebSocket URL for the shared TerminalView. */
export function cmdTerminalUrl(baseUrl: string, wsPath: string, ref: CmdRef, runId: string): string {
    const prefix = baseUrl.replace(/\/+$/, '');
    const path = cmdTerminalPath(wsPath, ref, runId);
    if (typeof window === 'undefined' || !window.location) {
        return `${prefix}${path}`;
    }
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${protocol}//${window.location.host}${prefix}${path}`;
}

/**
 * Canonical HTTP implementation of CmdClient. Consumers mount the shared
 * backend handler at `/api/cmd` and `/ws/cmd/terminal` (or pass a route prefix).
 */
export function createHttpCmdClient(options: CmdHttpClientOptions = {}): CmdClient {
    const baseUrl = (options.baseUrl ?? '').replace(/\/+$/, '');
    const fetchImpl = options.fetch ?? (typeof fetch !== 'undefined' ? fetch.bind(globalThis) : undefined);
    if (!fetchImpl) {
        throw new Error('Cmd HTTP client needs fetch');
    }
    const apiPath = options.apiPath ?? defaultCmdApiPath;
    const wsPath = options.wsPath ?? defaultCmdWsPath;
    const api = `${baseUrl}${apiPath}`;
    const doFetch = (path: string, init?: RequestInit) => fetchImpl(path, init);

    return {
        async commands(ref, signal) {
            const res = await doFetch(`${api}/commands?${scopeParams(ref).toString()}`, { signal });
            if (!res.ok) await fail(res);
            const data = await res.json() as Partial<CmdCatalog>;
            return { recent: data.recent ?? [], history: data.history ?? [], commands: data.commands ?? [], cwd: data.cwd };
        },
        async suggest(ref, signal) {
            const params = scopeParams(ref);
            params.set('q', ref.q);
            params.set('offset', String(ref.offset ?? 0));
            params.set('limit', String(ref.limit ?? 20));
            if (ref.cd) params.set('cd', '1');
            const res = await doFetch(`${api}/suggest?${params.toString()}`, { signal });
            if (!res.ok) await fail(res);
            const data = await res.json() as Partial<CmdSuggestPage>;
            return {
                items: data.items ?? [],
                offset: data.offset ?? 0,
                limit: data.limit ?? 20,
                total: data.total ?? 0,
                candidates: data.candidates ?? 0,
                q: data.q,
            };
        },
        async history(ref, signal) {
            const res = await doFetch(`${api}/history?${refParams(ref).toString()}`, { signal });
            if (!res.ok) await fail(res);
            const data = await res.json() as CmdCatalogItem[] | null;
            return data ?? [];
        },
        async cwd(ref, signal) {
            const res = await doFetch(`${api}/cwd?${refParams(ref).toString()}`, { signal });
            if (!res.ok) await fail(res);
            const data = await res.json() as Partial<CmdCwdView>;
            return cwdViewOf(data);
        },
        async putCwd(ref, signal) {
            const res = await doFetch(`${api}/cwd?${refParams(ref).toString()}`, {
                method: 'PUT',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ path: ref.path, main: ref.main === true, cwd: ref.cwd }),
                signal,
            });
            if (!res.ok) await fail(res);
            const data = await res.json() as Partial<CmdCwdView>;
            return cwdViewOf(data);
        },
        async start(ref, signal) {
            const res = await doFetch(`${api}/run`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ ...refBody(ref), command: ref.command, cwd: ref.cwd, tab: ref.tab, lifetime: ref.lifetime }),
                signal,
            });
            if (!res.ok) await fail(res);
            return await res.json() as CmdRunMeta;
        },
        async setLifetime(ref, signal) {
            const res = await doFetch(`${api}/lifetime`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ ...refBody(ref), runId: ref.runId, lifetime: ref.lifetime }),
                signal,
            });
            if (!res.ok) await fail(res);
            return await res.json() as CmdRunMeta;
        },
        async run(ref, signal) {
            const params = refParams(ref);
            params.set('runId', ref.runId);
            params.set('cursor', String(ref.cursor));
            const res = await doFetch(`${api}/run?${params.toString()}`, { signal });
            if (!res.ok) await fail(res);
            return await res.json() as CmdRunChunk;
        },
        async clear(ref, signal) {
            const res = await doFetch(`${api}/runs?${scopeParams(ref).toString()}`, { method: 'DELETE', signal });
            if (!res.ok) await fail(res);
            const data = await res.json() as Partial<CmdCatalog>;
            return { recent: data.recent ?? [], history: data.history ?? [], commands: data.commands ?? [], cwd: data.cwd };
        },
        async stop(ref, signal) {
            const res = await doFetch(`${api}/stop`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ ...refBody(ref), runId: ref.runId }),
                signal,
            });
            if (!res.ok) await fail(res);
            return await res.json() as CmdRunMeta;
        },
        async input(ref, signal) {
            const res = await doFetch(`${api}/input`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ ...refBody(ref), runId: ref.runId, data: ref.data }),
                signal,
            });
            if (!res.ok) await fail(res);
            return await res.json() as CmdRunMeta;
        },
        terminalUrl(ref, runId) {
            return cmdTerminalUrl(baseUrl, wsPath, ref, runId);
        },
    };
}
