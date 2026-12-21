/**
 * `view <path>` in the Cmd tab is not a shell command: the tab opens the file
 * instead of spawning a run. The whole grammar lives here, so the field that
 * paints the verb and the Run button that skips the shell can never disagree
 * about what is being typed.
 */
export type CmdViewTarget = {
    /** Leading blanks, so a highlight can sit exactly where the verb starts. */
    lead: string;
    /** The path exactly as typed; empty for a bare `view`. */
    arg: string;
};

/**
 * Anything a shell would expand or quote. Such a line still runs in the shell:
 * `\view` is the escape hatch to a real `view` binary, and `view *.go` is a
 * glob, not a file name.
 */
const cmdViewShellChars = /[\\'"`$|&;<>()*?{}[\]]/;

/**
 * One verb and at most one blank-separated token. Multi-line input, a second
 * argument and trailing words all fall through: only a plain path is ours.
 */
const cmdViewCommand = /^([ \t]*)view(?:[ \t]+(\S+))?[ \t]*$/;

/**
 * The target of a `view` command, or null when the line belongs to the shell.
 * A bare `view` is still a target: the field already knows what to say about it,
 * so it must not become a shell run that fails with "command not found".
 */
export function cmdViewTarget(query: string): CmdViewTarget | null {
    const match = cmdViewCommand.exec(query);
    if (!match) return null;
    const arg = match[2] ?? '';
    // `~/x` is the shell's job (tilde expansion); a bare `~` never reaches here.
    if (arg && (cmdViewShellChars.test(arg) || arg.startsWith('~'))) return null;
    return { lead: match[1], arg };
}

/** True when the field should show the view state, path or not. */
export function cmdIsViewQuery(query: string): boolean {
    return cmdViewTarget(query) !== null;
}

/**
 * Resolve the typed path against the tab's cwd and make it absolute. The tab,
 * not the session, owns its directory, and the file endpoint resolves a
 * relative path against the session cwd — so the client always sends absolute.
 */
export function cmdViewAbsPath(cwd: string, target: string): string {
    const typed = target.trim();
    if (!typed) return cwd;
    if (typed.startsWith('/')) return cmdViewClean(typed);
    const base = cwd.trim();
    if (!base) return typed;
    return cmdViewClean(`${base}/${typed}`);
}

function cmdViewClean(path: string): string {
    const out: string[] = [];
    for (const part of path.split('/')) {
        if (!part || part === '.') continue;
        if (part === '..') {
            out.pop();
            continue;
        }
        out.push(part);
    }
    return `/${out.join('/')}`;
}
