export type CmdLifetime = 'attached' | 'detached';

export const defaultCmdLifetimeKey = 'dotcmd.lifetime';

/**
 * The lifetime the Cmd tab gives the next command. Attached is the default: a
 * command that was never asked to outlive the server dies with it.
 */
export function readCmdLifetime(key = defaultCmdLifetimeKey): CmdLifetime {
    try {
        return localStorage.getItem(key) === 'detached' ? 'detached' : 'attached';
    } catch {
        return 'attached';
    }
}

export function writeCmdLifetime(lifetime: CmdLifetime, key = defaultCmdLifetimeKey) {
    try {
        localStorage.setItem(key, lifetime);
    } catch {
        // Private mode can refuse storage; the in-memory choice still holds for this tab.
    }
}

/** The toggle's next value: a chain that is cut keeps the command running. */
export function nextCmdLifetime(lifetime: CmdLifetime): CmdLifetime {
    return lifetime === 'detached' ? 'attached' : 'detached';
}

/** What the toggle is called out loud: the badge words the Services page uses. */
export function cmdLifetimeLabel(lifetime: CmdLifetime): 'attached' | 'detached' {
    return lifetime === 'detached' ? 'detached' : 'attached';
}
