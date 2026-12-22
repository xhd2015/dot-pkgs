import { useEffect, useMemo, useRef, useState } from 'react';
import {
    cmdTerminalUrl,
    defaultCmdWsPath,
    type CmdCatalog,
    type CmdRef,
    type CmdCwdView,
    type CmdRunMeta,
} from './cmdClient.ts';
import {
    cmdCdMainIntent,
    cmdCdRunPath,
    cmdCwdMissing,
    cmdFollowIds,
    cmdIsCdQuery,
    cmdLiveRun,
    cmdOptimisticRun,
    cmdPaletteRows,
    cmdReplaceLastToken,
    cmdRunDisplayStatus,
    cmdTranscriptRows,
    type CmdRunRow,
} from './cmdCatalog.ts';
import {
    defaultCmdComposerStoragePrefix,
    cmdComposerHistoryRecall,
    cmdComposerHistoryStash,
    readCmdComposerHistory,
    writeCmdComposerHistory,
} from './cmdComposerHistory.ts';
import { defaultCmdLogWrapKey, readCmdLogWrap, writeCmdLogWrap } from './cmdLogWrap.ts';
import { defaultCmdLifetimeKey, nextCmdLifetime, readCmdLifetime, writeCmdLifetime, type CmdLifetime } from './cmdLifetime.ts';
import { cmdViewAbsPath, cmdViewTarget } from './cmdView.ts';
import { CmdClearRuns } from './CmdClearRuns.tsx';
import { cmdSearchAccepted, cmdSearchAppended, cmdSearchIdle, cmdSearchStart } from './cmdPaletteSearch.ts';
import { cmdItemOfRun, cmdItemOfSuggest } from './cmdCatalog.ts';
import { CmdComposer } from './CmdComposer.tsx';
import { CmdRun } from './CmdRun.tsx';
import { resolveCmdText } from './cmdText.ts';
import type { CmdPanelProps } from './CmdPanel.types.ts';
import './cmd.css';

const emptyCatalog: CmdCatalog = { recent: [], history: [], commands: [] };

/**
 * The Cmd tab: a terminal-like transcript of runs with a composer pinned at
 * the bottom. Suggestions float above the field; each run card folds its log.
 */
export function CmdPanel({ runner, sessionId, internalSessionId, dir, active, tab, cwd: tabCwd, client, text, storagePrefix, logWrapKey, lifetimeKey, onCwdChange, lastRunId, onRunId, onRunFinished, onOpenFile, renderTerminal, className }: CmdPanelProps) {
    const t = resolveCmdText(text);
    const composerStoragePrefix = storagePrefix ?? defaultCmdComposerStoragePrefix;
    const wrapStorageKey = logWrapKey ?? defaultCmdLogWrapKey;
    const lifetimeStorageKey = lifetimeKey ?? defaultCmdLifetimeKey;
    const [lifetime, setLifetime] = useState<CmdLifetime>(() => readCmdLifetime(lifetimeStorageKey));
    function toggleLifetime() {
        setLifetime((current) => {
            const next = nextCmdLifetime(current);
            writeCmdLifetime(next, lifetimeStorageKey);
            return next;
        });
    }
    const terminalUrl = (r: CmdRef, runId: string) => client.terminalUrl?.(r, runId) ?? cmdTerminalUrl('', defaultCmdWsPath, r, runId);
    const scope = tabCwd ?? '';
    /**
     * Who owns this transcript: the directory, or the session pair.
     *
     * Memoized because it is in three dependency arrays. A fresh object each
     * render would restart every effect on every render — the catalog fetch
     * aborted itself 46,582 times before it could paint, which is why a Cmd
     * pane that had runs showed an empty transcript.
     */
    const ref: CmdRef = useMemo(
        () => (dir ? { dir } : { internalSessionId }),
        [dir, internalSessionId],
    );
    /**
     * A directory-keyed tab's directory is its identity, so it carries no
     * frozen `cwd`: sending one would pin every run and every `cd` to the
     * directory the tab was opened in, and `cd /tmp` would only move the chip.
     */
    const frozenCwd = dir ? undefined : (scope || undefined);
    // The composer ring is local storage: its key has to differ per owner, and
    // the directory is that owner when there is one.
    const ringOwner = dir ? { runner: 'dir', sessionId: dir } : { runner, sessionId };
    const [catalog, setCatalog] = useState<CmdCatalog>(emptyCatalog);
    const [catalogError, setCatalogError] = useState<string | null>(null);
    const [query, setQuery] = useState('');
    const [picked, setPicked] = useState(0);
    /**
     * The row of a command Enter has just started and the server has not
     * acknowledged yet. It is shown from the press, not from the response: the
     * field empties in the same tick, so a row that waits for the round trip
     * reads as "nothing happened" until the command is already over.
     */
    const [pending, setPending] = useState<CmdRunRow | null>(null);
    /** Open row by key, so the card keeps its identity when its run id arrives. */
    const [openKey, setOpenKey] = useState<string | null>(null);
    const [logs, setLogs] = useState<Record<string, string>>({});
    const [logErrors, setLogErrors] = useState<Record<string, string>>({});
    const [liveById, setLiveById] = useState<Record<string, CmdRunMeta>>({});
    const [starting, setStarting] = useState(false);
    const [startError, setStartError] = useState<string | null>(null);
    const [stopping, setStopping] = useState<Record<string, true>>({});
    const [catalogReload, setCatalogReload] = useState(0);
    const [wrapLines, setWrapLines] = useState(() => readCmdLogWrap(wrapStorageKey));
    const [cwd, setCwd] = useState<CmdCwdView | null>(null);
    const [clearing, setClearing] = useState(false);
    const [history, setHistory] = useState(() => readCmdComposerHistory(ringOwner.runner, ringOwner.sessionId, scope, tab, composerStoragePrefix));
    const [historyIndex, setHistoryIndex] = useState(-1);
    const [historyDraft, setHistoryDraft] = useState('');
    const [search, setSearch] = useState(() => cmdSearchIdle(0));
    const [searchDismissed, setSearchDismissed] = useState(false);
    const searchGen = useRef(0);
    const moreLock = useRef(false);
    /** Distinguishes two optimistic rows started before either got an id. */
    const pendingSeq = useRef(0);
    /** The key a run was born with, until this tab forgets it. */
    const runKeys = useRef(new Map<string, string>());
    const streamRef = useRef<HTMLDivElement | null>(null);

    const activeRef = useRef(active);
    useEffect(() => {
        activeRef.current = active;
    }, [active]);
    const finishRef = useRef(onRunFinished);
    useEffect(() => {
        finishRef.current = onRunFinished;
    }, [onRunFinished]);

    useEffect(() => {
        setHistory(readCmdComposerHistory(ringOwner.runner, ringOwner.sessionId, scope, tab, composerStoragePrefix));
        setHistoryIndex(-1);
        setHistoryDraft('');
    }, [ringOwner.runner, ringOwner.sessionId, scope, tab]);

    useEffect(() => {
        if (!active) return;
        const controller = new AbortController();
        client.commands({ ...ref, cwd: frozenCwd, tab }, controller.signal)
            .then((next) => {
                setCatalog(next);
                if (next.cwd) setCwd(next.cwd);
                setCatalogError(null);
            })
            .catch((err: unknown) => {
                if ((err as Error)?.name === 'AbortError') return;
                setCatalogError((err as Error)?.message || t.loadCommandsFailed);
            });
        return () => controller.abort();
    }, [ref, active, catalogReload, scope, tab]);

    // A dismissed palette is a dismissed *generation*: Esc has to cancel a
    // request that has not answered yet, otherwise the list pops open after
    // the user closed it.
    function dismissSearch() {
        const gen = ++searchGen.current;
        setSearch(cmdSearchIdle(gen));
        setSearchDismissed(true);
    }

    useEffect(() => {
        const needle = query.trim();
        const gen = ++searchGen.current;
        setSearchDismissed(false);
        if (!active || !needle) {
            setSearch(cmdSearchIdle(gen));
            return;
        }
        // The rows already on screen stay until this answer lands; a stale
        // answer never replaces them.
        setSearch((current) => cmdSearchStart(current, gen));
        const controller = new AbortController();
        client.suggest({ ...ref, cwd: frozenCwd, tab, q: needle, offset: 0, limit: 20, cd: cmdIsCdQuery(needle) }, controller.signal)
            .then((page) => {
                // The generation is the acceptance condition; a late answer
                // must not move the selection of a newer query either.
                if (searchGen.current !== gen) return;
                setSearch((current) => cmdSearchAccepted(current, gen, page));
                setPicked(0);
            })
            .catch((err: unknown) => {
                if ((err as Error)?.name === 'AbortError') return;
            });
        return () => controller.abort();
    }, [active, query, ref, scope, tab]);

    const runs = cmdTranscriptRows(catalog.recent.map(cmdItemOfSuggest), pending, (runId) => runKeys.current.get(runId));
    const latestKey = runs[runs.length - 1]?.key || '';
    const expandedKey = openKey === '' ? '' : (openKey ?? latestKey);
    const expandedRow = runs.find((row) => row.key === expandedKey);
    const liveItem = cmdLiveRun(runs, lastRunId);
    const liveId = liveItem?.status === 'running' ? (liveItem.runId || '') : '';
    // Only run ids can be followed: the open row may be a start with no id yet.
    const followKey = cmdFollowIds(runs, expandedRow?.runId || '').join(',');

    useEffect(() => {
        if (liveId) onRunId?.(liveId);
    }, [liveId]);

    useEffect(() => {
        const ids = followKey.split(',').filter(Boolean);
        if (!ids.length) return;
        let cancelled = false;
        let timer: number | undefined;
        const controller = new AbortController();
        const cursors = new Map<string, number>();
        const texts = new Map<string, string>();
        const seenDone = new Set<string>();
        const tick = async () => {
            if (cancelled) return;
            if (document.hidden || !activeRef.current) {
                timer = window.setTimeout(() => void tick(), 800);
                return;
            }
            let anyRunning = false;
            for (const id of ids) {
                if (cancelled) return;
                try {
                    const chunk = await client.run({ ...ref, runId: id, cursor: cursors.get(id) ?? 0 }, controller.signal);
                    if (cancelled) return;
                    cursors.set(id, chunk.cursor);
                    const text = (texts.get(id) ?? '') + chunk.chunk;
                    texts.set(id, text);
                    setLiveById((current) => ({ ...current, [id]: chunk }));
                    setLogs((current) => ({ ...current, [id]: text }));
                    setLogErrors((current) => {
                        if (!current[id]) return current;
                        const next = { ...current };
                        delete next[id];
                        return next;
                    });
                    if (chunk.status === 'running') {
                        anyRunning = true;
                        continue;
                    }
                    if (seenDone.has(id)) continue;
                    seenDone.add(id);
                    setPending((item) => item?.runId === id ? null : item);
                    setCatalogReload((n) => n + 1);
                    finishRef.current?.({
                        runId: id,
                        status: chunk.status,
                        exitCode: chunk.exitCode,
                        cwd: chunk.cwd,
                        dir,
                    });
                } catch (err) {
                    if (cancelled || (err as Error)?.name === 'AbortError') return;
                    const message = (err as Error)?.message || t.lostRunLog;
                    setLogErrors((current) => ({ ...current, [id]: message }));
                    if (!/not found/i.test(message)) anyRunning = true;
                }
            }
            if (anyRunning) timer = window.setTimeout(() => void tick(), 350);
        };
        void tick();
        return () => {
            cancelled = true;
            controller.abort();
            if (timer) window.clearTimeout(timer);
        };
    }, [ref, followKey]);

    useEffect(() => {
        const stream = streamRef.current;
        if (stream) stream.scrollTop = stream.scrollHeight;
    }, [runs.length]);

    const expandedRunId = expandedRow?.runId || '';
    const expandedLog = expandedRunId ? logs[expandedRunId] || '' : '';
    useEffect(() => {
        if (!expandedKey) return;
        const stream = streamRef.current;
        if (!stream) return;
        const frame = window.requestAnimationFrame(() => {
            stream.querySelector('.dotcmd-run.is-open .dotcmd-runlog')?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
        });
        return () => window.cancelAnimationFrame(frame);
    }, [expandedKey, expandedLog]);

    const rows = cmdPaletteRows(search.items.map(cmdItemOfSuggest), query);

    async function moreSuggest() {
        const needle = query.trim();
        const gen = search.gen;
        const offset = search.items.length;
        // A stale list belongs to the previous query: its offset is not this
        // query's offset, and the rows on screen are display-only.
        if (!active || !needle || search.searching || moreLock.current || offset >= search.total) return;
        moreLock.current = true;
        try {
            const page = await client.suggest({ ...ref, cwd: frozenCwd, tab, q: needle, offset, limit: 20, cd: cmdIsCdQuery(needle) });
            setSearch((current) => cmdSearchAppended(current, gen, offset, page));
        } finally {
            moreLock.current = false;
        }
    }

    function remember(command: string) {
        setHistory((current) => {
            const next = cmdComposerHistoryStash(current, command);
            writeCmdComposerHistory(ringOwner.runner, ringOwner.sessionId, scope, tab, next, composerStoragePrefix);
            return next;
        });
        setHistoryIndex(-1);
        setHistoryDraft('');
    }

    async function start(command: string) {
        const trimmed = command.trim();
        if (!trimmed || starting) return;
        // `view` is a viewer here, not a shell verb: the file opens in a Preview tab and
        // nothing runs. A bare `view` has nothing to open, so the line stays in the field
        // (the composer already says why) instead of being cleared and swallowing Enter.
        const view = onOpenFile ? cmdViewTarget(trimmed) : null;
        if (view && !view.arg) return;
        remember(trimmed);
        setStarting(true);
        setStartError(null);
        // The field empties in the same tick, not when the request comes back: the focus
        // stays in it, so whatever is typed during the round-trip must not be wiped by a
        // late clear. Every start path (run, cd, Run tap) clears here.
        setQuery('');
        setPicked(0);
        // Whether this call put a row on screen; a failure before that belongs
        // to the composer, not to a run card.
        let started = false;
        try {
            // `cd --main` moves to the checkout this one is derived from; the
            // server resolves it, because only Git knows which checkout is main.
            const cdMain = cmdCdMainIntent(trimmed);
            const cdPath = cdMain ? undefined : cmdCdRunPath(trimmed);
            if (cdMain || cdPath) {
                const next = await client.putCwd(cdMain
                    ? { ...ref, main: true, cwd: frozenCwd }
                    : { ...ref, path: cdPath, cwd: frozenCwd });
                setCwd(next);
                if (scope) onCwdChange?.(next.cwd);
                setCatalogReload((n) => n + 1);
                return;
            }
            // `view <path>` opens the file in a Preview tab instead of running the
            // shell; the bare case never reaches here (it is turned away above).
            if (view) {
                onOpenFile?.(cmdViewAbsPath(scope, view.arg), scope);
                return;
            }
            // The tab's directory has gone: the chip shows that path and a run in
            // it is refused (the server names the path). Nothing runs until the
            // reader picks a directory that exists -- `cd` above is that way out.
            if (cmdCwdMissing(cwd)) return;
            // From here on this is a shell line, so its row exists now: the
            // reader sees it running while the server is still being asked, and
            // the row keeps the same key when the real run id comes back.
            pendingSeq.current += 1;
            const row = cmdOptimisticRun(trimmed, pendingSeq.current);
            setPending(row);
            setOpenKey(null);
            started = true;
            const meta = await client.start({ ...ref, command: trimmed, cwd: frozenCwd, tab, lifetime });
            runKeys.current.set(meta.runId, row.key);
            setPending((current) => current
                ? { ...current, runId: meta.runId, status: meta.status }
                : { ...cmdItemOfRun(meta), key: meta.runId });
            setLogs((current) => ({ ...current, [meta.runId]: '' }));
            onRunId?.(meta.runId);
            setCatalogReload((n) => n + 1);
        } catch (err) {
            const message = (err as Error)?.message || t.startFailed;
            // A row that is already on screen keeps the failure: a start that
            // threw is not allowed to look like it never happened. A cd/view
            // failure has no row yet, so it goes where the composer can say it.
            if (started) {
                setPending((current) => current ? { ...current, status: 'failed', error: message } : current);
                setCatalogReload((n) => n + 1);
            } else {
                setStartError(message);
            }
        } finally {
            setStarting(false);
        }
    }

    async function clearRuns() {
        if (clearing || !runs.length) return;
        setClearing(true);
        try {
            const next = await client.clear({ ...ref, tab });
            setCatalog((current) => ({ ...current, recent: next.recent }));
            setPending(null);
            runKeys.current.clear();
            setOpenKey(null);
            setLogs({});
            setLogErrors({});
            setLiveById({});
        } catch (err) {
            setStartError((err as Error)?.message || t.clearRunsFailed);
        } finally {
            setClearing(false);
        }
    }

    async function stop(runId: string) {
        if (!runId || stopping[runId]) return;
        setStopping((current) => ({ ...current, [runId]: true }));
        try {
            const meta = await client.stop({ ...ref, runId });
            setLiveById((current) => ({ ...current, [runId]: meta }));
            setCatalogReload((n) => n + 1);
        } catch (err) {
            setLogErrors((current) => ({ ...current, [runId]: (err as Error)?.message || t.stopFailed }));
        } finally {
            setStopping((current) => {
                const next = { ...current };
                delete next[runId];
                return next;
            });
        }
    }

    async function flipLifetime(runId: string, lifetime: 'attached' | 'detached') {
        if (!client.setLifetime) return;
        try {
            await client.setLifetime({ ...ref, runId, lifetime });
            setCatalogReload((n) => n + 1);
        } catch (err) {
            setLogErrors((current) => ({ ...current, [runId]: (err as Error)?.message || t.startFailed }));
        }
    }

    return <div hidden={!active} className={`dotcmd${className ? ` ${className}` : ''}`}>
        <div className="dotcmd-stream" ref={streamRef}>
            {runs.length ? <div className="dotcmd-stream-head">
                <CmdClearRuns disabled={!runs.length} loading={clearing} text={t} onClear={() => { void clearRuns(); }} />
            </div> : null}
            {runs.map((run, index) => {
                const id = run.runId || '';
                const meta = liveById[id];
                const status: string = meta?.status ?? run.status ?? '';
                // A start that has no id yet already runs as far as the reader is
                // concerned; only Stop has to wait for an id to name.
                const live = status === 'running' || status === 'starting';
                const open = run.key === expandedKey;
                const shown = { ...run, status: cmdRunDisplayStatus({ status }), exitCode: meta?.exitCode ?? run.exitCode, error: run.error };
                return <CmdRun key={run.key} run={shown}
                    index={index + 1} open={open} log={logs[id] || ''} live={live}
                    error={run.error || (id ? logErrors[id] : null) || null} wrap={wrapLines}
                    ttyInput={live && !!id && meta?.ttyInput === true} cmdRef={ref}
                    client={client} terminalUrl={terminalUrl} renderTerminal={renderTerminal} text={t}
                    stopping={!!stopping[id]} onToggle={() => setOpenKey(open ? '' : run.key)}
                    onWrap={(wrap) => { setWrapLines(wrap); writeCmdLogWrap(wrap, wrapStorageKey); }}
                    onUse={() => { setQuery(run.command); setPicked(0); setHistoryIndex(-1); }}
                    onStop={live && id ? () => { void stop(id); } : undefined}
                    onLifetime={live && id && run.lifetime ? (next) => { void flipLifetime(id, next); } : undefined} />;
            })}
            {!runs.length ? <div className="dotcmd-empty">{catalogError ?? t.typeCommandEmpty}</div> : null}
        </div>
        <CmdComposer query={query} picked={picked} rows={rows} starting={starting}
            total={search.total} candidates={search.candidates} stale={search.searching}
            dismissed={searchDismissed} onDismiss={dismissSearch}
            startError={startError} cwd={cwd} client={client} text={t}
            onCwd={async (path) => {
                const next = await client.putCwd({ ...ref, path, cwd: frozenCwd });
                setCwd(next);
                // The chip follows the server's answer either way: a dir-keyed
                // tab has no separate frozen base to protect.
                onCwdChange?.(next.cwd);
                setCatalogReload((n) => n + 1);
            }}
            onQuery={(value) => { setQuery(value); setPicked(0); setHistoryIndex(-1); }}
            onPick={(index, command) => {
                // Pointer picks follow the same rule as Tab: a row from the
                // previous query is shown, but it is not acceptable.
                if (search.searching) return;
                setPicked(index);
                if (!command) return;
                const row = rows[index];
                if (row?.source === 'dir' || row?.source === 'file') {
                    setQuery(cmdReplaceLastToken(query, command));
                    setHistoryIndex(-1);
                    return;
                }
                setQuery(command);
                setHistoryIndex(-1);
            }}
            lifetime={lifetime}
            onLifetime={toggleLifetime}
            onRun={(command) => { void start(command); }}
            onStash={() => {
                remember(query);
                setQuery('');
                setPicked(0);
            }}
            onHistory={(step) => {
                const draft = historyIndex === -1 ? query : historyDraft;
                if (historyIndex === -1) setHistoryDraft(query);
                const next = cmdComposerHistoryRecall(history, draft, historyIndex, step);
                setHistoryIndex(next.index);
                setQuery(next.query);
                setPicked(0);
            }}
            onMore={() => { void moreSuggest(); }} />
    </div>;
}
