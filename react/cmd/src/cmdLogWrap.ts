export const defaultCmdLogWrapKey = 'dotcmd.logWrap';

/** Cmd log line wrapping. Missing key means wrap (the phone-friendly default). */
export function readCmdLogWrap(key = defaultCmdLogWrapKey): boolean {
    try {
        const raw = localStorage.getItem(key);
        return raw !== '0';
    } catch {
        return true;
    }
}

export function writeCmdLogWrap(wrap: boolean, key = defaultCmdLogWrapKey) {
    try {
        localStorage.setItem(key, wrap ? '1' : '0');
    } catch {
        // Private mode can refuse storage; in-memory wrap still works for the session.
    }
}
