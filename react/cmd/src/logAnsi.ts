/** CSI / OSC leftovers from a PTY capture. Cursor junk is dropped; SGR color is kept for the desktop view. */

export type LogAnsiSpan = { text: string; cls: string };

/* eslint-disable no-control-regex -- ESC / BEL are the ANSI markers we parse */
const osc = /\u001b\][^\u0007\u001b]*(?:\u0007|\u001b\\)/g;
const csi = /\u001b\[[0-9;?]*[A-Za-z]/g;
/* eslint-enable no-control-regex */

/** `\r` rewrites the current line; `\n` still starts a new one. */
export function foldLogCarriageReturns(text: string): string {
    return text.replace(/\r\n/g, '\n').split('\n').map((line) => {
        const at = line.lastIndexOf('\r');
        return at < 0 ? line : line.slice(at + 1);
    }).join('\n');
}

export function stripLogAnsi(text: string): string {
    return foldLogCarriageReturns(text).replace(osc, '').replace(csi, '');
}

const fgClass: Record<number, string> = {
    30: 'fg-black', 31: 'fg-red', 32: 'fg-green', 33: 'fg-yellow',
    34: 'fg-blue', 35: 'fg-magenta', 36: 'fg-cyan', 37: 'fg-white',
    90: 'fg-bright-black', 91: 'fg-bright-red', 92: 'fg-bright-green', 93: 'fg-bright-yellow',
    94: 'fg-bright-blue', 95: 'fg-bright-magenta', 96: 'fg-bright-cyan', 97: 'fg-bright-white',
};

function classOf(bold: boolean, fg: string): string {
    return [bold ? 'is-bold' : '', fg].filter(Boolean).join(' ');
}

/** Desktop log: SGR → class names; cursor/erase CSI is skipped. */
export function logAnsiSpans(raw: string): LogAnsiSpan[] {
    const text = foldLogCarriageReturns(raw).replace(osc, '');
    const spans: LogAnsiSpan[] = [];
    let bold = false;
    let fg = '';
    let buf = '';
    const flush = () => {
        if (!buf) return;
        spans.push({ text: buf, cls: classOf(bold, fg) });
        buf = '';
    };
    for (let i = 0; i < text.length;) {
        if (text.charCodeAt(i) !== 0x1b) {
            buf += text[i];
            i += 1;
            continue;
        }
        const rest = text.slice(i);
        // eslint-disable-next-line no-control-regex -- CSI starts with ESC
        const seq = rest.match(/^\u001b\[[0-9;?]*([A-Za-z])/);
        if (!seq) {
            i += 1;
            continue;
        }
        i += seq[0].length;
        if (seq[1] !== 'm') continue;
        flush();
        const body = seq[0].slice(2, -1);
        const parts = body === '' ? [0] : body.split(';').map((n) => Number(n) || 0);
        for (let p = 0; p < parts.length; p++) {
            const code = parts[p];
            if (code === 0) {
                bold = false;
                fg = '';
            } else if (code === 1) bold = true;
            else if (code === 22) bold = false;
            else if (code === 39) fg = '';
            else if (fgClass[code]) fg = fgClass[code];
            else if (code === 38) {
                // 256/truecolor: skip the payload, keep the rest of the SGR list.
                if (parts[p + 1] === 5) p += 2;
                else if (parts[p + 1] === 2) p += 4;
            }
        }
    }
    flush();
    return spans;
}
