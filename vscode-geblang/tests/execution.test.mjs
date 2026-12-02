import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { transform } from 'esbuild';

const source = readFileSync(new URL('../src/execution.ts', import.meta.url), 'utf8');
const { code } = await transform(source, { loader: 'ts', format: 'esm', target: 'node18' });
const { buildInvocation, resolveExecutablePath, serverHostError, toWslPath, usesWsl } = await import(
    `data:text/javascript;base64,${Buffer.from(code).toString('base64')}`
);

test('native builds supply required arguments and selected working directory', () => {
    const invocation = buildInvocation('/opt/Geblang Tools/geblang', '/work/My App', ' app.main ', ' build/My App ', false);

    assert.deepEqual(invocation, {
        command: '/opt/Geblang Tools/geblang',
        args: ['build', '--entry', 'app.main', '--out', 'build/My App'],
        cwd: '/work/My App',
    });
});

test('native Windows builds preserve Windows paths as process arguments', () => {
    const invocation = buildInvocation('C:\\Geblang Tools\\geblang.exe', 'D:\\My App', 'app.main', 'build\\app.exe', false);

    assert.equal(invocation.command, 'C:\\Geblang Tools\\geblang.exe');
    assert.equal(invocation.cwd, 'D:\\My App');
    assert.equal(invocation.args.at(-1), 'build\\app.exe');
});

test('WSL builds enter the selected Windows workspace and translate absolute output paths', () => {
    const invocation = buildInvocation('/home/me/Geblang Tools/geblang', 'C:\\Work & data\\My App', 'app.main', 'D:\\Build outputs\\My App', true);

    assert.deepEqual(invocation, {
        command: 'wsl.exe',
        args: ['--cd', '/mnt/c/Work & data/My App', '-e', '/home/me/Geblang Tools/geblang', 'build', '--entry', 'app.main', '--out', '/mnt/d/Build outputs/My App'],
    });
});

test('WSL UNC workspaces and executable paths are translated without shell quoting', () => {
    const invocation = buildInvocation('\\\\wsl.localhost\\Ubuntu\\opt\\Geblang Tools\\geblang', '\\\\wsl$\\Ubuntu\\home\\me\\My App', 'app.main', 'build/My App; $HOME', true);

    assert.deepEqual(invocation.args, [
        '--cd', '/home/me/My App', '-e', '/opt/Geblang Tools/geblang',
        'build', '--entry', 'app.main', '--out', 'build/My App; $HOME',
    ]);
    assert.equal(invocation.cwd, undefined);
});

test('Linux paths and relative output names remain unchanged in WSL', () => {
    const invocation = buildInvocation('/usr/local/bin/geblang', '/home/me/project', 'app', 'build/app', true);

    assert.equal(invocation.args[1], '/home/me/project');
    assert.equal(invocation.args.at(-1), 'build/app');
});

test('missing entry modules or output paths are rejected', () => {
    for (const [entry, output] of [['', 'app'], ['  ', 'app'], ['app', ''], ['app', '  ']]) {
        assert.throws(() => buildInvocation('geblang', '/work', entry, output, false), /required/);
    }
});

test('shared path helpers preserve native executable names and translate WSL locations', () => {
    assert.equal(resolveExecutablePath('geblang'), 'geblang');
    assert.equal(resolveExecutablePath('C:\\bin\\geblang.exe'), 'C:\\bin\\geblang.exe');
    assert.equal(resolveExecutablePath('\\\\wsl.localhost\\Ubuntu\\usr\\local\\bin\\geblang'), '/usr/local/bin/geblang');
    assert.equal(toWslPath('C:\\'), '/mnt/c');
    assert.equal(toWslPath('C:/Users/me/project'), '/mnt/c/Users/me/project');
    assert.equal(toWslPath('/home/me/project'), '/home/me/project');
});


test('WSL auto mode follows the extension host and normalizes UNC executable paths', () => {
    assert.equal(usesWsl('/usr/local/bin/geblang', 'auto', 'win32'), true);
    assert.equal(usesWsl('\\\\wsl.localhost\\Ubuntu\\usr\\local\\bin\\geblang', 'auto', 'win32'), true);
    assert.equal(usesWsl('C:\\bin\\geblang.exe', 'auto', 'win32'), false);
    assert.equal(usesWsl('/usr/local/bin/geblang', 'auto', 'linux'), false);
    assert.equal(usesWsl('/usr/local/bin/geblang', 'auto', 'darwin'), false);
    assert.equal(usesWsl('/usr/local/bin/geblang', 'native', 'win32'), false);
    assert.equal(usesWsl('geblang', 'wsl', 'win32'), true);
});

test('relative Windows output separators become Linux separators for WSL builds', () => {
    const invocation = buildInvocation('/usr/local/bin/geblang', 'C:\\My App', 'app.main', 'build\\My App', true);

    assert.equal(invocation.args.at(-1), 'build/My App');
});

test('server host validation rejects empty and wildcard bind addresses', () => {
    for (const host of ['', '  ', '0.0.0.0', '::', '[::]', '0:0:0:0:0:0:0:0', '::0', '::ffff:0.0.0.0', '::%eth0']) {
        assert.match(serverHostError(host) ?? '', /concrete interface address/, host);
    }
    for (const host of ['127.0.0.1', '::1', '[::1]', 'localhost', '172.20.0.5', 'fe80::1%eth0', '::ffff:127.0.0.1']) {
        assert.equal(serverHostError(host), undefined, host);
    }
});
