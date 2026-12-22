import assert from 'node:assert/strict';
import test from 'node:test';

import { cmdAdoptedNote } from '../src/cmdCatalog.ts';
import { cmdLifetimeLabel, nextCmdLifetime, readCmdLifetime, writeCmdLifetime } from '../src/cmdLifetime.ts';

test('a tab gives the next command attached until someone detaches it', () => {
    const store = new Map();
    globalThis.localStorage = {
        getItem: (key) => store.has(key) ? store.get(key) : null,
        setItem: (key, value) => { store.set(key, String(value)); },
    };
    assert.equal(readCmdLifetime('eluc.cmd.lifetime'), 'attached');
    writeCmdLifetime('detached', 'eluc.cmd.lifetime');
    assert.equal(readCmdLifetime('eluc.cmd.lifetime'), 'detached');
    // One tab's choice is its own: another key stays attached.
    assert.equal(readCmdLifetime('eluc.cmd.lifetime:other'), 'attached');
    delete globalThis.localStorage;
});

test('the toggle flips between the two lifetimes and names them', () => {
    assert.equal(nextCmdLifetime('attached'), 'detached');
    assert.equal(nextCmdLifetime('detached'), 'attached');
    assert.equal(cmdLifetimeLabel('attached'), 'attached');
    assert.equal(cmdLifetimeLabel('detached'), 'detached');
});

test('an adopted run names the process it runs as', () => {
    const template = 'started by a previous Eluc · pid {pid}';
    assert.equal(cmdAdoptedNote(template, 48120), 'started by a previous Eluc · pid 48120');
    // A row that somehow carries no pid still reads as a sentence, not a number.
    assert.equal(cmdAdoptedNote(template, undefined), 'started by a previous Eluc · pid ');
});
