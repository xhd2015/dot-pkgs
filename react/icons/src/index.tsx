import type { ReactNode } from 'react';
import { BraveIcon, ChromeIcon, FirefoxIcon, OperaIcon, SafariIcon } from './browsers';
import { ClaudeCodeIcon, CodexIcon, CommandCodeIcon, DshIcon, EdgeIcon, GrokIcon } from './marks';

export { BraveIcon, ChromeIcon, ClaudeCodeIcon, CodexIcon, CommandCodeIcon, DshIcon, EdgeIcon, FirefoxIcon, GrokIcon, OperaIcon, SafariIcon };

export function RunnerIcon({ id, size = 16 }: { id: string; size?: number }): ReactNode {
    const kind = (id ?? '').split('@')[0].toLowerCase();
    switch (kind) {
        case 'dsh':
            return <DshIcon size={size} />;
        case 'grok':
            return <GrokIcon size={size} />;
        case 'codex':
            return <CodexIcon size={size} />;
        case 'commandcode':
            return <CommandCodeIcon size={size} />;
        case 'claude-code':
        case 'claude':
            return <ClaudeCodeIcon size={size} />;
        default:
            return null;
    }
}

export function BrowserIcon({ id, size = 16 }: { id: string; size?: number }): ReactNode {
    switch (id) {
        case 'brave':
            return <BraveIcon size={size} />;
        case 'chrome':
            return <ChromeIcon size={size} />;
        case 'firefox':
            return <FirefoxIcon size={size} />;
        case 'edge':
            return <EdgeIcon size={size} />;
        case 'safari':
            return <SafariIcon size={size} />;
        case 'opera':
            return <OperaIcon size={size} />;
        default:
            return null;
    }
}

export function UsageKindIcon({ kind, size = 16 }: { kind?: string; size?: number }): ReactNode {
    return <RunnerIcon id={(kind ?? '').toLowerCase()} size={size} />;
}
