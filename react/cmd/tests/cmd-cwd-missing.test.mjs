import assert from 'node:assert/strict';
import test from 'node:test';

import { cmdCwdMissing } from '../src/cmdCatalog.ts';

// The Cmd tab's chip shows the directory every request uses. When that
// directory has gone the API stops substituting another one for it: the chip
// shows the missing path and the composer refuses to run there until the reader
// picks a directory that exists.
test('a cwd view reports a missing directory only when it names one that is gone', () => {
    assert.equal(cmdCwdMissing({ cwd: '/Users/x/eluc-recover', available: false }), true);
    assert.equal(cmdCwdMissing({ cwd: '/Users/x/.wrk/worktrees/w', available: true }), false);
    // A server that predates the flag says nothing about availability.
    assert.equal(cmdCwdMissing({ cwd: '/Users/x/w' }), false);
    // No directory to be missing.
    assert.equal(cmdCwdMissing({ cwd: '', available: false }), false);
    assert.equal(cmdCwdMissing(null), false);
    assert.equal(cmdCwdMissing(undefined), false);
});
