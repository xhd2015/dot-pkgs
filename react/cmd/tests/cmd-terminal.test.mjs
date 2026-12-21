import assert from 'node:assert/strict';
import test from 'node:test';

import { fitCmdField } from '../src/cmdField.ts';

test('empty Cmd field ignores iOS two-line scrollHeight', () => {
    const empty = { value: '', scrollHeight: 44, style: { height: '' } };
    fitCmdField(empty);
    assert.equal(empty.style.height, '22px');
    const wrapped = { value: 'wrk --add-all\n--commit', scrollHeight: 66, style: { height: '' } };
    fitCmdField(wrapped);
    assert.equal(wrapped.style.height, '66px');
});

