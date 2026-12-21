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

function base64UrlEncode(text: string): string {
    const nodeBuffer = (globalThis as { Buffer?: { from: (input: string, encoding: string) => { toString: (encoding: string) => string } } }).Buffer;
    if (nodeBuffer) {
        return nodeBuffer.from(text, 'utf8').toString('base64url');
    }
    const bytes = new TextEncoder().encode(text);
    let binary = '';
    for (const byte of bytes) binary += String.fromCharCode(byte);
    return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

function base64UrlDecode(text: string): string {
    const nodeBuffer = (globalThis as { Buffer?: { from: (input: string, encoding: string) => { toString: (encoding: string) => string } } }).Buffer;
    if (nodeBuffer) {
        return nodeBuffer.from(text, 'base64url').toString('utf8');
    }
    const padded = text.replace(/-/g, '+').replace(/_/g, '/') + '==='.slice((text.length + 3) % 4);
    const binary = atob(padded);
    const bytes = Uint8Array.from(binary, (char) => char.charCodeAt(0));
    return new TextDecoder().decode(bytes);
}

export function encodeCursors(cursors: Record<string, Cursor>): string {
    if (!cursors || Object.keys(cursors).length === 0) return '';
    return base64UrlEncode(JSON.stringify(cursors));
}

export function decodeCursors(raw: string): Record<string, Cursor> | null {
    const value = raw.trim();
    if (!value) return null;
    const parsed = JSON.parse(base64UrlDecode(value)) as unknown;
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
        throw new Error('invalid cursors');
    }
    return parsed as Record<string, Cursor>;
}

export function parseFrame(raw: string): Frame {
    let parsed: unknown;
    try {
        parsed = JSON.parse(raw);
    } catch {
        throw new Error('invalid frame json');
    }
    if (!parsed || typeof parsed !== 'object') throw new Error('invalid frame');
    const frame = parsed as Partial<Frame>;
    if (frame.kind !== 'snapshot' && frame.kind !== 'patch' && frame.kind !== 'sync') {
        throw new Error('invalid frame kind');
    }
    if (typeof frame.rev !== 'number' || !Number.isInteger(frame.rev) || frame.rev < 0) {
        throw new Error('invalid frame rev');
    }
    if ((frame.v ?? 1) !== 1) throw new Error('unsupported frame version');
    return frame as Frame;
}

function appendQuery(baseUrl: string, params: Array<[string, string]>): string {
    const hashAt = baseUrl.indexOf('#');
    const head = hashAt >= 0 ? baseUrl.slice(0, hashAt) : baseUrl;
    const hash = hashAt >= 0 ? baseUrl.slice(hashAt) : '';
    const parts: string[] = [];
    for (const [key, value] of params) {
        if (!value) continue;
        parts.push(`${encodeURIComponent(key)}=${encodeURIComponent(value).replace(/%2C/g, ',')}`);
    }
    if (!parts.length) return baseUrl;
    return `${head}${head.includes('?') ? '&' : '?'}${parts.join('&')}${hash}`;
}

export function appendEventsQuery(
    baseUrl: string,
    options: {
        channels: string[];
        cursors?: Record<string, Cursor>;
        extraQuery?: Record<string, string>;
    },
): string {
    const params: Array<[string, string]> = [];
    if (options.channels.length) params.push(['channels', options.channels.join(',')]);
    const cursorText = encodeCursors(options.cursors ?? {});
    if (cursorText) params.push(['cursors', cursorText]);
    if (options.extraQuery) {
        for (const [key, value] of Object.entries(options.extraQuery)) {
            if (value !== '') params.push([key, value]);
        }
    }
    return appendQuery(baseUrl, params);
}
