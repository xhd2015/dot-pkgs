import assert from 'node:assert/strict';
import test from 'node:test';
import { cmdIsViewQuery, cmdViewAbsPath, cmdViewTarget } from '../src/cmdView.ts';

test('view takes one plain path and reports where the verb starts', () => {
    assert.deepEqual(cmdViewTarget('view src/main.go'), { lead: '', arg: 'src/main.go' });
    assert.deepEqual(cmdViewTarget('   view\tsrc/main.go'), { lead: '   ', arg: 'src/main.go' });
    assert.deepEqual(cmdViewTarget('view  src/main.go  '), { lead: '', arg: 'src/main.go' });
    assert.deepEqual(cmdViewTarget('view .gitignore'), { lead: '', arg: '.gitignore' });
    assert.deepEqual(cmdViewTarget('view ./a/../b.txt'), { lead: '', arg: './a/../b.txt' });
});

test('a bare view is still ours, with an empty path', () => {
    assert.deepEqual(cmdViewTarget('view'), { lead: '', arg: '' });
    assert.deepEqual(cmdViewTarget('  view   '), { lead: '  ', arg: '' });
    assert.deepEqual(cmdViewTarget('view\t'), { lead: '', arg: '' });
});

test('shell syntax falls through to the shell', () => {
    for (const query of [
        '\\view a.go',
        'view "a b.go"',
        "view 'a.go'",
        'view *.go',
        'view a.go b.go',
        'view a.go > out.txt',
        'view a.go; ls',
        'view a.go && ls',
        'view a.go | head',
        'view $(pwd)',
        'view `pwd`',
        'view ${HOME}/a.go',
        'view [ab].go',
        'view ~/a.go',
        'view $HOME/a.go',
        'viewx a.go',
        'rev view',
        'echo view',
        'ls view',
        'VIEW a.go',
        'vim a.go',
        'view\nview a.go',
        'view a b',
        '',
        '   ',
    ]) {
        assert.equal(cmdViewTarget(query), null, JSON.stringify(query));
    }
});

test('cmdIsViewQuery agrees with the parser', () => {
    assert.equal(cmdIsViewQuery('view a.go'), true);
    assert.equal(cmdIsViewQuery('view'), true);
    assert.equal(cmdIsViewQuery('view *.go'), false);
    assert.equal(cmdIsViewQuery('\\view a.go'), false);
    assert.equal(cmdIsViewQuery('git log'), false);
});

test('view resolves the typed path against the tab cwd', () => {
    const cwd = '/Users/xhd/a';
    assert.equal(cmdViewAbsPath(cwd, 'src/main.go'), '/Users/xhd/a/src/main.go');
    assert.equal(cmdViewAbsPath(cwd, './src/main.go'), '/Users/xhd/a/src/main.go');
    assert.equal(cmdViewAbsPath(cwd, '../b.go'), '/Users/xhd/b.go');
    assert.equal(cmdViewAbsPath(cwd, '../../c.go'), '/Users/c.go');
    assert.equal(cmdViewAbsPath(cwd, '/etc/hosts'), '/etc/hosts');
    assert.equal(cmdViewAbsPath(cwd, '  /etc/hosts  '), '/etc/hosts');
    assert.equal(cmdViewAbsPath(cwd + '/', 'a.go'), '/Users/xhd/a/a.go');
    assert.equal(cmdViewAbsPath(cwd, ''), cwd);
    assert.equal(cmdViewAbsPath('', 'a.go'), 'a.go');
});

