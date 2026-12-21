/**
 * Walking a newest-first history ring, for every box that has one.
 *
 * Two boxes walk the same rule today: the Cmd tab's ring of commands it keeps
 * in localStorage, and the session composer's ring of the messages the log
 * already holds. The *storage* differs (a local ring vs the transcript), and so
 * does what starts a walk, but the arithmetic in between must not: an ↑ that
 * stops one entry short at the top, or a ↓ that comes back to the wrong draft,
 * is the same bug in both places and it is the kind of bug a copy produces.
 *
 * `index` -1 is the live draft -- the words the reader had before the walk
 * started. `0` is the newest entry. `step` +1 is older (ArrowUp), -1 is newer
 * (ArrowDown). The ends stop instead of wrapping: an ↑ at the oldest entry is
 * the soundest place to find the beginning of the history, not the newest
 * command a second time.
 */
export function historyRingRecall(
    history: readonly string[],
    liveDraft: string,
    index: number,
    step: number,
): { text: string; index: number } {
    if (!history.length) return { text: liveDraft, index: -1 };
    const next = index + step;
    if (next <= -1) return { text: liveDraft, index: -1 };
    if (next >= history.length) {
        return { text: history[history.length - 1] ?? liveDraft, index: history.length - 1 };
    }
    return { text: history[next] ?? liveDraft, index: next };
}
