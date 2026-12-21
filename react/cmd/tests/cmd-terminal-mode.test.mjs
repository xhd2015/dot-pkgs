import assert from 'node:assert/strict';
import test from 'node:test';

import { cmdTerminalPath, defaultCmdWsPath } from '../src/cmdClient.ts';

test('the terminal socket path carries the Cmd scope and the run id', () => {
    assert.equal(
        cmdTerminalPath(defaultCmdWsPath, { internalSessionId: 12 }, '20261221-140000-000000000-abcd'),
        '/ws/cmd/terminal?sessionId=12&runId=20261221-140000-000000000-abcd',
    );
    // A directory-keyed Cmd tab (/terminal page) names its checkout instead.
    assert.equal(
        cmdTerminalPath(defaultCmdWsPath, { dir: '/tmp/my checkout' }, 'run-2'),
        '/ws/cmd/terminal?dir=%2Ftmp%2Fmy+checkout&runId=run-2',
    );
});
