import { useEffect, useState } from 'react';
import { CmdButton } from './CmdButton.tsx';

const copyFlashMs = 1200;

export function CmdCopyButton({ text, ariaLabel, disabled }: {
    text: string;
    ariaLabel: string;
    disabled?: boolean;
}) {
    const [copiedAt, setCopiedAt] = useState<number | null>(null);
    const flashing = copiedAt != null && Date.now() - copiedAt < copyFlashMs;
    useEffect(() => {
        if (copiedAt == null) return;
        const timer = window.setTimeout(() => setCopiedAt(null), copyFlashMs);
        return () => window.clearTimeout(timer);
    }, [copiedAt]);
    return (
        <CmdButton
            variant="text"
            className="dotcmd-icon-btn"
            icon={flashing ? 'check' : 'copy'}
            aria-label={flashing ? 'Copied' : ariaLabel}
            disabled={disabled || !text}
            onClick={() => {
                void navigator.clipboard.writeText(text).then(() => setCopiedAt(Date.now()));
            }}
        />
    );
}
