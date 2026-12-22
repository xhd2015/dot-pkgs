import { useEffect, useRef, useState, type FormEvent } from 'react';
import type { CmdClient, CmdRef } from './cmdClient.ts';
import { CmdButton } from './CmdButton.tsx';
import { CmdCopyButton } from './CmdCopyButton.tsx';
import { CmdLog } from './CmdLog.tsx';
import { CmdTerminal, type CmdTerminalRenderer } from './CmdTerminal.tsx';
import { cmdAdoptedNote, cmdRunStatusClass, cmdRunStatusText, type CmdPaletteItem } from './cmdCatalog.ts';
import { cmdTtyAttachable, cmdTtyFieldType, cmdTtyInterrupt, cmdTtyLine, cmdTtyPasswordDefault } from './cmdTtyInput.ts';
import type { CmdText } from './cmdText.ts';

/** One Cmd execution: command header, copy, optional stop, tty input, collapsible log. */
export function CmdRun({ run, index, open, log, live, error, wrap, stopping, ttyInput, cmdRef, client, terminalUrl, renderTerminal, text, onToggle, onWrap, onUse, onStop, onLifetime }: {
    run: CmdPaletteItem;
    index: number;
    open: boolean;
    log: string;
    live: boolean;
    error?: string | null;
    wrap: boolean;
    stopping?: boolean;
    /** The server says this live run's terminal accepts input. */
    ttyInput?: boolean;
    cmdRef: CmdRef;
    client: CmdClient;
    terminalUrl: (ref: CmdRef, runId: string) => string;
    renderTerminal?: CmdTerminalRenderer;
    text: CmdText;
    onToggle: () => void;
    onWrap: (wrap: boolean) => void;
    onUse: () => void;
    onStop?: () => void;
    /** Change how long this run may live while it is still running. */
    onLifetime?: (next: 'attached' | 'detached') => void;
}) {
    const runId = run.runId || '';
    const canInput = cmdTtyAttachable(runId, ttyInput, live);
    const [inputOpen, setInputOpen] = useState(false);
    const [draft, setDraft] = useState('');
    const [sending, setSending] = useState(false);
    const [inputError, setInputError] = useState<string | null>(null);
    const [passwordMode, setPasswordMode] = useState(cmdTtyPasswordDefault);
    const [terminalOpen, setTerminalOpen] = useState(false);
    const fieldRef = useRef<HTMLInputElement | null>(null);

    // Only an explicit tap opens the bar; a card appearing must not raise the keyboard.
    useEffect(() => {
        if (inputOpen) fieldRef.current?.focus();
    }, [inputOpen, passwordMode]);

    function openInput() {
        if (!open) onToggle();
        // Each open starts masked again: a draft left visible, or revealed for
        // a glance and then closed, must not be what the next prompt shows.
        setPasswordMode(cmdTtyPasswordDefault);
        setInputOpen(true);
    }

    function toggleTerminal() {
        if (terminalOpen) {
            setTerminalOpen(false);
            return;
        }
        if (!runId) return;
        if (!open) onToggle();
        setInputOpen(false);
        setTerminalOpen(true);
    }

    async function deliver(data: string): Promise<boolean> {
        if (!runId || sending) return false;
        setSending(true);
        try {
            await client.input({ ...cmdRef, runId, data });
            setInputError(null);
            return true;
        } catch (err) {
            setInputError((err as Error)?.message || text.sendInputFailed);
            return false;
        } finally {
            setSending(false);
        }
    }

    async function submitDraft() {
        if (await deliver(cmdTtyLine(draft))) {
            setDraft('');
        }
    }

    function onSubmit(event: FormEvent) {
        event.preventDefault();
        void submitDraft();
    }

    const status = run.status || (live ? 'running' : '');
    const tone = cmdRunStatusClass({ status, exitCode: run.exitCode });
    const showInput = canInput && open && inputOpen;
    return <article className={`dotcmd-run${open ? ' is-open' : ''}${live ? ' is-live' : ''}`}>
        <div className="dotcmd-runhead" onClick={onToggle}>
            <span className="dotcmd-chev" aria-hidden="true">{open ? '▾' : '▸'}</span>
            <span className="dotcmd-runmain">
                <span className={`dotcmd-runn is-${tone || 'idle'}`} aria-label={status ? cmdRunStatusText({ status, exitCode: run.exitCode }) : undefined}>{index}</span>
                <span className="dotcmd-prompt">$</span>
                <span className="dotcmd-runcmd" title={run.command}>{run.command}</span>
            </span>
            <span className="dotcmd-runcopy" onClick={(event) => event.stopPropagation()}>
                <CmdCopyButton text={run.command} ariaLabel={text.copyCmdLabel} />
                <CmdButton variant="text" icon="enter" aria-label={text.useCmdLabel} onClick={onUse} />
            </span>
            <span className="dotcmd-runmeta" onClick={(event) => event.stopPropagation()}>
                {open ? <label className="dotcmd-wrap">
                    <input type="checkbox" checked={wrap} onChange={(event) => onWrap(event.target.checked)} />
                    {text.wrapLines}
                </label> : null}
                <span className="dotcmd-runacts">
                    {run.lifetime ? <CmdButton className={`dotcmd-lifetime${run.lifetime === 'detached' ? ' is-on' : ''}`}
                        variant="text" icon={run.lifetime === 'detached' ? 'unlink' : 'link'}
                        disabled={!live || !onLifetime}
                        aria-label={run.lifetime === 'detached' ? text.detachedBadge : text.attachedBadge}
                        aria-pressed={run.lifetime === 'detached'} title={text.detachedTitle}
                        onClick={() => onLifetime?.(run.lifetime === 'detached' ? 'attached' : 'detached')} /> : null}
                    {canInput ? <CmdButton className={`dotcmd-terminalbtn${terminalOpen ? ' is-on' : ''}`}
                        variant="text" icon="terminal" aria-label={text.terminalMode} aria-pressed={terminalOpen} onClick={toggleTerminal} /> : null}
                    {canInput ? <CmdButton className={`dotcmd-inputbtn${showInput ? ' is-on' : ''}`}
                        variant="text" icon="key" aria-label={text.ttyInput} aria-pressed={showInput} onClick={openInput} /> : null}
                    {live && onStop ? <CmdButton variant="text" danger icon="stop" loading={stopping} aria-label={text.stop} onClick={onStop} /> : null}
                </span>
            </span>
        </div>
        {run.adopted ? <div className="dotcmd-runnote" title={text.adoptedNote}>
            {cmdAdoptedNote(text.adoptedNote, run.pid)}
        </div> : null}
        {open ? <div className="dotcmd-runlog">
            <CmdLog log={log} live={live} error={error} wrap={wrap} text={text} />
            {showInput ? <div className="dotcmd-runinput">
                <form className="dotcmd-runinput-bar" onSubmit={onSubmit}>
                    <span className="dotcmd-runinput-prompt" aria-hidden="true">›</span>
                    <div className="dotcmd-runinput-box">
                        <input ref={fieldRef} className="dotcmd-runinput-field" type={cmdTtyFieldType(passwordMode)} value={draft}
                            placeholder={text.typeInput} aria-label={text.ttyInput} enterKeyHint="send"
                            autoComplete="off" autoCapitalize="off" autoCorrect="off" spellCheck={false}
                            disabled={sending} onChange={(event) => setDraft(event.target.value)} />
                        <CmdButton className={`dotcmd-runinput-eye${passwordMode ? ' is-on' : ''}`}
                            variant="text" icon={passwordMode ? 'eye-off' : 'eye'} disabled={sending}
                            aria-label={passwordMode ? text.showInput : text.hideInput}
                            onClick={() => setPasswordMode((mode) => !mode)} />
                    </div>
                    <CmdButton className="dotcmd-runinput-key" variant="text" disabled={sending}
                        aria-label={text.ctrlC} onClick={() => { void deliver(cmdTtyInterrupt); }}>{'^C'}</CmdButton>
                    <CmdButton variant="primary" icon="send" loading={sending}
                        aria-label={text.sendInput} onClick={() => { void submitDraft(); }} />
                    <CmdButton variant="text" icon="close" aria-label={text.closeInput} onClick={() => setInputOpen(false)} />
                </form>
                {inputError ? <div className="dotcmd-runinput-error">{inputError}</div> : null}
            </div> : null}
        </div> : null}
        {terminalOpen ? <CmdTerminal run={run} index={index} live={live} stopping={stopping} cmdRef={cmdRef}
            terminalUrl={terminalUrl} renderTerminal={renderTerminal} text={text}
            onBack={() => setTerminalOpen(false)} onStop={onStop} /> : null}
    </article>;
}
