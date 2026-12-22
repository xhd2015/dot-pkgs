import type { CmdClient } from './cmdClient.ts';
import type { CmdTerminalRenderer } from './CmdTerminal.tsx';
import type { CmdText } from './cmdText.ts';

export type CmdRunFinished = {
    runId: string;
    status: string;
    exitCode?: number;
    cwd?: string;
    dir?: string;
};

export type CmdPanelProps = {
    runner: string;
    sessionId: string;
    /** The row this tab runs against; the Cmd API is addressed with it. */
    internalSessionId: number;
    /**
     * Keys this transcript by directory instead of by agent session. The
     * /terminal page's Cmd tabs belong to a checkout the user picked, not to a
     * session, so they pass this and leave the pair empty.
     */
    dir?: string;
    active: boolean;
    /** This tab's address (`cmd:1`, `cmd:2`, ...). */
    tab: string;
    /** The checkout this tab was created in; absent keeps the session cwd. */
    cwd?: string;
    /** Host-provided API client; the component never calls fetch itself. */
    client: CmdClient;
    /** Optional label overrides; defaults are English. */
    text?: Partial<CmdText>;
    /** localStorage prefix for the composer ring. */
    storagePrefix?: string;
    /** localStorage key for log line wrapping. */
    logWrapKey?: string;
    /** localStorage key for the composer's lifetime choice; one per Cmd tab. */
    lifetimeKey?: string;
    onCwdChange?: (path: string) => void;
    lastRunId?: string;
    onRunId?: (runId: string) => void;
    /** Fired once when a run reaches a terminal status. */
    onRunFinished?: (info: CmdRunFinished) => void;
    /** `view <path>` opens the file in a Preview tab instead of running the shell. */
    onOpenFile?: (path: string, root: string) => void;
    /** Optional replacement for the shared xterm TerminalView. */
    renderTerminal?: CmdTerminalRenderer;
    className?: string;
};
