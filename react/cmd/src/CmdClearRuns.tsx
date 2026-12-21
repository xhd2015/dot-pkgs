import { useState } from 'react';
import { CmdButton } from './CmdButton.tsx';
import type { CmdText } from './cmdText.ts';

/** Stream-header control: delete every run card in this Cmd tab. */
export function CmdClearRuns({ disabled, loading, onClear, text }: {
    disabled: boolean;
    loading: boolean;
    onClear: () => void;
    text: Pick<CmdText, 'cmdClearConfirm' | 'cmdClearOk' | 'cmdClearRuns'>;
}) {
    const [confirming, setConfirming] = useState(false);
    if (confirming) {
        return (
            <span className="dotcmd-clear-confirm">
                <span>{text.cmdClearConfirm}</span>
                <CmdButton
                    variant="primary"
                    danger
                    icon="delete"
                    disabled={disabled}
                    loading={loading}
                    onClick={() => {
                        setConfirming(false);
                        onClear();
                    }}
                >
                    {text.cmdClearOk}
                </CmdButton>
                <CmdButton icon="close" aria-label="Cancel" onClick={() => setConfirming(false)} />
            </span>
        );
    }
    return (
        <CmdButton
            variant="text"
            danger
            icon="delete"
            disabled={disabled}
            loading={loading}
            aria-label={text.cmdClearRuns}
            onClick={() => setConfirming(true)}
        />
    );
}
