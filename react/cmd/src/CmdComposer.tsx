import { useEffect, useRef } from 'react';
import type { CmdClient, CmdCwdView } from './cmdClient.ts';
import { CmdButton } from './CmdButton.tsx';
import { CmdCwd } from './CmdCwd.tsx';
import { CmdIcon } from './CmdIcon.tsx';
import { cmdCdMainIntent, cmdCdRunPath, cmdCwdMissing, cmdRecentText, type CmdPaletteRow } from './cmdCatalog.ts';
import { cmdEscCancels, cmdPickAcceptable, cmdSuggestShown } from './cmdPaletteSearch.ts';
import { cmdViewTarget } from './cmdView.ts';
import type { CmdText } from './cmdText.ts';
import type { CmdLifetime } from './cmdLifetime.ts';

/** Bottom command field: one empty row, grows to show the full command, Run. */
export function CmdComposer({ query, picked, rows, starting, total, candidates, stale, dismissed, startError, cwd, client, text, lifetime, onLifetime, onCwd, onQuery, onPick, onRun, onStash, onHistory, onMore, onDismiss }: {
    query: string;
    picked: number;
    rows: CmdPaletteRow[];
    starting: boolean;
    /** Every command that matched, and every candidate it was matched against. */
    total: number;
    candidates: number;
    /** A newer query is in flight; the visible rows are the previous answer. */
    stale: boolean;
    /** The user closed the sheet; Esc dismisses the whole search, not one render. */
    dismissed: boolean;
    startError?: string | null;
    cwd: CmdCwdView | null;
    client: CmdClient;
    text: CmdText;
    /** What the next command's lifetime is: attached dies with Eluc, detached outlives it. */
    lifetime: CmdLifetime;
    onLifetime: () => void;
    onCwd: (path: string) => Promise<void>;
    onQuery: (value: string) => void;
    onPick: (index: number, command?: string) => void;
    onRun: (command: string) => void;
    onStash: () => void;
    onHistory: (step: number) => void;
    onMore: () => void;
    onDismiss: () => void;
}) {
    const typed = query.trim();
    const view = cmdViewTarget(query);
    const viewPath = view?.arg ?? '';
    const viewOpens = view !== null && viewPath !== '';
    const viewNeedsPath = view !== null && viewPath === '';
    // The tab's directory has gone: a shell line cannot run in it, and saying so
    // is the point -- the reader picks a directory that exists. `cd` and `view`
    // still work, because they are how to leave or what to open.
    const cwdMissing = cmdCwdMissing(cwd);
    const leavesDir = cmdCdRunPath(typed) !== undefined || cmdCdMainIntent(typed) || viewOpens;
    const cwdBlocked = cwdMissing && typed !== '' && !leavesDir;
    const suggestRef = useRef<HTMLDivElement | null>(null);
    const fieldRef = useRef<HTMLTextAreaElement | null>(null);
    const showSuggest = cmdSuggestShown(query, rows.length, dismissed);

    useEffect(() => {
        suggestRef.current?.querySelector('.is-picked')?.scrollIntoView({ block: 'nearest' });
    }, [picked, showSuggest]);

    useEffect(() => {
        const field = fieldRef.current;
        if (!field) return;
        field.style.height = '22px';
        field.style.height = `${Math.min(132, Math.max(22, field.scrollHeight))}px`;
    }, [query]);

    return <div className="dotcmd-composer">
        {showSuggest ? <div className="dotcmd-suggest" ref={suggestRef} onScroll={(event) => {
            const box = event.currentTarget;
            if (box.scrollHeight - box.scrollTop - box.clientHeight < 48) onMore();
        }}>
            <div className="dotcmd-suggest-count" aria-live="polite">{total}/{candidates}</div>
            {rows.map((row, index) => (
                <button key={(row.runId || row.source + ':' + row.command) + ':' + index} type="button"
                    className={`dotcmd-suggest-row${index === picked ? ' is-picked' : ''}${row.source === 'dir' ? ' is-dir' : ''}${row.source === 'file' ? ' is-file' : ''}`}
                    onMouseDown={(event) => event.preventDefault()}
                    onClick={() => { if (cmdPickAcceptable(stale)) onPick(index, row.command); }}>
                    {row.source === 'dir' ? <CmdIcon name="folder" className="dotcmd-suggest-ico" /> : null}
                    {row.source === 'file' ? <CmdIcon name="file" className="dotcmd-suggest-ico" /> : null}
                    <span className="dotcmd-suggest-cmd">
                        {row.segments.map((segment, i) => (
                            segment.hit ? <em key={i}>{segment.text}</em> : <span key={i}>{segment.text}</span>
                        ))}
                    </span>
                    <span className="dotcmd-suggest-meta">{cmdRecentText(row)}</span>
                </button>
            ))}
        </div> : null}
        {startError ? <span className="dotcmd-notice is-danger">{startError}</span> : null}
        {cwdMissing ? <span className="dotcmd-notice is-danger">
            {text.cmdCwdMissing.replace('{path}', cwd?.display || cwd?.cwd || '')}
        </span> : null}
        <CmdCwd view={cwd} client={client} text={text} onSelect={onCwd} />
        <div className="dotcmd-bar">
            <CmdButton className={`dotcmd-lifetime${lifetime === 'detached' ? ' is-on' : ''}`} variant="text"
                icon={lifetime === 'detached' ? 'unlink' : 'link'}
                aria-label={lifetime === 'detached' ? text.detachedBadge : text.attachedBadge}
                title={text.detachedTitle} onClick={onLifetime} />
            <div className={`dotcmd-field${view ? ' is-view' : ''}`}>
                <span className="dotcmd-slot">
                    <span className="dotcmd-prompt">$</span>
                    <CmdIcon name="eye" className="dotcmd-eye" />
                </span>
                <div className="dotcmd-entry">
                    {view ? <span className="dotcmd-tok" aria-hidden="true"
                        style={{ left: `calc(${view.lead.length}ch - 2px)` }} /> : null}
                    <textarea
                        ref={fieldRef}
                        rows={1}
                        autoFocus
                        value={query}
                        placeholder={text.typeCommand}
                        aria-label={text.typeCommand}
                        onChange={(event) => onQuery(event.target.value)}
                        onKeyDown={(event) => {
                            if (event.key === 'Enter') {
                                if (event.shiftKey || event.nativeEvent.isComposing) return;
                                event.preventDefault();
                                if (!typed) return;
                                onDismiss();
                                if (!cwdBlocked) onRun(typed);
                                return;
                            }
                            if (event.key === 'Escape' && cmdEscCancels(showSuggest, stale)) {
                                event.preventDefault();
                                onDismiss();
                                return;
                            }
                            if (event.key === 'Tab') {
                                if (event.shiftKey || !showSuggest || !cmdPickAcceptable(stale)) return;
                                const row = rows[picked];
                                if (!row) return;
                                event.preventDefault();
                                onPick(picked, row.command);
                                return;
                            }
                            if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                                event.preventDefault();
                                if (showSuggest) {
                                    const next = event.key === 'ArrowDown'
                                        ? Math.min(rows.length - 1, picked + 1)
                                        : Math.max(0, picked - 1);
                                    if (next === rows.length - 1) onMore();
                                    onPick(next);
                                    return;
                                }
                                onHistory(event.key === 'ArrowUp' ? 1 : -1);
                                return;
                            }
                            if (event.key === 'PageDown' || event.key === 'PageUp') {
                                if (!showSuggest) return;
                                event.preventDefault();
                                const step = 10;
                                const next = event.key === 'PageDown'
                                    ? Math.min(rows.length - 1, picked + step)
                                    : Math.max(0, picked - step);
                                onPick(next);
                            }
                        }} />
                </div>
                {typed ? <CmdButton variant="text" icon="close-circle" aria-label={text.cmdComposerStash} onClick={onStash} /> : null}
            </div>
            <CmdButton variant="primary" icon={viewOpens ? 'external' : 'play'}
                disabled={!typed || viewNeedsPath || cwdBlocked} loading={starting}
                aria-label={viewOpens ? text.cmdViewOpen : text.run}
                onClick={() => { if (!cwdBlocked) onRun(typed); }} />
        </div>
        {viewOpens ? <p className="dotcmd-hint">
            {text.cmdViewHint.replace('{path}', viewPath)}
        </p> : null}
        {viewNeedsPath ? <p className="dotcmd-hint is-warn">{text.cmdViewNoPath}</p> : null}
    </div>;
}
