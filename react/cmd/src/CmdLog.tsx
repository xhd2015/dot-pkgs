import { useEffect, useRef, useState } from 'react';
import { logAnsiSpans, stripLogAnsi } from './logAnsi.ts';
import type { CmdText } from './cmdText.ts';
import './CmdLog.css';

/** One run's output: ANSI spans, capped height, tail-follow while live. */
export function CmdLog({ log, live, error, wrap = true, text }: {
    log?: string;
    live: boolean;
    error?: string | null;
    wrap?: boolean;
    text: Pick<CmdText, 'logOutputLabel' | 'logStreamingLabel'>;
}) {
    const [atTail, setAtTail] = useState(true);
    const boxRef = useRef<HTMLDivElement | null>(null);
    const textRef = useRef<HTMLTextAreaElement | null>(null);
    const followRef = useRef(true);
    const textValue = stripLogAnsi(log ?? '');
    const spans = logAnsiSpans(log ?? '');
    const hasText = textValue.trim() !== '';

    useEffect(() => {
        const field = textRef.current;
        if (!field) return;
        field.style.height = 'auto';
        field.style.height = `${field.scrollHeight}px`;
    }, [textValue, wrap, hasText, live]);

    useEffect(() => {
        const box = boxRef.current;
        if (!box || !live || !followRef.current) return;
        box.scrollTop = box.scrollHeight;
    }, [textValue, live]);

    if (!hasText && !live && !error) {
        return null;
    }
    return (
        <div>
            {hasText || live ? (
                <div
                    ref={boxRef}
                    className="dotcmd-log-box"
                    onScroll={() => {
                        const box = boxRef.current;
                        if (!box) return;
                        const next = box.scrollHeight - box.scrollTop - box.clientHeight < 24;
                        followRef.current = next;
                        setAtTail(next);
                    }}
                >
                    {hasText ? (
                        <>
                            <pre className={`dotcmd-log-text${wrap ? '' : ' is-nowrap'}`} aria-label={text.logOutputLabel}>
                                {spans.map((span, i) => (
                                    <span key={i} className={span.cls || undefined}>{span.text}</span>
                                ))}
                            </pre>
                            <textarea
                                ref={textRef}
                                className={`dotcmd-log-text is-touch${wrap ? '' : ' is-nowrap'}`}
                                readOnly
                                inputMode="none"
                                value={textValue}
                                wrap={wrap ? 'soft' : 'off'}
                                spellCheck={false}
                                autoCorrect="off"
                                autoCapitalize="off"
                                rows={1}
                                aria-label={text.logOutputLabel}
                            />
                        </>
                    ) : null}
                    {live ? (
                        <div className="dotcmd-log-live">
                            <span className="dotcmd-spinner" aria-hidden="true" />
                            {text.logStreamingLabel}
                        </div>
                    ) : null}
                </div>
            ) : null}
            {live && !atTail ? (
                <button
                    type="button"
                    className="dotcmd-log-tail"
                    onClick={() => {
                        const box = boxRef.current;
                        if (box) box.scrollTop = box.scrollHeight;
                        followRef.current = true;
                        setAtTail(true);
                    }}
                >
                    {text.logStreamingLabel}
                </button>
            ) : null}
            {error ? <div className="dotcmd-log-error">{error}</div> : null}
        </div>
    );
}
