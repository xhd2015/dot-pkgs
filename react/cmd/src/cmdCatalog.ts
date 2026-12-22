import type { CmdCatalogItem, CmdRunMeta } from './cmdClient.ts';
import { fuzzyMatch } from './fuzzyMatch.ts';

/**
 * One command in the Cmd palette, whichever list it came from.
 *
 * `recent` rows carry what happened last time (status, exit code); `history`
 * rows came from the host HISTFILE; `commands` rows carry where the command
 * was discovered (a package, a Makefile).
 */
export type CmdPaletteItem = {
    command: string;
    source: 'recent' | 'history' | 'commands' | 'dir' | 'file';
    detail?: string;
    runId?: string;
    status?: string;
    exitCode?: number;
    /** Why a start failed, shown inside its row. */
    error?: string;
    /** The match the server scored, already split into highlight runs. */
    spans?: { text: string; matched: boolean }[];
    /** The newest moment the command was used (run or shell history). */
    lastUsed?: string;
    /** The run's lifetime, for the toggle on its card. */
    lifetime?: string;
    /** True when this server adopted the run from a previous server's host. */
    adopted?: boolean;
    pid?: number;
};

/**
 * A Cmd tab's transcript row.
 *
 * `key` is the row's identity in the list, not the run's: a command the
 * composer has just started has a key before the server has an id, and the key
 * must survive the id arriving -- otherwise React remounts the card and the log
 * it is streaming flashes empty.
 */
export type CmdRunRow = CmdPaletteItem & { key: string };

/** Shell history rows shown when the palette query is empty. Typing searches the rest. */
export const cmdHistoryEmptyLimit = 20;

export type CmdSegment = { text: string; hit: boolean };

export type CmdPaletteRow = CmdPaletteItem & { segments: CmdSegment[] };

/**
 * Splits `text` into runs of matched and unmatched characters.
 *
 * The palette has to show *why* a row matched, not only that it did: fuzzy
 * search over `wrk --bring dot-pkgs` can match on characters scattered across
 * the words, and only marking them makes the order believable.
 */
export function cmdHighlight(needle: string, text: string): CmdSegment[] {
    const n = needle.trim().toLowerCase();
    if (!n) {
        return text ? [{ text, hit: false }] : [];
    }
    const lower = text.toLowerCase();
    const hit = new Array<boolean>(text.length).fill(false);
    let i = 0;
    for (let pos = 0; pos < lower.length && i < n.length; pos += 1) {
        if (lower[pos] === n[i]) {
            hit[pos] = true;
            i += 1;
        }
    }
    // No full match: leave the text unmarked rather than implying a partial one.
    if (i < n.length) {
        return text ? [{ text, hit: false }] : [];
    }
    const segments: CmdSegment[] = [];
    for (let pos = 0; pos < text.length; pos += 1) {
        const last = segments[segments.length - 1];
        if (last && last.hit === hit[pos]) {
            last.text += text[pos];
        } else {
            segments.push({ text: text[pos], hit: hit[pos] });
        }
    }
    return segments;
}

/**
 * A Cmd tab's identity: the url `openView` dedupes on.
 *
 * The tab has no address of its own -- the command runs server-side -- so the
 * name doubles as identity, exactly like a terminal tab.
 */
export function cmdTabURL(url?: string, name?: string): string {
    return url || 'cmd:' + (name || 'Cmd');
}

export function cmdTabLabel(name?: string): string {
    return name?.trim() || 'Cmd';
}

/**
 * Cmd executions first (one row per run, even when the command repeats), then
 * host shell history, then what the workspace declares. History and workspace
 * rows are listed once and lose to a Cmd run of the same command.
 */
export function mergeCmdCatalog(recent: CmdPaletteItem[], commands: CmdPaletteItem[], history: CmdPaletteItem[] = []): CmdPaletteItem[] {
    const seen = new Set<string>();
    const merged: CmdPaletteItem[] = [];
    for (const item of recent) {
        const command = item.command.trim();
        if (!command) {
            continue;
        }
        seen.add(command);
        merged.push({ ...item, command });
    }
    for (const item of history.concat(commands)) {
        const command = item.command.trim();
        if (!command || seen.has(command)) {
            continue;
        }
        seen.add(command);
        merged.push({ ...item, command });
    }
    return merged;
}

/** Catalog recent is newest-first; the transcript paints oldest at the top. */
export function cmdChronologicalRecent(recent: CmdPaletteItem[]): CmdPaletteItem[] {
    return recent.filter((item) => !!item.runId).slice().reverse();
}

/** The row drawn the moment Enter is pressed: no id yet, already running as far
 *  as the reader is concerned. `seq` keeps two starts apart. */
export function cmdOptimisticRun(command: string, seq: number): CmdRunRow {
    return { key: 'run-' + seq, command, source: 'recent', status: 'starting' };
}

/**
 * The transcript's rows, oldest first: the catalog's runs plus the row of a
 * start the server has not acknowledged yet.
 *
 * Only the run id dedupes. A catalog row that already carries that run keeps
 * the optimistic row's key, so the streaming card is not remounted. A row with
 * no id is swallowed only by the newest catalog row when that row is *running*
 * and names the same command: that is a start whose answer was lost, not a
 * second run. An older, exited run of the same command is history and never
 * absorbs a failed start -- a failure must stay on screen.
 */
export function cmdTranscriptRows(
    recent: CmdPaletteItem[],
    pending: CmdRunRow | null,
    keyForRun?: (runId: string) => string | undefined,
): CmdRunRow[] {
    // A run keeps the key it was born with: the optimistic row's key is
    // remembered for its run id, so it survives the catalog catching up *and*
    // the moment the pending row is dropped at exit.
    const rows = cmdChronologicalRecent(recent).map((item) => {
        const runId = item.runId || '';
        return { ...item, key: keyForRun?.(runId) || runId };
    });
    if (!pending) {
        return rows;
    }
    if (pending.runId) {
        const at = rows.findIndex((row) => row.runId === pending.runId);
        if (at >= 0) {
            rows[at] = { ...rows[at], key: pending.key };
            return rows;
        }
        return rows.concat(pending);
    }
    const newest = rows[rows.length - 1];
    if (newest && newest.status === 'running' && newest.command === pending.command) {
        rows[rows.length - 1] = { ...newest, key: pending.key };
        return rows;
    }
    return rows.concat(pending);
}

/** The status a card paints. A start with no id yet is already running to the
 *  reader -- spinner, live log -- it is only missing the id. */
export function cmdRunDisplayStatus(item: { status?: string }): string {
    return item.status === 'starting' ? 'running' : (item.status || '');
}

export function cmdLiveRun(items: CmdPaletteItem[], runId?: string): CmdPaletteItem | undefined {
    if (runId) {
        const match = items.find((item) => item.runId === runId);
        if (match) {
            return match;
        }
    }
    return items.find((item) => item.source === 'recent' && item.status === 'running' && item.runId);
}

/**
 * Running run ids, then the expanded row's run id when it is not already in
 * that list. The row key never goes in: a start with no id yet has nothing to
 * follow, and requesting `run-1` would be a request for a run that does not
 * exist.
 */
export function cmdFollowIds(items: CmdPaletteItem[], expandedRunId: string): string[] {
    const ids: string[] = [];
    const seen = new Set<string>();
    for (const item of items) {
        if (item.status !== 'running' || !item.runId || seen.has(item.runId)) continue;
        seen.add(item.runId);
        ids.push(item.runId);
    }
    if (expandedRunId && !seen.has(expandedRunId)) ids.push(expandedRunId);
    return ids;
}

export function filterCmdCatalog(items: CmdPaletteItem[], query: string): CmdPaletteItem[] {
    const needle = query.trim();
    if (!needle) {
        let history = 0;
        return items.filter((item) => {
            if (item.source !== 'history') {
                return true;
            }
            history += 1;
            return history <= cmdHistoryEmptyLimit;
        });
    }
    return items.filter((item) => item.source === 'dir' || item.source === 'file' || fuzzyMatch(needle, item.command));
}

/** First token is cd, so suggestions are directory completion. */
export function cmdIsCdQuery(query: string): boolean {
    return /^\s*cd(?:\s|$)/.test(query);
}

/** Last path token: after `cd` or after the last whitespace. */
export function cmdLastPathToken(query: string): string {
    if (cmdIsCdQuery(query)) {
        return query.replace(/^\s*cd\s*/, '');
    }
    const trimmed = query.replace(/^\s+/, '');
    const i = Math.max(trimmed.lastIndexOf(' '), trimmed.lastIndexOf('\t'));
    return i < 0 ? trimmed : trimmed.slice(i + 1);
}

/** Replaces the last token (or the `cd` argument) with a picked path. */
export function cmdReplaceLastToken(query: string, next: string): string {
    if (cmdIsCdQuery(query)) {
        return `cd ${next}`;
    }
    const trimmed = query.replace(/^\s+/, '');
    const i = Math.max(trimmed.lastIndexOf(' '), trimmed.lastIndexOf('\t'));
    const lead = query.match(/^\s*/)?.[0] ?? '';
    if (i < 0) {
        return lead + next;
    }
    return lead + trimmed.slice(0, i + 1) + next;
}

/** Simple `cd path` with one argument, so Run can PUT cwd instead of a subshell. */
/**
 * True when the tab's directory has gone. The API never substitutes another
 * directory for it: the chip shows the missing path and the composer refuses to
 * run there until the reader picks a directory that exists.
 */
export function cmdCwdMissing(view: { cwd?: string; available?: boolean } | null | undefined): boolean {
    return view != null && (view.cwd ?? '') !== '' && view.available === false;
}

export function cmdCdRunPath(command: string): string | undefined {
    const match = command.trim().match(/^cd(?:\s+(\S+))?$/);
    return match?.[1];
}

/** The one flag `cd` understands beyond a path: `--main` returns to the checkout
 *  everything else is derived from. A real directory called `--main` is not a
 *  case worth protecting, and the alternative (a magic string reaching the
 *  server) would hide the intent in the wrong layer. */
export const cmdCdMainFlag = '--main';

export function cmdCdMainIntent(command: string): boolean {
    return cmdCdRunPath(command) === cmdCdMainFlag;
}

/**
 * The row the palette shows for a typed command that is not in the catalog.
 *
 * Empty when the text is blank or exactly a listed command -- then the listed
 * row is already the way to run it.
 */
export function freeCmdCommand(query: string, items: CmdPaletteItem[]): string {
    const typed = query.trim();
    if (!typed) {
        return '';
    }
    return items.some((item) => item.command === typed) ? '' : typed;
}

type CmdStatusShape = { status: string; exitCode?: number };

/** Color token for the status chip. Non-zero exit uses the failed red. */
export function cmdRunStatusClass(meta: CmdStatusShape): string {
    if (meta.status === 'exited' && meta.exitCode) return 'failed';
    return meta.status;
}

/** How a finished run reads at a glance. */
export function cmdRunStatusText(meta: CmdStatusShape): string {
    switch (meta.status) {
        case 'running':
            return 'Running';
        case 'exited':
            return meta.exitCode ? 'Exited ' + meta.exitCode : 'Done';
        case 'stopped':
            return 'Stopped';
        case 'abandoned':
            return 'Interrupted';
        case 'failed':
            return meta.exitCode ? 'Failed · ' + meta.exitCode : 'Failed';
        default:
            return meta.status;
    }
}

/** The one-line summary shown beside a recent command. */
export function cmdRecentText(item: CmdPaletteItem): string {
    if (item.source === 'history') {
        return item.detail || 'history';
    }
    if (item.source !== 'recent' || !item.status) {
        return item.detail ?? '';
    }
    if (item.status === 'running') {
        return 'running';
    }
    if (item.status === 'exited') {
        return item.exitCode ? 'exit ' + item.exitCode : 'ok';
    }
    if (item.status === 'stopped') {
        return 'stopped';
    }
    if (item.status === 'abandoned') {
        return 'interrupted';
    }
    return 'failed';
}

/**
 * Rows for the suggestion sheet. The server already matched and ranked them,
 * including fzf's anchored and negated terms, so the client must not filter
 * again -- a query like `'gs` contains no `'` in any command. The server's
 * spans are the highlight, which keeps the marker on the occurrence that
 * actually scored.
 */
export function cmdPaletteRows(items: CmdPaletteItem[], query: string): CmdPaletteRow[] {
    return items.map((item) => ({
        ...item,
        segments: item.spans?.length
            ? item.spans.map((span) => ({ text: span.text, hit: span.matched }))
            : cmdHighlight(item.source === 'dir' || item.source === 'file' ? cmdLastPathToken(query) : query, item.command),
    }));
}

/** The palette row for a server suggestion. */
/** The note under a run this server adopted: {pid} is the process it runs as. */
export function cmdAdoptedNote(template: string, pid?: number): string {
    return template.replace('{pid}', pid ? String(pid) : '');
}

export function cmdItemOfSuggest(item: CmdCatalogItem): CmdPaletteItem {
    return {
        command: item.command,
        source: item.source === 'recent' || item.source === 'history' || item.source === 'dir' || item.source === 'file' ? item.source : 'commands',
        detail: item.detail,
        runId: item.runId,
        status: item.status,
        exitCode: item.exitCode,
        spans: item.spans,
        lastUsed: item.lastUsed,
        lifetime: item.lifetime,
        adopted: item.adopted,
        pid: item.pid,
    };
}

/** The palette row for a run the tab just started. */
export function cmdItemOfRun(meta: CmdRunMeta): CmdPaletteItem {
    return {
        command: meta.command,
        source: 'recent',
        runId: meta.runId,
        status: meta.status,
        exitCode: meta.exitCode,
        lifetime: meta.lifetime,
        adopted: meta.adopted,
        pid: meta.pid,
    };
}
