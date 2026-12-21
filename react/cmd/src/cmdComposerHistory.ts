import { historyRingRecall } from './composerHistoryRing.ts';

/** Newest-first ring of Cmd composer drafts and executed commands. */
export const CMD_COMPOSER_HISTORY_CAP = 20;

export const defaultCmdComposerStoragePrefix = 'dotcmd.composerHistory\0';

/**
 * The one tab that inherits a ring stored before tabs carried an address: the
 * first one. Every other tab starts empty, which is what keeps two Cmd tabs of
 * the same session from recalling each other's commands.
 */
export const cmdComposerHistoryLegacyTab = 'cmd:1';

export function cmdComposerHistoryKey(runner: string, sessionId: string, cwd: string, tab: string, prefix = defaultCmdComposerStoragePrefix): string {
    return prefix + runner + '\0' + sessionId + '\0' + cwd + '\0' + tab;
}

/** The pre-tab key: `runner`, `sessionId`, `cwd` only. */
function cmdComposerHistoryLegacyKey(runner: string, sessionId: string, cwd: string, prefix = defaultCmdComposerStoragePrefix): string {
    return prefix + runner + '\0' + sessionId + '\0' + cwd;
}

/** Prepend a trim-nonempty command. Consecutive duplicate of the newest is a no-op. */
export function cmdComposerHistoryStash(history: readonly string[], text: string): string[] {
    const value = text.trim();
    if (!value) return [...history];
    if (history[0] === value) return history.slice(0, CMD_COMPOSER_HISTORY_CAP);
    return [value, ...history].slice(0, CMD_COMPOSER_HISTORY_CAP);
}

/**
 * Walk the ring. `index` -1 is the live draft; 0 is newest. `step` +1 is older
 * (ArrowUp), -1 is newer (ArrowDown). Stops at the ends instead of wrapping.
 */
export function cmdComposerHistoryRecall(
    history: readonly string[],
    draft: string,
    index: number,
    step: number,
): { query: string; index: number } {
    /* The walk itself is `historyRingRecall`: the session composer walks the same
       ring over a different store, and one algorithm is what keeps the two boxes
       from disagreeing about where the ends are. */
    const next = historyRingRecall(history, draft, index, step);
    return { query: next.text, index: next.index };
}

export function parseCmdComposerHistory(raw: string | null): string[] {
    if (!raw) return [];
    try {
        const parsed: unknown = JSON.parse(raw);
        if (!Array.isArray(parsed)) return [];
        return parsed.filter((item): item is string => typeof item === 'string')
            .map((item) => item.trim())
            .filter(Boolean)
            .slice(0, CMD_COMPOSER_HISTORY_CAP);
    } catch {
        return [];
    }
}

export function readCmdComposerHistory(runner: string, sessionId: string, cwd: string, tab: string, prefix = defaultCmdComposerStoragePrefix): string[] {
    try {
        const stored = localStorage.getItem(cmdComposerHistoryKey(runner, sessionId, cwd, tab, prefix));
        if (stored != null) {
            return parseCmdComposerHistory(stored);
        }
        // A ring written before the tab existed has no address of its own. The
        // first tab adopts it once (write-through) instead of showing nothing
        // after an upgrade; a later tab starts empty.
        if (tab !== cmdComposerHistoryLegacyTab) {
            return [];
        }
        const legacy = parseCmdComposerHistory(localStorage.getItem(cmdComposerHistoryLegacyKey(runner, sessionId, cwd, prefix)));
        if (legacy.length) {
            writeCmdComposerHistory(runner, sessionId, cwd, tab, legacy, prefix);
        }
        return legacy;
    } catch {
        return [];
    }
}

export function writeCmdComposerHistory(runner: string, sessionId: string, cwd: string, tab: string, history: readonly string[], prefix = defaultCmdComposerStoragePrefix) {
    try {
        localStorage.setItem(cmdComposerHistoryKey(runner, sessionId, cwd, tab, prefix), JSON.stringify(history.slice(0, CMD_COMPOSER_HISTORY_CAP)));
    } catch {
        // Private mode can refuse storage; the in-memory ring still works.
    }
}
