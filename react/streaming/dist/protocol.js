function base64UrlEncode(text) {
    const nodeBuffer = globalThis.Buffer;
    if (nodeBuffer) {
        return nodeBuffer.from(text, 'utf8').toString('base64url');
    }
    const bytes = new TextEncoder().encode(text);
    let binary = '';
    for (const byte of bytes)
        binary += String.fromCharCode(byte);
    return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}
function base64UrlDecode(text) {
    const nodeBuffer = globalThis.Buffer;
    if (nodeBuffer) {
        return nodeBuffer.from(text, 'base64url').toString('utf8');
    }
    const padded = text.replace(/-/g, '+').replace(/_/g, '/') + '==='.slice((text.length + 3) % 4);
    const binary = atob(padded);
    const bytes = Uint8Array.from(binary, (char) => char.charCodeAt(0));
    return new TextDecoder().decode(bytes);
}
export function encodeCursors(cursors) {
    if (!cursors || Object.keys(cursors).length === 0)
        return '';
    return base64UrlEncode(JSON.stringify(cursors));
}
export function decodeCursors(raw) {
    const value = raw.trim();
    if (!value)
        return null;
    const parsed = JSON.parse(base64UrlDecode(value));
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
        throw new Error('invalid cursors');
    }
    return parsed;
}
export function parseFrame(raw) {
    let parsed;
    try {
        parsed = JSON.parse(raw);
    }
    catch {
        throw new Error('invalid frame json');
    }
    if (!parsed || typeof parsed !== 'object')
        throw new Error('invalid frame');
    const frame = parsed;
    if (frame.kind !== 'snapshot' && frame.kind !== 'patch' && frame.kind !== 'sync') {
        throw new Error('invalid frame kind');
    }
    if (typeof frame.rev !== 'number' || !Number.isInteger(frame.rev) || frame.rev < 0) {
        throw new Error('invalid frame rev');
    }
    if ((frame.v ?? 1) !== 1)
        throw new Error('unsupported frame version');
    return frame;
}
function appendQuery(baseUrl, params) {
    const hashAt = baseUrl.indexOf('#');
    const head = hashAt >= 0 ? baseUrl.slice(0, hashAt) : baseUrl;
    const hash = hashAt >= 0 ? baseUrl.slice(hashAt) : '';
    const parts = [];
    for (const [key, value] of params) {
        if (!value)
            continue;
        parts.push(`${encodeURIComponent(key)}=${encodeURIComponent(value).replace(/%2C/g, ',')}`);
    }
    if (!parts.length)
        return baseUrl;
    return `${head}${head.includes('?') ? '&' : '?'}${parts.join('&')}${hash}`;
}
export function appendEventsQuery(baseUrl, options) {
    const params = [];
    if (options.channels.length)
        params.push(['channels', options.channels.join(',')]);
    const cursorText = encodeCursors(options.cursors ?? {});
    if (cursorText)
        params.push(['cursors', cursorText]);
    if (options.extraQuery) {
        for (const [key, value] of Object.entries(options.extraQuery)) {
            if (value !== '')
                params.push([key, value]);
        }
    }
    return appendQuery(baseUrl, params);
}
