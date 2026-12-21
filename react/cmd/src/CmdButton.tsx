import type { ButtonHTMLAttributes, MouseEvent } from 'react';
import { CmdIcon, type CmdIconName } from './CmdIcon.tsx';

export function preventTapWaste(event: MouseEvent) {
    event.preventDefault();
}

export type CmdButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
    variant?: 'default' | 'text' | 'primary';
    danger?: boolean;
    loading?: boolean;
    icon?: CmdIconName;
};

/** Native button with the tap rules the Cmd composer needs on iOS. */
export function CmdButton({
    variant = 'text',
    danger = false,
    loading = false,
    icon,
    className = '',
    children,
    disabled,
    onMouseDown,
    ...props
}: CmdButtonProps) {
    const classes = [
        'dotcmd-btn',
        `dotcmd-btn-${variant}`,
        danger ? 'is-danger' : '',
        loading ? 'is-loading' : '',
        className,
    ].filter(Boolean).join(' ');
    return (
        <button
            {...props}
            type={props.type ?? 'button'}
            className={classes}
            disabled={disabled || loading}
            onMouseDown={(event) => {
                preventTapWaste(event);
                onMouseDown?.(event);
            }}
        >
            {loading ? <span className="dotcmd-spinner" aria-hidden="true" /> : icon ? <CmdIcon name={icon} /> : null}
            {children ? <span className="dotcmd-btn-label">{children}</span> : null}
        </button>
    );
}
