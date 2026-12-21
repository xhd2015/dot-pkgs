export function looksAbsPath(path: string): boolean {
    const p = path.trim();
    return p.startsWith('/') || p === '~' || p.startsWith('~/');
}

/** True when every needle character appears in order in hay. */
export function fuzzyMatch(needle: string, hay: string): boolean {
    const n = needle.trim().toLowerCase();
    if (!n) {
        return true;
    }
    const h = hay.toLowerCase();
    let i = 0;
    for (const ch of h) {
        if (ch === n[i]) {
            i += 1;
            if (i >= n.length) {
                return true;
            }
        }
    }
    return false;
}
