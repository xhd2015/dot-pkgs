import assert from 'node:assert/strict';
import test from 'node:test';

import { readCmdLogWrap, writeCmdLogWrap } from '../src/cmdLogWrap.ts';

test('Cmd log wrap defaults on and persists 0/1', () => {
    const backing = new Map();
    globalThis.localStorage = {
        getItem: (key) => (backing.has(key) ? backing.get(key) : null),
        setItem: (key, value) => backing.set(key, String(value)),
        removeItem: (key) => backing.delete(key),
    };
    try {
        assert.equal(readCmdLogWrap(), true);
        writeCmdLogWrap(false);
        assert.equal(backing.get('dotcmd.logWrap'), '0');
        assert.equal(readCmdLogWrap(), false);
        writeCmdLogWrap(true);
        assert.equal(readCmdLogWrap(), true);
    } finally {
        delete globalThis.localStorage;
    }
});

