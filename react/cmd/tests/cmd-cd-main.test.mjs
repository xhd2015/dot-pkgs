import assert from 'node:assert/strict';
import test from 'node:test';

import { cmdCdMainIntent, cmdCdRunPath } from '../src/cmdCatalog.ts';

// Server sources live one level above the React app.

test('cd --main is an intent, not a path', () => {
    assert.equal(cmdCdMainIntent('cd --main'), true);
    assert.equal(cmdCdMainIntent('  cd   --main  '), true);
    // A path that merely starts with a dash is still a path.
    assert.equal(cmdCdMainIntent('cd --main/x'), false);
    assert.equal(cmdCdMainIntent('cd --main extra'), false);
    assert.equal(cmdCdMainIntent('cd ~/x'), false);
    assert.equal(cmdCdMainIntent('ls'), false);
    // The plain path parser still sees the literal argument, which is how the
    // flag stays recognisable without a second grammar.
    assert.equal(cmdCdRunPath('cd --main'), '--main');
});

