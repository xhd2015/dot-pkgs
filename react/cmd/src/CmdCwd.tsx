import { useEffect, useRef, useState } from 'react';
import type { CmdClient, CmdCwdView, CmdDirEntry } from './cmdClient.ts';
import { CmdButton } from './CmdButton.tsx';
import { cmdCwdMissing } from './cmdCatalog.ts';
import { cmdPathComplete, cmdPathEntryMatches, cmdPathFragment, cmdPathListDir } from './cmdPath.ts';
import type { CmdText } from './cmdText.ts';

/**
 * Folder chip + recent dirs. The path field stays 16px so iOS will not zoom.
 * Child-directory completion comes from the host's optional client.listDir.
 */
export function CmdCwd({ view, client, text, onSelect }: {
    view: CmdCwdView | null;
    client: CmdClient;
    text: Pick<CmdText, 'pathFieldDirs' | 'clearPath' | 'workingDirectory' | 'couldNotChangeDirectory' | 'cmdCwdChipMissing'>;
    onSelect: (path: string) => Promise<void>;
}) {
    const [open, setOpen] = useState(false);
    const [draft, setDraft] = useState('');
    const [error, setError] = useState<string | null>(null);
    const [saving, setSaving] = useState(false);
    const [entries, setEntries] = useState<CmdDirEntry[]>([]);
    const fieldRef = useRef<HTMLTextAreaElement | null>(null);
    const display = view?.display || view?.cwd || '';
    const missing = cmdCwdMissing(view);

    useEffect(() => {
        if (!open) return;
        const dir = cmdPathListDir(draft);
        if (!dir || !client.listDir) {
            setEntries([]);
            return;
        }
        const controller = new AbortController();
        const timer = window.setTimeout(() => {
            void client.listDir!(dir, controller.signal)
                .then((listing) => { if (!controller.signal.aborted) setEntries(listing); })
                .catch(() => { if (!controller.signal.aborted) setEntries([]); });
        }, 160);
        return () => { window.clearTimeout(timer); controller.abort(); };
    }, [open, draft, client]);

    useEffect(() => {
        const field = fieldRef.current;
        if (!field) return;
        field.style.height = 'auto';
        field.style.height = `${Math.min(132, Math.max(22, field.scrollHeight))}px`;
    }, [draft, open]);

    async function apply(path: string) {
        const next = path.trim();
        if (!next || saving) return;
        setSaving(true);
        setError(null);
        try {
            await onSelect(next);
            setOpen(false);
        } catch (err) {
            setError((err as Error)?.message || text.couldNotChangeDirectory);
        } finally {
            setSaving(false);
        }
    }

    const rows = cmdPathEntryMatches(entries, cmdPathFragment(draft));

    return <div className="dotcmd-cwd">
        {open ? <div className="dotcmd-cwd-menu">
            <div className="dotcmd-cwd-path">
                <textarea
                    ref={fieldRef}
                    rows={1}
                    autoFocus
                    value={draft}
                    placeholder="$X/…  ~/…  or /abs"
                    onChange={(event) => setDraft(event.target.value)}
                    onKeyDown={(event) => {
                        if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing) return;
                        event.preventDefault();
                        void apply(draft);
                    }}
                />
                {draft ? <CmdButton variant="text" icon="close" aria-label={text.clearPath} onClick={() => setDraft('')} /> : null}
            </div>
            {error ? <span className="dotcmd-notice is-danger">{error}</span> : null}
            {rows.rows.length ? <div className="dotcmd-cwd-sug" role="listbox" aria-label={text.pathFieldDirs}>
                {rows.rows.map((row) => {
                    const frag = cmdPathFragment(draft);
                    return <button key={row.path} type="button" role="option" aria-selected={false}
                        className="dotcmd-cwd-sug-row" title={row.path}
                        onMouseDown={(event) => event.preventDefault()}
                        onClick={() => setDraft(cmdPathComplete(draft, row.name))}>
                        <span className="dotcmd-cwd-sug-name">
                            <b>{row.name.slice(0, frag.prefix.length)}</b>{row.name.slice(frag.prefix.length)}/
                        </span>
                        <span className="dotcmd-cwd-sug-path">{row.path}</span>
                    </button>;
                })}
            </div> : null}
            {(view?.recent ?? []).map((row) => (
                <button key={row.path} type="button"
                    className={`dotcmd-cwd-row${row.path === view?.cwd ? ' is-on' : ''}`}
                    onClick={() => { void apply(row.path); }}>
                    {row.display || row.path}
                </button>
            ))}
        </div> : null}
        <button type="button" className={`dotcmd-cwd-chip${missing ? ' is-missing' : ''}`}
            aria-label={missing
                ? text.cmdCwdChipMissing.replace('{path}', display)
                : (display ? `${text.workingDirectory} ${display}` : text.workingDirectory)}
            onClick={() => {
                setDraft(view?.display || view?.cwd || '');
                setError(null);
                setOpen((current) => !current);
            }}>
            <svg viewBox="0 0 16 16" fill="none" aria-hidden="true">
                <path d="M2 4.5A1.5 1.5 0 0 1 3.5 3h2.2c.3 0 .6.1.8.4l.7.9h5.3A1.5 1.5 0 0 1 14 5.8v6.7A1.5 1.5 0 0 1 12.5 14h-9A1.5 1.5 0 0 1 2 12.5z"
                    stroke="currentColor" strokeWidth="1.3" />
            </svg>
            <span>{missing ? '⚠ ' : ''}{display || '…'}</span>
            <span aria-hidden="true">{open ? '▴' : '▾'}</span>
        </button>
    </div>;
}
