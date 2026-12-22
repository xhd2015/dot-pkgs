/**
 * What the tty input bar sends for one line: the typed text plus the carriage
 * return a terminal's Enter key produces. An empty line is still a CR, which
 * is how a prompt waiting for Enter is answered.
 */
export function cmdTtyLine(text: string): string {
    return `${text}\r`;
}

/** ^C: the terminal's interrupt character; the tty line discipline turns it into SIGINT. */
export const cmdTtyInterrupt = '\x03';

/**
 * Whether a run row gets the tty input control. The server advertises it only
 * for a live run whose terminal is still in this process; the id names the pty
 * the bytes are typed into.
 */
export function cmdTtyAttachable(runId: string | undefined, ttyInput: boolean | undefined, live: boolean): boolean {
    return live && !!runId && ttyInput === true;
}

/**
 * What the bar opens in: masked. A tty line is what answers a login or sudo
 * prompt, so the first thing typed must not sit in plain sight on the screen;
 * the eye button reveals it for one glance.
 */
export const cmdTtyPasswordDefault = true;

/** The input's HTML type: masked in password mode, plain text otherwise. */
export function cmdTtyFieldType(passwordMode: boolean): 'text' | 'password' {
    return passwordMode ? 'password' : 'text';
}
