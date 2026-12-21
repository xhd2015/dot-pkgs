import assert from 'node:assert/strict';
import test from 'node:test';

import {
    cmdTerminalPath,
    cmdTerminalUrl,
    createHttpCmdClient,
    defaultCmdWsPath,
} from '../src/cmdClient.ts';

function jsonResponse(body, status = 200) {
    return new Response(JSON.stringify(body), {
        status,
        headers: { 'Content-Type': 'application/json' },
    });
}

test('HTTP client uses the canonical Cmd paths and carries the ref', async () => {
    const calls = [];
    const fetch = async (url, init = {}) => {
        calls.push({ url: String(url), init });
        if (String(url).includes('/run?')) {
            return jsonResponse({ runId: 'r1', command: 'ls', status: 'exited', cursor: 0, chunk: '', size: 0 });
        }
        return jsonResponse({ recent: [], history: [], commands: [] });
    };
    const client = createHttpCmdClient({ baseUrl: '/eluc', fetch });
    await client.commands({ internalSessionId: 12, cwd: '/tmp', tab: 'cmd:1' });
    assert.equal(
        calls[0].url,
        '/eluc/api/cmd/commands?sessionId=12&cwd=%2Ftmp&tab=cmd%3A1',
    );

    await client.run({ internalSessionId: 12, runId: 'r1', cursor: 7 });
    assert.equal(
        calls[1].url,
        '/eluc/api/cmd/run?sessionId=12&runId=r1&cursor=7',
    );

    await client.start({ dir: '/tmp/a', command: 'ls', cwd: '/tmp', tab: 'cmd:2' });
    assert.equal(calls[2].url, '/eluc/api/cmd/run');
    assert.deepEqual(JSON.parse(calls[2].init.body), {
        dir: '/tmp/a', command: 'ls', cwd: '/tmp', tab: 'cmd:2',
    });
    assert.equal(calls[2].init.method, 'POST');

    await client.putCwd({ internalSessionId: 12, path: 'sub', cwd: '/tmp' });
    assert.equal(calls[3].url, '/eluc/api/cmd/cwd?sessionId=12');
    assert.deepEqual(JSON.parse(calls[3].init.body), {
        path: 'sub', main: false, cwd: '/tmp',
    });

    await client.stop({ internalSessionId: 12, runId: 'r1' });
    assert.equal(calls[4].url, '/eluc/api/cmd/stop');
    await client.input({ internalSessionId: 12, runId: 'r1', data: 'yes\r' });
    assert.equal(calls[5].url, '/eluc/api/cmd/input');
    await client.clear({ internalSessionId: 12, tab: 'cmd:1' });
    assert.equal(calls[6].url, '/eluc/api/cmd/runs?sessionId=12&tab=cmd%3A1');
    assert.equal(calls[6].init.method, 'DELETE');
});

test('HTTP client turns an error JSON body into the thrown message', async () => {
    const client = createHttpCmdClient({
        fetch: async () => jsonResponse({ error: 'run not found' }, 404),
    });
    await assert.rejects(
        () => client.run({ internalSessionId: 1, runId: 'r1', cursor: 0 }),
        /run not found/,
    );
});

test('terminal URL honors the base prefix and encodes the scope', () => {
    assert.equal(
        cmdTerminalPath(defaultCmdWsPath, { dir: '/tmp/my checkout' }, 'run-2'),
        '/ws/cmd/terminal?dir=%2Ftmp%2Fmy+checkout&runId=run-2',
    );
    const previousWindow = globalThis.window;
    globalThis.window = { location: { protocol: 'https:', host: 'example.test' } };
    try {
        assert.equal(
            cmdTerminalUrl('/eluc', defaultCmdWsPath, { internalSessionId: 12 }, 'run-1'),
            'wss://example.test/eluc/ws/cmd/terminal?sessionId=12&runId=run-1',
        );
    } finally {
        if (previousWindow === undefined) delete globalThis.window;
        else globalThis.window = previousWindow;
    }
});
