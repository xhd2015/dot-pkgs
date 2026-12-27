import type { SVGProps } from 'react';

export type CmdIconName =
    | 'delete'
    | 'copy'
    | 'check'
    | 'enter'
    | 'stop'
    | 'play'
    | 'send'
    | 'close'
    | 'close-circle'
    | 'key'
    | 'eye'
    | 'eye-off'
    | 'terminal'
    | 'back'
    | 'folder'
    | 'file'
    | 'external'
    | 'link'
    | 'unlink';

/** Small inline icon set: the package has no icon-library dependency. */
export function CmdIcon({ name, ...props }: { name: CmdIconName } & SVGProps<SVGSVGElement>) {
    const common = {
        viewBox: '0 0 24 24',
        fill: 'none',
        stroke: 'currentColor',
        strokeWidth: 1.8,
        strokeLinecap: 'round' as const,
        strokeLinejoin: 'round' as const,
        'aria-hidden': true,
        ...props,
    };
    switch (name) {
        case 'delete':
            return <svg {...common}><path d="M5 7h14M9 7V5h6v2M7 7l1 12h8l1-12M10 10.5v5M14 10.5v5" /></svg>;
        case 'copy':
            return <svg {...common}><rect x="8" y="8" width="11" height="12" rx="2" /><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h2" /></svg>;
        case 'check':
            return <svg {...common}><path d="m5 12 4 4 10-10" /></svg>;
        case 'enter':
            return <svg {...common}><path d="M20 5v7a3 3 0 0 1-3 3H6M6 15l4-4M6 15l4 4" /></svg>;
        case 'stop':
            return <svg {...common}><rect x="6" y="6" width="12" height="12" rx="1.5" /></svg>;
        case 'play':
            return <svg {...common}><path d="M7 4.5v15l12-7.5z" fill="currentColor" stroke="none" /></svg>;
        case 'send':
            return <svg {...common}><path d="m3 11 18-8-6 18-3.5-7.5zM11.5 13.5 21 3" /></svg>;
        case 'close':
            return <svg {...common}><path d="M6 6l12 12M18 6 6 18" /></svg>;
        case 'close-circle':
            return <svg {...common}><circle cx="12" cy="12" r="9" /><path d="m9 9 6 6M15 9l-6 6" /></svg>;
        case 'key':
            return <svg {...common}><circle cx="8" cy="15" r="4" /><path d="m11 12 8-8M16 7l2 2M14 9l2 2" /></svg>;
        case 'eye':
            return <svg {...common}><path d="M2 12s3.5-6 10-6 10 6 10 6-3.5 6-10 6S2 12 2 12z" /><circle cx="12" cy="12" r="2.5" /></svg>;
        case 'eye-off':
            return <svg {...common}><path d="M3 3l18 18M10.6 6.2A10.7 10.7 0 0 1 12 6c6.5 0 10 6 10 6a17 17 0 0 1-3.2 3.8M6.2 8.1A17 17 0 0 0 2 12s3.5 6 10 6c1.2 0 2.3-.2 3.3-.5" /></svg>;
        case 'terminal':
            return <svg {...common}><rect x="3" y="4.5" width="18" height="15" rx="2.2" /><path d="m7 9 3 3-3 3M12.5 15H17" /></svg>;
        case 'back':
            return <svg {...common}><path d="M19 12H5M12 19l-7-7 7-7" /></svg>;
        case 'folder':
            return <svg {...common}><path d="M3.5 7V19h17V8.2H12l-1.8-2H4.2z" /></svg>;
        case 'file':
            return <svg {...common}><path d="M6 3h8l4 4v14H6zM14 3v4h4" /></svg>;
        case 'external':
            return <svg {...common}><path d="M14 4h6v6M20 4l-9 9M19 14v5a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5" /></svg>;
        // Two links of the same chain: interlocked means this run is tied to
        // Eluc's life; pulled apart into two disconnected closed links means
        // it lives on its own. No slash: a slash reads as "forbidden".
        case 'link':
            return <svg {...common}><path d="M10.6 13.4a4.6 4.6 0 0 0 6.7.5l1.9-1.9a4.6 4.6 0 0 0-6.5-6.5l-1 1" /><path d="M13.4 10.6a4.6 4.6 0 0 0-6.7-.5l-1.9 1.9a4.6 4.6 0 0 0 6.5 6.5l1-1" /></svg>;
        case 'unlink':
            return <svg {...common}><g transform="rotate(-45 16.53 7.47)"><rect x="12.43" y="4.87" width="8.2" height="5.2" rx="2.6" /></g><g transform="rotate(-45 7.47 16.53)"><rect x="3.37" y="13.93" width="8.2" height="5.2" rx="2.6" /></g></svg>;
    }
}
