import assert from 'node:assert/strict';
import test from 'node:test';

import { cmdTtyAttachable, cmdTtyFieldType, cmdTtyInterrupt, cmdTtyLine, cmdTtyPasswordDefault } from '../src/cmdTtyInput.ts';

test('a tty line is sent with a carriage return', () => {
    assert.equal(cmdTtyLine('hunter2'), 'hunter2\r');
    // An empty line is still an Enter press: prompts waiting for a key need it.
    assert.equal(cmdTtyLine(''), '\r');
});

test('^C is the terminal interrupt character', () => {
    assert.equal(cmdTtyInterrupt, '\x03');
});

test('the input control needs a live terminal the server advertises', () => {
    assert.equal(cmdTtyAttachable('20261220-220000-000000000-abcd', true, true), true);
    assert.equal(cmdTtyAttachable('20261220-220000-000000000-abcd', undefined, true), false);
    assert.equal(cmdTtyAttachable('20261220-220000-000000000-abcd', true, false), false);
    assert.equal(cmdTtyAttachable('', true, true), false);
});

test('password mode masks the field without changing what is sent', () => {
    assert.equal(cmdTtyFieldType(false), 'text');
    assert.equal(cmdTtyFieldType(true), 'password');
    // The line itself is still the typed text plus CR: the mask is display-only.
    assert.equal(cmdTtyLine('hunter2'), 'hunter2\r');
});

test('the input bar opens masked', () => {
    // A tty line answers a login or sudo prompt: the default is the masked field.
    assert.equal(cmdTtyPasswordDefault, true);
    assert.equal(cmdTtyFieldType(cmdTtyPasswordDefault), 'password');
});
