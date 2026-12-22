export type CmdText = {
    cmdClearConfirm: string;
    cmdClearOk: string;
    cmdClearRuns: string;
    cmdComposerStash: string;
    cmdCwdMissing: string;
    cmdCwdChipMissing: string;
    cmdViewHint: string;
    cmdViewNoPath: string;
    cmdViewOpen: string;
    pathFieldDirs: string;
    copyCmdLabel: string;
    useCmdLabel: string;

    typeCommand: string;
    typeCommandEmpty: string;
    /** The one control on the composer: attached dies with Eluc, detached outlives it. */
    attachedBadge: string;
    detachedBadge: string;
    detachedTitle: string;
    /** Shown on a run this server adopted: {pid} is the process it found running. */
    adoptedNote: string;
    run: string;
    stop: string;
    wrapLines: string;
    terminalMode: string;
    ttyInput: string;
    backToLog: string;
    clearPath: string;
    workingDirectory: string;
    couldNotChangeDirectory: string;
    loadCommandsFailed: string;
    startFailed: string;
    clearRunsFailed: string;
    stopFailed: string;
    sendInputFailed: string;
    lostRunLog: string;
    typeInput: string;
    sendInput: string;
    showInput: string;
    hideInput: string;
    closeInput: string;
    ctrlC: string;
    logOutputLabel: string;
    logStreamingLabel: string;
    logHide: string;
    logShow: string;
    latestOutput: string;
};

export const defaultCmdText: CmdText = {
    cmdClearConfirm: 'Clear all commands in this tab?',
    cmdClearOk: 'Clear',
    cmdClearRuns: 'Clear all run records',
    cmdComposerStash: 'Stash to history and clear',
    cmdCwdMissing: 'Working directory no longer exists: {path}. Choose a directory to continue.',
    cmdCwdChipMissing: 'Working directory {path} no longer exists',
    cmdViewHint: 'Enter · opens {path} in a Preview tab',
    cmdViewNoPath: 'view: needs a file path',
    cmdViewOpen: 'Open in a Preview tab',
    pathFieldDirs: 'Directories',
    copyCmdLabel: 'Copy command',
    useCmdLabel: 'Use command',

    typeCommand: 'Type a command',
    attachedBadge: 'attached',
    detachedBadge: 'detached',
    detachedTitle: 'Keep running after Eluc exits',
    adoptedNote: 'started by a previous Eluc · pid {pid}',
    typeCommandEmpty: 'Type a command to run it here',
    run: 'Run',
    stop: 'Stop',
    wrapLines: 'Wrap lines',
    terminalMode: 'Terminal mode',
    ttyInput: 'tty input',
    backToLog: 'Back to log',
    clearPath: 'Clear path',
    workingDirectory: 'Working directory',
    couldNotChangeDirectory: 'Could not change directory',
    loadCommandsFailed: 'Failed to load commands',
    startFailed: 'Failed to start the command',
    clearRunsFailed: 'Failed to clear run history',
    stopFailed: 'Failed to stop the command',
    sendInputFailed: 'Failed to send input',
    lostRunLog: 'Lost the run log',
    typeInput: 'Type input',
    sendInput: 'Send input',
    showInput: 'Show input',
    hideInput: 'Hide input',
    closeInput: 'Close input',
    ctrlC: 'Ctrl+C',
    logOutputLabel: 'Command output',
    logStreamingLabel: 'Running…',
    logHide: 'Hide log',
    logShow: 'Show log',
    latestOutput: 'Latest output',
};

export function resolveCmdText(overrides?: Partial<CmdText>): CmdText {
    if (!overrides) return defaultCmdText;
    return { ...defaultCmdText, ...overrides };
}
