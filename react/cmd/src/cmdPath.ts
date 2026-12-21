import type { CmdDirEntry } from './cmdClient.ts';

export const cmdPathSuggestLimit = 40;

export type CmdPathFragment = { parent: string; prefix: string };

/** Split a typed path into the directory to list and the prefix to filter by. */
export function cmdPathFragment(text: string): CmdPathFragment {
    const cut = text.lastIndexOf('/');
    if (cut < 0) return { parent: '', prefix: text };
    return { parent: text.slice(0, cut + 1), prefix: text.slice(cut + 1) };
}

/** The directory a fragment's rows are listed from. */
export function cmdPathListDir(text: string): string {
    const cut = text.lastIndexOf('/');
    return cut < 0 ? '' : text.slice(0, cut + 1);
}

/** Text after a completion is picked: name and a trailing slash. */
export function cmdPathComplete(text: string, name: string, fragment: CmdPathFragment = cmdPathFragment(text)): string {
    return `${fragment.parent}${name}/`;
}

export type CmdPathRow = { name: string; path: string };
export type CmdPathMatches = { rows: CmdPathRow[]; total: number };

/** Filter directory entries by the typed prefix; hidden entries need a dot. */
export function cmdPathEntryMatches(entries: readonly CmdDirEntry[], fragment: CmdPathFragment, limit = cmdPathSuggestLimit): CmdPathMatches {
    const needle = fragment.prefix.toLowerCase();
    const showHidden = fragment.prefix.startsWith('.');
    const matched = entries
        .filter((entry) => entry.kind === 'dir')
        .filter((entry) => (showHidden || !entry.name.startsWith('.')) && !entry.name.startsWith('$'))
        .filter((entry) => entry.name.toLowerCase().startsWith(needle))
        .sort((left, right) => {
            const a = left.name.toLowerCase();
            const b = right.name.toLowerCase();
            return a < b ? -1 : a > b ? 1 : 0;
        });
    return {
        rows: matched.slice(0, limit).map((entry) => ({ name: entry.name, path: entry.path })),
        total: matched.length,
    };
}
