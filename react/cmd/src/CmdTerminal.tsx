import type { ReactNode } from 'react';
import { TerminalView } from '@xhd2015/dot-pkgs-react-terminal';
import type { CmdRef } from './cmdClient.ts';
import { CmdButton } from './CmdButton.tsx';
import { CmdCopyButton } from './CmdCopyButton.tsx';
import { cmdRunStatusClass, cmdRunStatusText, type CmdPaletteItem } from './cmdCatalog.ts';
import type { CmdText } from './cmdText.ts';

export type CmdTerminalRenderer = (props: {
    url: string;
    sessionId: string;
    active: boolean;
    dispose: 'keep';
}) => ReactNode;

/** Terminal mode for one running Cmd execution: the shared xterm view. */
export function CmdTerminal({ run, index, live, stopping, cmdRef, terminalUrl, renderTerminal, text, onBack, onStop }: {
    run: CmdPaletteItem;
    index: number;
    live: boolean;
    stopping?: boolean;
    cmdRef: CmdRef;
    terminalUrl: (ref: CmdRef, runId: string) => string;
    renderTerminal?: CmdTerminalRenderer;
    text: Pick<CmdText, 'copyCmdLabel' | 'stop' | 'terminalMode' | 'backToLog'>;
    onBack: () => void;
    onStop?: () => void;
}) {
    const runId = run.runId || '';
    const status = run.status || (live ? 'running' : '');
    const tone = cmdRunStatusClass({ status, exitCode: run.exitCode });
    const url = runId ? terminalUrl(cmdRef, runId) : '';
    const term = renderTerminal ? renderTerminal({ url, sessionId: runId, active: true, dispose: 'keep' }) : (
        <TerminalView url={url} sessionId={runId} active dispose="keep" />
    );
    return <div className="dotcmd-terminalmode">
        <div className="dotcmd-terminalmode-head">
            <div className="dotcmd-runhead">
                <span className="dotcmd-chev" aria-hidden="true">▾</span>
                <span className="dotcmd-runmain">
                    <span className={`dotcmd-runn is-${tone || 'idle'}`} aria-label={status ? cmdRunStatusText({ status, exitCode: run.exitCode }) : undefined}>{index}</span>
                    <span className="dotcmd-prompt">$</span>
                    <span className="dotcmd-runcmd" title={run.command}>{run.command}</span>
                </span>
                <span className="dotcmd-runcopy">
                    <CmdCopyButton text={run.command} ariaLabel={text.copyCmdLabel} />
                </span>
                <span className="dotcmd-runmeta">
                    <CmdButton className="dotcmd-backlog" icon="back" onClick={onBack}>{text.backToLog}</CmdButton>
                    <span className="dotcmd-runacts">
                        <CmdButton className="dotcmd-terminalbtn is-on" icon="terminal" aria-label={text.terminalMode} aria-pressed={true} onClick={onBack} />
                        {live && onStop ? <CmdButton danger icon="stop" loading={stopping} aria-label={text.stop} onClick={onStop} /> : null}
                    </span>
                </span>
            </div>
        </div>
        <div className="dotcmd-terminalmode-frame">
            <div className="dotcmd-terminal-frame">
                {term}
            </div>
        </div>
    </div>;
}
