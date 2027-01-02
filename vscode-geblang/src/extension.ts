import * as vscode from 'vscode';
import * as path from 'path';
import * as net from 'net';
import * as cp from 'child_process';
import {
    LanguageClient,
    LanguageClientOptions,
    ServerOptions,
    StreamInfo,
    TransportKind,
} from 'vscode-languageclient/node';
import { activateGebweb } from './gebweb';
import { buildInvocation, resolveExecutablePath, serverHostError, toWslPath, usesWsl } from './execution';

let client: LanguageClient | undefined;
let lspProcess: cp.ChildProcess | undefined;
let lspOutput: vscode.OutputChannel | undefined;
let lspStatus: vscode.StatusBarItem | undefined;

function getLspOutput(): vscode.OutputChannel {
    if (!lspOutput) {
        lspOutput = vscode.window.createOutputChannel('Geblang Language Server');
    }
    return lspOutput;
}

function geblangExecutablePath(): string {
    const raw = vscode.workspace.getConfiguration('geblang').get<string>('executablePath', 'geblang');
    return resolveExecutablePath(raw);
}

function executionMode(): string {
    return vscode.workspace.getConfiguration('geblang').get<string>('executionMode', 'auto');
}

// LSP runs inside WSL: strip the wsl authority+distro URI prefix outbound, restore it inbound so returned locations open on the Windows host.
let wslUriPrefix: { authority: string; distro: string } | undefined;

function code2ProtocolUri(uri: vscode.Uri): string {
    if (/^wsl(\$|\.localhost)$/i.test(uri.authority)) {
        const match = /^\/([^/]+)(\/.*)$/.exec(uri.path);
        if (match) {
            wslUriPrefix = { authority: uri.authority, distro: match[1] };
            return uri.with({ authority: '', path: match[2] }).toString();
        }
    }
    return uri.toString();
}

function protocol2CodeUri(value: string): vscode.Uri {
    const uri = vscode.Uri.parse(value);
    if (wslUriPrefix && uri.scheme === 'file' && !uri.authority) {
        return uri.with({ authority: wslUriPrefix.authority, path: `/${wslUriPrefix.distro}${uri.path}` });
    }
    return uri;
}

function shouldUseWsl(exe: string): boolean {
    return usesWsl(exe, executionMode(), process.platform);
}

function spawnArgs(subcommand: string, overrideExecutable?: string): { command: string; args: string[] } {
    const exe = resolveExecutablePath(overrideExecutable || geblangExecutablePath());
    if (shouldUseWsl(exe)) {
        return { command: 'wsl.exe', args: ['-e', exe, subcommand] };
    }
    return { command: exe, args: [subcommand] };
}

function spawnTcpServer(command: string, args: string[]): Promise<{ host: string; port: number; childProcess: cp.ChildProcess }> {
    return new Promise((resolve, reject) => {
        const serverHost = vscode.workspace.getConfiguration('geblang').get<string>('serverHost', '127.0.0.1');
        const hostError = serverHostError(serverHost);
        if (hostError) {
            reject(new Error(hostError));
            return;
        }
        const childProcess = cp.spawn(command, [...args, '--tcp', '--host', serverHost], { stdio: ['ignore', 'pipe', 'pipe'] });
        let buf = '';
        childProcess.stdout!.on('data', (chunk: Buffer) => {
            buf += chunk.toString();
            const nl = buf.indexOf('\n');
            if (nl !== -1) {
                const addr = buf.slice(0, nl).trim();
                const lastColon = addr.lastIndexOf(':');
                if (lastColon !== -1) {
                    const host = addr.slice(0, lastColon).replace(/^\[(.*)\]$/, '$1');
                    const port = parseInt(addr.slice(lastColon + 1), 10);
                    if (!isNaN(port)) {
                        resolve({ host, port, childProcess });
                        return;
                    }
                }
                reject(new Error(`invalid address from server: ${addr}`));
            }
        });
        childProcess.on('error', reject);
        childProcess.on('exit', (code) => {
            if (code !== 0) {
                reject(new Error(`server exited with code ${code}`));
            }
        });
    });
}

async function startClient(): Promise<LanguageClient> {
    const exe = resolveExecutablePath(geblangExecutablePath());
    const { command, args } = spawnArgs('lsp');

    let serverOptions: ServerOptions;
    if (shouldUseWsl(exe)) {
        const { host, port, childProcess } = await spawnTcpServer(command, args);
        lspProcess?.kill();
        lspProcess = childProcess;
        serverOptions = (): Promise<StreamInfo> => new Promise((resolve, reject) => {
            const socket = net.createConnection({ port, host });
            socket.on('connect', () => resolve({ reader: socket, writer: socket }));
            socket.on('error', reject);
        });
    } else {
        serverOptions = {
            run:   { command, args, transport: TransportKind.stdio },
            debug: { command, args, transport: TransportKind.stdio },
        };
    }

    const outputChannel = getLspOutput();
    const clientOptions: LanguageClientOptions = {
        documentSelector: [{ scheme: 'file', language: 'geblang' }],
        synchronize: {
            fileEvents: vscode.workspace.createFileSystemWatcher('**/*.gb'),
        },
        uriConverters: {
            code2Protocol: code2ProtocolUri,
            protocol2Code: protocol2CodeUri,
        },
        outputChannel,
        traceOutputChannel: outputChannel,
    };
    const c = new LanguageClient('geblang', 'Geblang Language Server', serverOptions, clientOptions);
    c.start();
    setLspStatus('running');
    return c;
}

function ensureLspStatus(): vscode.StatusBarItem {
    if (!lspStatus) {
        lspStatus = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Right, 99);
        lspStatus.command = 'geblang.showLspOutput';
        lspStatus.tooltip = 'Geblang Language Server (click to show log)';
        lspStatus.show();
    }
    return lspStatus;
}

function setLspStatus(state: 'starting' | 'running' | 'error' | 'stopped'): void {
    const status = ensureLspStatus();
    switch (state) {
        case 'starting':
            status.text = '$(loading~spin) Geblang LSP';
            return;
        case 'running':
            status.text = '$(check) Geblang LSP';
            return;
        case 'error':
            status.text = '$(error) Geblang LSP';
            return;
        case 'stopped':
            status.text = '$(circle-slash) Geblang LSP';
            return;
    }
}

export function activate(context: vscode.ExtensionContext): void {
    // ---- Status bar (always shown, independent of LSP) ----
    const statusBar = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Right, 100);
    statusBar.command = 'geblang.selectExecutablePath';
    statusBar.tooltip = 'Select geblang executable';
    function updateStatusBar(): void {
        const exe = geblangExecutablePath();
        statusBar.text = `$(tools) geblang: ${path.basename(exe)}`;
        statusBar.show();
    }
    updateStatusBar();
    context.subscriptions.push(statusBar);

    // ---- Browse command ----
    const browseCmd = vscode.commands.registerCommand('geblang.selectExecutablePath', async () => {
        const uris = await vscode.window.showOpenDialog({
            canSelectFiles: true,
            canSelectFolders: false,
            canSelectMany: false,
            openLabel: 'Select geblang executable',
        });
        if (!uris || uris.length === 0) {
            return;
        }
        const picked = resolveExecutablePath(uris[0].fsPath);
        await vscode.workspace.getConfiguration('geblang').update(
            'executablePath', picked, vscode.ConfigurationTarget.Global
        );
    });
    context.subscriptions.push(browseCmd);

    // ---- Quick commands: Run, REPL, Doctor, Build, Clean, Restart LSP ----
    context.subscriptions.push(
        vscode.commands.registerCommand('geblang.runFile', () => runCurrentFile()),
        vscode.commands.registerCommand('geblang.openRepl', () => openRepl()),
        vscode.commands.registerCommand('geblang.runDoctor', () => runInTerminal('doctor', ['doctor'])),
        vscode.commands.registerCommand('geblang.buildProject', () => buildProject()),
        vscode.commands.registerCommand('geblang.cleanCache', () => runInTerminal('cache clean', ['cache', 'clean'])),
        vscode.commands.registerCommand('geblang.restartLanguageServer', async () => {
            // Kill the running LSP subprocess and start a fresh one. Useful
            // after rebuilding the geblang binary - the LSP would otherwise
            // keep running the OLD binary until VS Code itself is reloaded.
            await client?.stop();
            lspProcess?.kill();
            lspProcess = undefined;
            client = undefined;
            launchLsp();
            vscode.window.showInformationMessage('Geblang: language server restarted');
        }),
        vscode.commands.registerCommand('geblang.showLspOutput', () => {
            getLspOutput().show(true);
        }),
    );

    // ---- Document formatter via `geblang fmt` ----
    context.subscriptions.push(
        vscode.languages.registerDocumentFormattingEditProvider({ language: 'geblang' }, {
            provideDocumentFormattingEdits(document: vscode.TextDocument): vscode.ProviderResult<vscode.TextEdit[]> {
                return formatDocument(document);
            },
        })
    );

    // ---- Code lenses: Run / Debug on the top-level main() and @test methods ----
    context.subscriptions.push(
        vscode.languages.registerCodeLensProvider({ language: 'geblang' }, new GeblangCodeLensProvider())
    );

    // ---- Test Controller: discover and run @test methods ----
    const testController = vscode.tests.createTestController('geblang', 'Geblang');
    context.subscriptions.push(testController);
    setupTestController(testController);

    // ---- Debug Adapter (always registered, independent of LSP) ----
    context.subscriptions.push(
        vscode.debug.registerDebugConfigurationProvider('geblang', new GeblangDebugConfigurationProvider())
    );
    context.subscriptions.push(
        vscode.debug.registerDebugAdapterDescriptorFactory('geblang', new GeblangDebugAdapterFactory())
    );

    // ---- LSP client (async, failure shows an error but does not block activation) ----
    context.subscriptions.push({ dispose: () => { client?.stop(); lspProcess?.kill(); } });

    ensureLspStatus();
    function launchLsp(): void {
        setLspStatus('starting');
        startClient().then(c => {
            client = c;
            setLspStatus('running');
        }).catch(err => {
            setLspStatus('error');
            getLspOutput().appendLine(`failed to start LSP: ${err.message}`);
            vscode.window.showErrorMessage(`Geblang: language server failed to start - ${err.message}`);
        });
    }
    launchLsp();

    // ---- Restart LSP and refresh status bar when config changes ----
    context.subscriptions.push(
        vscode.workspace.onDidChangeConfiguration(async e => {
            if (!e.affectsConfiguration('geblang.executablePath') && !e.affectsConfiguration('geblang.executionMode') && !e.affectsConfiguration('geblang.serverHost')) {
                return;
            }
            updateStatusBar();
            await client?.stop();
            lspProcess?.kill();
            lspProcess = undefined;
            client = undefined;
            launchLsp();
        })
    );

    activateGebweb(context, { shouldUseWsl, toWslPath, quote });
}

// ---- Helpers for the new commands ----

function runCurrentFile(): void {
    const editor = vscode.window.activeTextEditor;
    if (!editor || editor.document.languageId !== 'geblang') {
        vscode.window.showErrorMessage('Geblang: open a .gb file to run.');
        return;
    }
    const filePath = editor.document.uri.fsPath;
    const terminal = vscode.window.createTerminal('Geblang: Run');
    const exe = geblangExecutablePath();
    if (shouldUseWsl(exe)) {
        terminal.sendText(`wsl.exe -e ${exe} ${quote(toWslPath(filePath))}`);
    } else {
        terminal.sendText(`${quote(exe)} ${quote(filePath)}`);
    }
    terminal.show();
}

function openRepl(): void {
    const terminal = vscode.window.createTerminal('Geblang: REPL');
    const exe = geblangExecutablePath();
    if (shouldUseWsl(exe)) {
        terminal.sendText(`wsl.exe -e ${exe}`);
    } else {
        terminal.sendText(quote(exe));
    }
    terminal.show();
}

async function buildProject(): Promise<void> {
    const folders = vscode.workspace.workspaceFolders;
    if (!folders || folders.length === 0) {
        vscode.window.showErrorMessage('Geblang: open a workspace folder to build.');
        return;
    }
    const folder = folders.length === 1 ? folders[0] : await vscode.window.showWorkspaceFolderPick({
        placeHolder: 'Select the package folder to build',
    });
    if (!folder) {
        return;
    }
    const entry = await vscode.window.showInputBox({
        title: 'Build Project: entry module',
        prompt: 'Module exporting main(), relative to the selected package (for example, app.main)',
        placeHolder: 'app.main',
        validateInput: value => value.trim() ? undefined : 'Enter an entry module.',
    });
    if (entry === undefined) {
        return;
    }
    const exe = geblangExecutablePath();
    const useWsl = shouldUseWsl(exe);
    const output = await vscode.window.showInputBox({
        title: 'Build Project: output path',
        prompt: 'Executable path, relative to the package folder or absolute in the build environment',
        value: process.platform === 'win32' && !useWsl ? 'build/app.exe' : 'build/app',
        validateInput: value => value.trim() ? undefined : 'Enter an output path.',
    });
    if (output === undefined) {
        return;
    }
    try {
        const invocation = buildInvocation(exe, folder.uri.fsPath, entry, output, useWsl);
        const execution = new vscode.ProcessExecution(invocation.command, invocation.args, { cwd: invocation.cwd });
        const task = new vscode.Task({ type: 'geblang', task: 'build' }, folder, 'Build Project', 'Geblang', execution);
        task.group = vscode.TaskGroup.Build;
        await vscode.tasks.executeTask(task);
    } catch (error) {
        vscode.window.showErrorMessage(`Geblang: build failed to start: ${error instanceof Error ? error.message : String(error)}`);
    }
}

function runInTerminal(label: string, args: string[]): void {
    const terminal = vscode.window.createTerminal(`Geblang: ${label}`);
    const exe = geblangExecutablePath();
    const argString = args.map(quote).join(' ');
    if (shouldUseWsl(exe)) {
        terminal.sendText(`wsl.exe -e ${exe} ${argString}`);
    } else {
        terminal.sendText(`${quote(exe)} ${argString}`);
    }
    terminal.show();
}

function quote(value: string): string {
    if (value.indexOf(' ') === -1) {
        return value;
    }
    return `"${value.replace(/"/g, '\\"')}"`;
}

// formatDocument shells out to `geblang fmt --stdin` and returns the
// diff as a single replace-everything edit.
async function formatDocument(document: vscode.TextDocument): Promise<vscode.TextEdit[]> {
    const exe = geblangExecutablePath();
    const useWsl = shouldUseWsl(exe);
    const clean = vscode.workspace.getConfiguration('geblang').get<boolean>('format.clean', false);
    return new Promise(resolve => {
        const command = useWsl ? 'wsl.exe' : exe;
        const fmtArgs = clean ? ['fmt', '--clean', '--stdin'] : ['fmt', '--stdin'];
        const args = useWsl ? ['-e', exe, ...fmtArgs] : fmtArgs;
        const proc = cp.spawn(command, args);
        let stdout = '';
        let stderr = '';
        proc.stdout.on('data', chunk => { stdout += chunk.toString(); });
        proc.stderr.on('data', chunk => { stderr += chunk.toString(); });
        proc.on('error', () => resolve([]));
        proc.on('close', code => {
            if (code !== 0 || stdout.length === 0) {
                if (stderr) {
                    vscode.window.showErrorMessage(`geblang fmt: ${stderr.trim()}`);
                }
                resolve([]);
                return;
            }
            const fullRange = new vscode.Range(
                document.positionAt(0),
                document.positionAt(document.getText().length),
            );
            resolve([vscode.TextEdit.replace(fullRange, stdout)]);
        });
        proc.stdin.end(document.getText());
    });
}

// ---- Code lens provider ----

const classDeclaration = /^(?:export\s+)?class\s+(\w+)\s+extends\s+([\w.]+)/;

// testClassNames approximates the runner's discovery: a class extending test.Test, a same-file descendant of one, or any class declaring @test methods.
function testClassNames(lines: string[]): Set<string> {
    const parents = new Map<string, string>();
    const withTests = new Set<string>();
    let current = '';
    for (const line of lines) {
        const trimmed = line.trim();
        const match = classDeclaration.exec(trimmed);
        if (match) {
            current = match[1];
            parents.set(current, match[2]);
        } else if (/^(?:export\s+)?class\s+\w+/.test(trimmed)) {
            current = '';
        } else if (trimmed === '@test' && current) {
            withTests.add(current);
        }
    }
    const names = new Set<string>(withTests);
    const reaches = (name: string, seen: Set<string>): boolean => {
        const parent = parents.get(name);
        if (parent === undefined || seen.has(name)) {
            return false;
        }
        if (parent === 'Test' || parent === 'test.Test') {
            return true;
        }
        seen.add(name);
        return reaches(parent, seen);
    };
    for (const name of parents.keys()) {
        if (reaches(name, new Set())) {
            names.add(name);
        }
    }
    return names;
}

class GeblangCodeLensProvider implements vscode.CodeLensProvider {
    provideCodeLenses(document: vscode.TextDocument): vscode.CodeLens[] {
        const lenses: vscode.CodeLens[] = [];
        const text = document.getText();
        const lines = text.split('\n');
        const testClasses = testClassNames(lines);
        let inTestClass = false;
        let testClassName = '';
        for (let i = 0; i < lines.length; i++) {
            const line = lines[i];
            const trimmed = line.trim();
            // Top-level main() function.
            const mainMatch = /^func\s+main\s*\(/.exec(trimmed);
            if (mainMatch) {
                const range = new vscode.Range(i, 0, i, line.length);
                lenses.push(new vscode.CodeLens(range, {
                    title: '$(play) Run',
                    command: 'geblang.runFile',
                    arguments: [],
                }));
                lenses.push(new vscode.CodeLens(range, {
                    title: '$(debug-alt) Debug',
                    command: 'workbench.action.debug.start',
                }));
            }
            const classMatch = classDeclaration.exec(trimmed);
            if (classMatch && testClasses.has(classMatch[1])) {
                inTestClass = true;
                testClassName = classMatch[1];
                const range = new vscode.Range(i, 0, i, line.length);
                lenses.push(new vscode.CodeLens(range, {
                    title: `$(beaker) Run all tests in ${testClassName}`,
                    command: 'geblang.runFile',
                }));
                continue;
            }
            if (inTestClass && /^\}\s*$/.test(trimmed)) {
                inTestClass = false;
                testClassName = '';
            }
        }
        return lenses;
    }
}

// ---- Test controller ----

function setupTestController(controller: vscode.TestController): void {
    // Discover .gb test files when activated and on save.
    discoverTestFiles(controller);
    vscode.workspace.onDidSaveTextDocument(doc => {
        if (doc.languageId === 'geblang' && doc.uri.fsPath.endsWith('_test.gb')) {
            indexTestFile(controller, doc.uri);
        }
    });

    const runHandler = async (request: vscode.TestRunRequest, token: vscode.CancellationToken) => {
        const run = controller.createTestRun(request);
        const queue: vscode.TestItem[] = [];
        if (request.include) {
            request.include.forEach(t => queue.push(t));
        } else {
            controller.items.forEach(t => queue.push(t));
        }
        while (queue.length > 0 && !token.isCancellationRequested) {
            const item = queue.shift()!;
            if (item.children.size > 0) {
                item.children.forEach(c => queue.push(c));
                continue;
            }
            if (!item.uri) {
                continue;
            }
            run.started(item);
            const start = Date.now();
            const result = await runGeblangTestFile(item.uri.fsPath);
            const duration = Date.now() - start;
            const match = result.tests.find(t => t.name === item.label);
            if (!match) {
                run.skipped(item);
            } else if (match.passed) {
                run.passed(item, duration);
            } else {
                run.failed(item, new vscode.TestMessage(match.message || 'test failed'), duration);
            }
        }
        run.end();
    };
    controller.createRunProfile('Run', vscode.TestRunProfileKind.Run, runHandler, true);
}

async function discoverTestFiles(controller: vscode.TestController): Promise<void> {
    const files = await vscode.workspace.findFiles('**/*_test.gb', '**/{node_modules,vendor,.*}/**');
    for (const uri of files) {
        await indexTestFile(controller, uri);
    }
}

async function indexTestFile(controller: vscode.TestController, uri: vscode.Uri): Promise<void> {
    const text = (await vscode.workspace.fs.readFile(uri)).toString();
    const lines = text.split('\n');
    const testClasses = testClassNames(lines);
    const fileItem = controller.createTestItem(uri.toString(), path.basename(uri.fsPath), uri);
    let currentClass: vscode.TestItem | undefined;
    let pendingTest = false;
    for (let i = 0; i < lines.length; i++) {
        const trimmed = lines[i].trim();
        const classMatch = classDeclaration.exec(trimmed);
        if (classMatch && testClasses.has(classMatch[1])) {
            currentClass = controller.createTestItem(
                uri.toString() + '::' + classMatch[1],
                classMatch[1],
                uri,
            );
            currentClass.range = new vscode.Range(i, 0, i, lines[i].length);
            fileItem.children.add(currentClass);
            continue;
        }
        if (/^(?:export\s+)?class\s+\w+/.test(trimmed)) {
            currentClass = undefined;
            continue;
        }
        if (trimmed === '@test') {
            pendingTest = true;
            continue;
        }
        const funcMatch = /^func\s+(\w+)\s*\(/.exec(trimmed);
        if (funcMatch && pendingTest && currentClass) {
            const methodItem = controller.createTestItem(
                currentClass.id + '::' + funcMatch[1],
                funcMatch[1],
                uri,
            );
            methodItem.range = new vscode.Range(i, 0, i, lines[i].length);
            currentClass.children.add(methodItem);
            pendingTest = false;
        } else if (funcMatch) {
            pendingTest = false;
        }
    }
    controller.items.add(fileItem);
}

interface TestCaseResult {
    name: string;
    passed: boolean;
    message?: string;
}

interface TestFileResult {
    tests: TestCaseResult[];
}

async function runGeblangTestFile(filePath: string): Promise<TestFileResult> {
    return new Promise(resolve => {
        const exe = geblangExecutablePath();
        const useWsl = shouldUseWsl(exe);
        const command = useWsl ? 'wsl.exe' : exe;
        const args = useWsl ? ['-e', exe, 'test', '--verbose', toWslPath(filePath)] : ['test', '--verbose', filePath];
        const proc = cp.spawn(command, args);
        let stdout = '';
        proc.stdout.on('data', chunk => { stdout += chunk.toString(); });
        proc.on('close', () => {
            const tests: TestCaseResult[] = [];
            for (const line of stdout.split('\n')) {
                const passMatch = /^\s+PASS\s+(\S+)\s*$/.exec(line);
                if (passMatch) {
                    tests.push({ name: passMatch[1], passed: true });
                    continue;
                }
                const failMatch = /^\s+FAIL\s+(\S+):\s*(.*)$/.exec(line);
                if (failMatch) {
                    tests.push({ name: failMatch[1], passed: false, message: failMatch[2] });
                }
            }
            resolve({ tests });
        });
    });
}

export function deactivate(): Thenable<void> | undefined {
    lspProcess?.kill();
    return client?.stop();
}

class GeblangDebugConfigurationProvider implements vscode.DebugConfigurationProvider {
    provideDebugConfigurations(folder: vscode.WorkspaceFolder | undefined): vscode.ProviderResult<vscode.DebugConfiguration[]> {
        const program = vscode.window.activeTextEditor?.document.languageId === 'geblang'
            ? '${file}'
            : '${workspaceFolder}/main.gb';
        return [{
            type: 'geblang',
            request: 'launch',
            name: 'Debug Geblang Script',
            program,
            cwd: folder?.uri.fsPath || '${workspaceFolder}',
            args: [],
            stopOnEntry: false,
        }];
    }

    resolveDebugConfiguration(
        folder: vscode.WorkspaceFolder | undefined,
        config: vscode.DebugConfiguration
    ): vscode.ProviderResult<vscode.DebugConfiguration> {
        config.type = config.type || 'geblang';
        config.request = config.request || 'launch';
        config.name = config.name || 'Debug Geblang Script';
        config.program = config.program || '${file}';
        config.cwd = config.cwd || folder?.uri.fsPath || path.dirname(vscode.window.activeTextEditor?.document.uri.fsPath || '');
        config.args = config.args || [];
        config.stopOnEntry = Boolean(config.stopOnEntry);
        return config;
    }
}

class GeblangDebugAdapterFactory implements vscode.DebugAdapterDescriptorFactory {
    async createDebugAdapterDescriptor(
        session: vscode.DebugSession,
        _executable: vscode.DebugAdapterExecutable | undefined
    ): Promise<vscode.DebugAdapterDescriptor> {
        const config = session.configuration;
        const exe = resolveExecutablePath(config.geblangPath || geblangExecutablePath());
        const { command, args } = spawnArgs('dap', config.geblangPath);
        if (shouldUseWsl(exe)) {
            const hostError = serverHostError(vscode.workspace.getConfiguration('geblang').get<string>('serverHost', '127.0.0.1'));
            if (hostError) {
                vscode.window.showErrorMessage(`Geblang: debug adapter not started - ${hostError}`);
                throw new Error(hostError);
            }
            const { host, port } = await spawnTcpServer(command, args);
            return new vscode.DebugAdapterServer(port, host);
        }
        return new vscode.DebugAdapterExecutable(command, args, { cwd: config.cwd });
    }
}
