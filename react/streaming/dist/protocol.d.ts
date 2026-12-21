export type FrameKind = 'snapshot' | 'patch' | 'sync';
export type Cursor = {
    streamId: string;
    rev: number;
};
export type Frame = {
    v?: number;
    kind: FrameKind;
    channel?: string;
    streamId?: string;
    rev: number;
    base?: number;
    reason?: string;
    doc?: unknown;
    patch?: unknown;
};
export declare function encodeCursors(cursors: Record<string, Cursor>): string;
export declare function decodeCursors(raw: string): Record<string, Cursor> | null;
export declare function parseFrame(raw: string): Frame;
export declare function appendEventsQuery(baseUrl: string, options: {
    channels: string[];
    cursors?: Record<string, Cursor>;
    extraQuery?: Record<string, string>;
}): string;
