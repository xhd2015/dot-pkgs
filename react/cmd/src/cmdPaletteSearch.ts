import type { CmdCatalogItem, CmdSuggestPage } from './cmdClient.ts';

/**
 * The palette's search state.
 *
 * `gen` is the identity of the request the rows belong to. It is the only
 * acceptance condition: a response snapped for an older query must never
 * change the list, even when text and offset are identical again (A → B → A),
 * because the rows behind it may be older than what the list already shows.
 */
export type CmdSearchState = {
    gen: number;
    items: CmdCatalogItem[];
    /** Every command that matched, and every candidate it was matched against. */
    total: number;
    candidates: number;
    searching: boolean;
};

export function cmdSearchIdle(gen: number): CmdSearchState {
    return { gen, items: [], total: 0, candidates: 0, searching: false };
}

/** Start a query. The previous rows stay on screen while the new ones load. */
export function cmdSearchStart(state: CmdSearchState, gen: number): CmdSearchState {
    return { ...state, gen, searching: true };
}

export function cmdSearchAccepted(state: CmdSearchState, gen: number, page: CmdSuggestPage): CmdSearchState {
    if (gen !== state.gen) return state;
    return { gen, items: page.items, total: page.total, candidates: page.candidates, searching: false };
}

/**
 * Append one page. Only the current generation is accepted, and only when the
 * page starts where the list ends; a page requested before a refresh cannot
 * interleave with the rows that replaced it.
 */
export function cmdSearchAppended(state: CmdSearchState, gen: number, offset: number, page: CmdSuggestPage): CmdSearchState {
    if (gen !== state.gen || offset !== state.items.length) return state;
    const seen = new Set(state.items.map((item) => item.source + '\u0000' + item.command));
    const items = state.items.slice();
    for (const item of page.items) {
        const key = item.source + '\u0000' + item.command;
        if (seen.has(key)) continue;
        seen.add(key);
        items.push(item);
    }
    return { ...state, items, total: page.total, candidates: page.candidates };
}

/** Whether the sheet is on screen: a non-empty field, rows, and no dismissal. */
export function cmdSuggestShown(query: string, rowCount: number, dismissed: boolean): boolean {
    return query.trim().length > 0 && rowCount > 0 && !dismissed;
}

/**
 * Whether Esc has something to cancel: an open sheet, or a query still in
 * flight. Without the second case a slow first page reopens what Esc closed.
 */
export function cmdEscCancels(shown: boolean, searching: boolean): boolean {
    return shown || searching;
}

/**
 * Whether a row may be accepted by pointer or Tab. Rows kept on screen while
 * a newer query loads are display-only: accepting one would put the previous
 * query's command into the field.
 */
export function cmdPickAcceptable(searching: boolean): boolean {
    return !searching;
}
