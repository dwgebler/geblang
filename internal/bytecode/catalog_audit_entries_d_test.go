package bytecode_test

const auditDFiles = `    string d = io.tempDir("cat");
    string p = d + "/a.txt";
    io.writeText(p, "hello\nworld\n");
    list<any> opened = [];
    list<string> made = [d];
    let cleanup = func(): void {
        for (any h in opened) { io.close(h); }
        for (string x in made) { io.remove(x); }
    };
    defer cleanup();
    let keep = func(any h): any { opened.push(h); return h; };
    let mk = func(string x): string { made.push(x); return x; };`

const auditDHandle = auditDFiles + `
    let h = io.open(p, "r+");
    opened.push(h);`

const auditDRedirect = `    let out = io.memory();
    let errs = io.captureStderr();
    list<func> restores = [io.redirectStdout(out)];
    let undo = func(): void {
        for (func r in restores.reversed()) { r(); }
        io.close(errs);
        io.close(out);
    };
    defer undo();
    let restoring = func(func r): func { restores.push(r); return r; };`

const auditDBuffer = `    let b = io.buffer();
    let fin = func(): void { io.close(b); };
    defer fin();`

const auditDProc = `    let p = process.start("cat");
    let fin = func(): void { p.closeStdin(); p.wait(); };
    defer fin();`

const auditDProcFed = `    let p = process.start("cat");
    p.write("hey\n");
    p.closeStdin();
    let fin = func(): void { p.closeStdin(); p.wait(); };
    defer fin();`

const auditDProcs = `    list<any> procs = [];
    let fin = func(): void { for (any x in procs) { x.wait(); } };
    defer fin();
    let reap = func(any x): any { procs.push(x); return x; };`

const auditDHandles = `    list<any> procs = [];
    let fin = func(): void { for (any x in procs) { sys.processWait(x); } };
    defer fin();
    let reap = func(any x): any { procs.push(x); return x; };`

const auditDSysProc = `    let sp = sys.start("cat", []);
    let fin = func(): void { sys.processCloseStdin(sp); sys.processWait(sp); };
    defer fin();`

const auditDSysFed = `    let sp = sys.start("cat", []);
    sys.processWrite(sp, "hey\n");
    sys.processCloseStdin(sp);
    let fin = func(): void { sys.processWait(sp); };
    defer fin();`

const auditDSysSleep = `    let sp = sys.start("sleep", ["5"]);
    let fin = func(): void { sys.processWait(sp); };
    defer fin();`

const auditDLog = auditDRedirect + `
    let m = io.memory();
    let lg = log.toStream(m);
    string lp = io.tempFile("cat");
    list<any> loggers = [lg];
    let closeLogs = func(): void {
        for (any l in loggers) { log.close(l); }
        io.close(m);
        io.remove(lp);
    };
    defer closeLogs();
    let keepLog = func(any l): any { loggers.push(l); return l; };`

const auditDEnv = `    let fin = func(): void { sys.unsetenv("GEBLANG_CATALOG_AUDIT_D"); };
    defer fin();`

const auditDTokenizer = `    string tok = "{\"model\":{\"type\":\"WordPiece\",\"unk_token\":\"[UNK]\",\"continuing_subword_prefix\":\"##\",\"vocab\":{\"[PAD]\":0,\"[UNK]\":1,\"[CLS]\":2,\"[SEP]\":3,\"hello\":4,\"world\":5}}}";`

// Tool and prompt handlers are nested declarations because mcp rejects anonymous functions.
const auditDMcp = `    func greet(string who): string { return "hi " + who; }
    func topic(string name): string { return "talk " + name; }
    let s = mcp.server({"name": "audit"});
    s.tool(greet, {"description": "Greets."});
    s.resource("mem://a", func(): string { return "A"; }, {"name": "a"});
    s.resourceTemplate("mem://x/{id}", func(string id): string { return id; }, {"name": "x"});
    s.prompt(topic, {"description": "Topic."});
    let c = mcp.connectTo(s);
    let fin = func(): void { c.close(); };
    defer fin();`

const auditDFake = `    let f = llm.fake([llm.textTurn("a"), llm.textTurn("b"), llm.textTurn("c")]);`

func init() {
	registerCatalogAudit(map[string]catalogAuditEntry{
		"fn:io.appendBytes":    {setup: auditDFiles, probes: []string{`io.appendBytes(p, "!" as bytes)`}},
		"fn:io.appendText":     {setup: auditDFiles, probes: []string{`io.appendText(p, "!")`}},
		"fn:io.atEnd":          {setup: auditDHandle, probes: []string{`io.atEnd(h)`}},
		"fn:io.buffer":         {setup: auditDFiles, probes: []string{`keep(io.buffer())`}},
		"fn:io.bufferReset":    {setup: auditDBuffer, probes: []string{`io.bufferReset(b)`}},
		"fn:io.bufferToString": {setup: auditDBuffer, probes: []string{`io.bufferToString(b)`}},
		"fn:io.captureStderr":  {setup: auditDFiles, probes: []string{`keep(io.captureStderr())`}},
		"fn:io.captureStdout":  {setup: auditDFiles, probes: []string{`keep(io.captureStdout())`}},
		"fn:io.chmod":          {setup: auditDFiles, probes: []string{`io.chmod(p, 420)`}},
		"fn:io.chown":          {setup: auditDFiles, probes: []string{`io.chown(p, -1, -1)`}},
		"fn:io.close":          {setup: auditDFiles, probes: []string{`io.close(io.open(p, "r"))`, `io.close(io.memory("x"))`}},
		"fn:io.copy":           {setup: auditDFiles, probes: []string{`io.copy(p, d + "/b.txt")`}},
		"fn:io.copyTree":       {setup: auditDFiles, probes: []string{`io.copyTree(d, mk(d + "-copy"))`}},
		"fn:io.dataSync":       {setup: auditDHandle, probes: []string{`io.dataSync(h)`}},
		"fn:io.exists":         {setup: auditDFiles, probes: []string{`io.exists(p)`, `io.exists(d + "/missing")`}},
		"fn:io.flush":          {setup: auditDHandle, probes: []string{`io.flush(h)`}},
		"fn:io.isReadable":     {setup: auditDFiles, probes: []string{`io.isReadable(p)`, `io.isReadable(d + "/missing")`}},
		"fn:io.isWritable":     {setup: auditDFiles, probes: []string{`io.isWritable(p)`, `io.isWritable(d + "/missing")`}},
		"fn:io.listDir":        {setup: auditDFiles, probes: []string{`io.listDir(d)`}},
		"fn:io.lock":           {setup: auditDHandle, probes: []string{`io.lock(h)`, `io.lock(h, "shared")`}},
		"fn:io.lstat":          {setup: auditDFiles, probes: []string{`io.lstat(p)`}},
		"fn:io.diskSpace":      {setup: auditDFiles, probes: []string{`io.diskSpace(p)`}},
		"fn:io.memory":         {setup: auditDFiles, probes: []string{`keep(io.memory())`, `keep(io.memory("x"))`, `keep(io.memory("x" as bytes))`}},
		"fn:io.mkdir":          {setup: auditDFiles, probes: []string{`io.mkdir(d + "/sub", 493)`}},
		"fn:io.move":           {setup: auditDFiles, probes: []string{`io.move(p, d + "/moved.txt")`}},
		"fn:io.open":           {setup: auditDFiles, probes: []string{`keep(io.open(p, "r"))`}},
		"fn:io.print":          {setup: auditDRedirect, probes: []string{`io.print("x")`}},
		"fn:io.println":        {setup: auditDRedirect, probes: []string{`io.println("x")`}},
		"fn:io.read":           {setup: auditDHandle, probes: []string{`io.read(h, 3)`}},
		"fn:io.readAll":        {setup: auditDHandle, probes: []string{`io.readAll(h)`, `io.readAll(keep(io.memory("abc")), 10)`}},
		"fn:io.readBytes":      {setup: auditDHandle, probes: []string{`io.readBytes(p)`, `io.readBytes(h, 2)`}},
		"fn:io.readCSV": {setup: auditDFiles + `
    io.writeText(d + "/a.csv", "a,b\n1,2\n");`, probes: []string{`io.readCSV(d + "/a.csv")`}},
		"fn:io.readLine":  {setup: auditDHandle, probes: []string{`io.readLine(h)`, `io.readLine(keep(io.memory("")))`}},
		"fn:io.readLines": {setup: auditDHandle, probes: []string{`io.readLines(h)`}},
		"fn:io.readLink": {setup: auditDFiles + `
    io.symlink(p, d + "/link");`, probes: []string{`io.readLink(d + "/link")`}},
		"fn:io.readText":       {setup: auditDFiles, probes: []string{`io.readText(p)`}},
		"fn:io.redirectStderr": {setup: auditDRedirect, probes: []string{`restoring(io.redirectStderr(io.memory()))`}},
		"fn:io.redirectStdin":  {setup: auditDRedirect, probes: []string{`restoring(io.redirectStdin(io.memory("x\n")))`}},
		"fn:io.redirectStdout": {setup: auditDRedirect, probes: []string{`restoring(io.redirectStdout(io.memory()))`}},
		"fn:io.remove":         {setup: auditDFiles, probes: []string{`io.remove(p)`}},
		"fn:io.rename":         {setup: auditDFiles, probes: []string{`io.rename(p, d + "/renamed.txt")`}},
		"fn:io.scanDir":        {setup: auditDFiles, probes: []string{`io.scanDir(d)`}},
		"fn:io.seek":           {setup: auditDHandle, probes: []string{`io.seek(h, 2)`, `io.seek(h, 0, "end")`}},
		"fn:io.stat":           {setup: auditDFiles, probes: []string{`io.stat(p)`}},
		"fn:io.stderr":         {setup: auditDFiles, probes: []string{`keep(io.stderr())`}},
		"fn:io.stderrPrintln":  {setup: auditDRedirect, probes: []string{`io.stderrPrintln("x")`}},
		"fn:io.stderrWrite":    {setup: auditDRedirect, probes: []string{`io.stderrWrite("x")`}},
		"fn:io.stdin":          {setup: auditDFiles, probes: []string{`keep(io.stdin())`}},
		"fn:io.stdinReadAll": {setup: auditDRedirect + `
    restores.push(io.redirectStdin(io.memory("a\nb\n")));`, probes: []string{`io.stdinReadAll()`}},
		"fn:io.stdinReadLine": {setup: auditDRedirect + `
    restores.push(io.redirectStdin(io.memory("a\n")));`, probes: []string{`io.stdinReadLine()`, `io.withStdin("", func(): ?string { return io.stdinReadLine(); })`}},
		"fn:io.stdout":      {setup: auditDFiles, probes: []string{`keep(io.stdout())`}},
		"fn:io.stdoutWrite": {setup: auditDRedirect, probes: []string{`io.stdoutWrite("")`}},
		"fn:io.symlink":     {setup: auditDFiles, probes: []string{`io.symlink(p, d + "/link")`}},
		"fn:io.sync":        {setup: auditDHandle, probes: []string{`io.sync(h)`}},
		"fn:io.tell":        {setup: auditDHandle, probes: []string{`io.tell(h)`}},
		"fn:io.tempDir":     {setup: auditDFiles, probes: []string{`mk(io.tempDir())`, `mk(io.tempDir("cat"))`}},
		"fn:io.tempFile":    {setup: auditDFiles, probes: []string{`mk(io.tempFile())`, `mk(io.tempFile("cat"))`}},
		"fn:io.toString":    {setup: auditDFiles, probes: []string{`io.toString(keep(io.memory("x")))`, `io.toString(keep(io.buffer()))`, `io.toString(keep(io.captureStdout()))`}},
		"fn:io.touch":       {setup: auditDFiles, probes: []string{`io.touch(p)`, `io.touch(d + "/new.txt")`}},
		"fn:io.truncate":    {setup: auditDHandle, probes: []string{`io.truncate(h, 1)`}},
		"fn:io.tryLock":     {setup: auditDHandle, probes: []string{`io.tryLock(h)`, `io.tryLock(h, "shared")`}},
		"fn:io.unlock": {setup: auditDHandle + `
    io.lock(h);`, probes: []string{`io.unlock(h)`}},
		"fn:io.walkDir": {setup: auditDFiles, probes: []string{`io.walkDir(d)`}},
		"fn:io.withStdin": {probes: []string{`io.withStdin("x\n", func(): ?string { return io.stdinReadLine(); })`, `io.withStdin("", func(): int { return 1; })`},
			dynamic: "returns whatever body returns (internal/evaluator/eval_cli_console.go ioWithStdin)"},
		"fn:io.write":           {setup: auditDHandle, probes: []string{`io.write(h, "x")`, `io.write(keep(io.memory()), "x")`}},
		"fn:io.writeBytes":      {setup: auditDHandle, probes: []string{`io.writeBytes(p, "x" as bytes)`, `io.writeBytes(h, "x" as bytes)`}},
		"fn:io.writeCSV":        {setup: auditDFiles, probes: []string{`io.writeCSV(d + "/b.csv", [["a", "b"], ["1", "2"]])`}},
		"fn:io.writeText":       {setup: auditDFiles, probes: []string{`io.writeText(p, "x")`}},
		"fn:io.writeTextAtomic": {setup: auditDFiles, probes: []string{`io.writeTextAtomic(p, "x")`}},
		"fn:io.writeln":         {setup: auditDHandle, probes: []string{`io.writeln(h, "x")`}},
	})

	registerCatalogAudit(map[string]catalogAuditEntry{
		"fn:sys.appInfo":     {probes: []string{`sys.appInfo()`}},
		"fn:sys.version":     {probes: []string{`sys.version()`}},
		"fn:sys.restricted":  {probes: []string{`sys.restricted()`}},
		"fn:sys.arch":        {probes: []string{`sys.arch()`}},
		"fn:sys.args":        {probes: []string{`sys.args()`}},
		"fn:sys.bundleDir":   {probes: []string{`sys.bundleDir()`}},
		"fn:sys.clearSignal": {probes: []string{`sys.clearSignal("SIGUSR2")`}},
		"fn:sys.cpuCount":    {probes: []string{`sys.cpuCount()`}},
		"fn:sys.cwd":         {probes: []string{`sys.cwd()`}},
		"fn:sys.environ":     {probes: []string{`sys.environ()`}},
		"fn:sys.exit":        {reviewed: "never returns: raises exitError to end the process (internal/evaluator/builtin_modules.go sys exit); not probed because it ends the test"},
		"fn:sys.getenv": {setup: auditDEnv + `
    sys.setenv("GEBLANG_CATALOG_AUDIT_D", "x");`, probes: []string{`sys.getenv("GEBLANG_CATALOG_AUDIT_D")`, `sys.getenv("GEBLANG_CATALOG_AUDIT_D_UNSET")`}},
		"fn:sys.goroutineId": {probes: []string{`sys.goroutineId()`}},
		"fn:sys.homedir":     {probes: []string{`sys.homedir()`}},
		"fn:sys.hostname":    {probes: []string{`sys.hostname()`}},
		"fn:sys.onSignal": {setup: `    let fin = func(): void { sys.clearSignal("SIGUSR2"); };
    defer fin();`, probes: []string{`sys.onSignal("SIGUSR2", func(string name): void {})`}},
		"fn:sys.osVersion":          {probes: []string{`sys.osVersion()`}},
		"fn:sys.packageRoot":        {probes: []string{`sys.packageRoot()`}},
		"fn:sys.pid":                {probes: []string{`sys.pid()`}},
		"fn:sys.executable":         {probes: []string{`sys.executable()`}},
		"fn:sys.platform":           {probes: []string{`sys.platform()`}},
		"fn:sys.raise":              {reviewed: "signals the current process and returns null (internal/evaluator/signals.go sysRaise); not probed because it signals the test process"},
		"fn:sys.run":                {probes: []string{`sys.run("true")`, `sys.run("echo", ["a"])`, `sys.run("echo", "a", "b")`}},
		"fn:sys.runWithOptions":     {probes: []string{`sys.runWithOptions({"command": "echo", "args": ["x"]})`}},
		"fn:sys.setGcPercent":       {probes: []string{`sys.setGcPercent(sys.setGcPercent(100))`}},
		"fn:sys.setenv":             {setup: auditDEnv, probes: []string{`sys.setenv("GEBLANG_CATALOG_AUDIT_D", "x")`}},
		"fn:sys.shell":              {probes: []string{`sys.shell("true")`}},
		"fn:sys.sleep":              {probes: []string{`sys.sleep(0)`}},
		"fn:sys.start":              {setup: auditDHandles, probes: []string{`reap(sys.start("true"))`, `reap(sys.start("true", []))`, `reap(sys.start("echo", "a", "b"))`}},
		"fn:sys.startWithOptions":   {setup: auditDHandles, probes: []string{`reap(sys.startWithOptions({"command": "true"}))`}},
		"fn:sys.processWrite":       {setup: auditDSysProc, probes: []string{`sys.processWrite(sp, "hi")`}},
		"fn:sys.processCloseStdin":  {setup: auditDSysProc, probes: []string{`sys.processCloseStdin(sp)`}},
		"fn:sys.processPid":         {setup: auditDSysProc, probes: []string{`sys.processPid(sp)`}},
		"fn:sys.processReadStdout":  {setup: auditDSysFed, probes: []string{`sys.processReadStdout(sp)`}},
		"fn:sys.processReadStderr":  {setup: auditDSysFed, probes: []string{`sys.processReadStderr(sp)`}},
		"fn:sys.processReadStdoutN": {setup: auditDSysFed, probes: []string{`sys.processReadStdoutN(sp, 2)`}},
		"fn:sys.processReadStderrN": {setup: auditDSysFed, probes: []string{`sys.processReadStderrN(sp, 2)`}},
		"fn:sys.processWait":        {setup: `    let sp = sys.start("true", []);`, probes: []string{`sys.processWait(sp)`}},
		"fn:sys.processKill":        {setup: auditDSysSleep, probes: []string{`sys.processKill(sp)`}},
		"fn:sys.processSignal":      {setup: auditDSysSleep, probes: []string{`sys.processSignal(sp, "TERM")`}},
		"fn:sys.tmpdir":             {probes: []string{`sys.tmpdir()`}},
		"fn:sys.unsetenv":           {probes: []string{`sys.unsetenv("GEBLANG_CATALOG_AUDIT_D_UNSET")`}},
		"fn:sys.username":           {reviewed: "returns user.Current().Username as a string (internal/native/sys.go sysUsername); not probed because it throws for a uid with no passwd entry, as in CI containers"},

		"fn:process.egid":             {probes: []string{`process.egid()`}},
		"fn:process.euid":             {probes: []string{`process.euid()`}},
		"fn:process.exists":           {probes: []string{`process.exists(process.pid())`, `process.exists(2147483647)`}},
		"fn:process.gid":              {probes: []string{`process.gid()`}},
		"fn:process.groups":           {probes: []string{`process.groups()`}},
		"fn:process.info":             {probes: []string{`process.info(process.pid())`, `process.info(2147483647)`}},
		"fn:process.kill":             {reviewed: "SIGKILL to a pid behind --allow-process-control, returns null (internal/native/native_process.go process kill); not probed because it kills a process"},
		"fn:process.list":             {probes: []string{`process.list()`}},
		"fn:process.pid":              {probes: []string{`process.pid()`}},
		"fn:process.ppid":             {probes: []string{`process.ppid()`}},
		"fn:process.run":              {probes: []string{`process.run("true")`, `process.run("echo", ["x"])`, `process.run("echo", ["x"], {"cwd": sys.tmpdir()})`, `process.run("echo", "x", "y")`}, uses: []string{"sys"}},
		"fn:process.runWithOptions":   {probes: []string{`process.runWithOptions({"command": "true"})`}},
		"fn:process.setgid":           {reviewed: "setgid behind --allow-process-control, returns null (internal/native/native_process.go process setgid); not probed because it changes process credentials"},
		"fn:process.setuid":           {reviewed: "setuid behind --allow-process-control, returns null (internal/native/native_process.go process setuid); not probed because it changes process credentials"},
		"fn:process.shell":            {probes: []string{`process.shell("true")`}},
		"fn:process.signal":           {reviewed: "named signal to a pid behind --allow-process-control, returns null (internal/native/native_process.go process signal); not probed because it signals a process"},
		"fn:process.start":            {setup: auditDProcs, probes: []string{`reap(process.start("true"))`, `reap(process.start("echo", ["x"]))`, `reap(process.start("echo", "x", "y"))`}},
		"fn:process.startWithOptions": {setup: auditDProcs, probes: []string{`reap(process.startWithOptions({"command": "true"}))`}},
		"fn:process.uid":              {probes: []string{`process.uid()`}},
		"method:process.Process.closeStdin": {setup: `    let p = process.start("cat");
    let fin = func(): void { p.wait(); };
    defer fin();`, probes: []string{`p.closeStdin()`}},
		"method:process.Process.kill":        {reviewed: "SIGKILL to the child, returns null (internal/evaluator/eval_sys_proc.go processClass kill); not probed because it kills a process"},
		"method:process.Process.pid":         {setup: auditDProc, probes: []string{`p.pid()`}},
		"method:process.Process.readStderr":  {setup: auditDProcFed, probes: []string{`p.readStderr()`}},
		"method:process.Process.readStderrN": {setup: auditDProcFed, probes: []string{`p.readStderrN(4)`}},
		"method:process.Process.readStdout":  {setup: auditDProcFed, probes: []string{`p.readStdout()`}},
		"method:process.Process.readStdoutN": {setup: auditDProcFed, probes: []string{`p.readStdoutN(2)`}},
		"method:process.Process.signal":      {reviewed: "KILL/TERM/INT/HUP to the child, returns null (internal/evaluator/eval_sys_proc.go processClass signal); not probed because it signals a process"},
		"method:process.Process.wait":        {setup: `    let p = process.start("true");`, probes: []string{`p.wait()`}},
		"method:process.Process.write":       {setup: auditDProc, probes: []string{`p.write("x")`}},
		"method:process.Result.code":         {setup: `    let r = process.run("echo", ["x"]);`, probes: []string{`r.code()`}},
		"method:process.Result.isOk":         {setup: `    let r = process.run("echo", ["x"]);`, probes: []string{`r.isOk()`}},
		"method:process.Result.stderr":       {setup: `    let r = process.run("echo", ["x"]);`, probes: []string{`r.stderr()`}},
		"method:process.Result.stdout":       {setup: `    let r = process.run("echo", ["x"]);`, probes: []string{`r.stdout()`}},
		"method:process.Result.timedOut":     {setup: `    let r = process.run("echo", ["x"]);`, probes: []string{`r.timedOut()`}},
	})

	registerCatalogAudit(map[string]catalogAuditEntry{
		"fn:async.all":    {probes: []string{`async.all([async.run(func(): int { return 1; })])`}},
		"fn:async.await":  {probes: []string{`async.await(async.run(func(): int { return 1; }))`, `async.await(async.run(func(): string { return "x"; }))`}, dynamic: "returns the awaited task's own result (internal/concurrent task result)"},
		"fn:async.cancel": {setup: `    let t = async.token();`, probes: []string{`async.cancel(t)`}},
		"fn:async.done": {setup: `    let t = async.run(func(): int { return 1; });
    async.await(t);`, probes: []string{`async.done(t)`, `async.done(async.token())`}},
		"fn:async.race":    {probes: []string{`async.race([async.run(func(): int { return 1; })])`}},
		"fn:async.call":    {probes: []string{`async.call(func(): int { return 1; })`, `async.call(func(): string { return "x"; })`}, dynamic: "returns the called function's own result (internal/runtime SettleCall)"},
		"fn:async.run":     {probes: []string{`async.run(func(): int { return 1; })`}},
		"fn:async.sleep":   {probes: []string{`async.sleep(0)`}},
		"fn:async.timeout": {probes: []string{`async.timeout(async.run(func(): int { return 1; }), 1000)`}},
		"fn:async.token":   {probes: []string{`async.token()`}},
		"fn:async.waitAny": {setup: `    let t = async.run(func(): int { return 1; });
    async.await(t);`, probes: []string{`async.waitAny([t], 0)`, `async.waitAny([async.token()], 0)`}},

		"fn:async.atomic.boolCompareAndSwap": {setup: `    let b = atomic.boolNew(true);`, probes: []string{`atomic.boolCompareAndSwap(b, true, false)`}},
		"fn:async.atomic.boolLoad":           {setup: `    let b = atomic.boolNew(true);`, probes: []string{`atomic.boolLoad(b)`}},
		"fn:async.atomic.boolNew":            {probes: []string{`atomic.boolNew(false)`}},
		"fn:async.atomic.boolStore":          {setup: `    let b = atomic.boolNew(true);`, probes: []string{`atomic.boolStore(b, false)`}},
		"fn:async.atomic.intAdd":             {setup: `    let a = atomic.intNew(1);`, probes: []string{`atomic.intAdd(a, 2)`}},
		"fn:async.atomic.intCompareAndSwap":  {setup: `    let a = atomic.intNew(1);`, probes: []string{`atomic.intCompareAndSwap(a, 1, 2)`}},
		"fn:async.atomic.intLoad":            {setup: `    let a = atomic.intNew(1);`, probes: []string{`atomic.intLoad(a)`}},
		"fn:async.atomic.intNew":             {probes: []string{`atomic.intNew(0)`}},
		"fn:async.atomic.intStore":           {setup: `    let a = atomic.intNew(1);`, probes: []string{`atomic.intStore(a, 5)`}},

		"fn:async.channel.close":    {setup: `    let ch = channel.make(1);`, probes: []string{`channel.close(ch)`}},
		"fn:async.channel.isClosed": {setup: `    let ch = channel.make(1);`, probes: []string{`channel.isClosed(ch)`}},
		"fn:async.channel.make":     {probes: []string{`channel.make(0)`, `channel.make(2)`}},
		"fn:async.channel.recv": {setup: `    let ch = channel.make(1);
    channel.send(ch, 1);
    let closed = channel.make(1);
    channel.close(closed);`, probes: []string{`channel.recv(ch)`, `channel.recv(closed)`}, dynamic: "returns whatever value was sent, or null once closed and drained (internal/concurrent channel)"},
		"fn:async.channel.send": {setup: `    let ch = channel.make(1);`, probes: []string{`channel.send(ch, "x")`}},
		"fn:async.channel.tryRecv": {setup: `    let ch = channel.make(1);
    channel.send(ch, "x");`, probes: []string{`channel.tryRecv(ch)`, `channel.tryRecv(channel.make(1))`}, dynamic: "returns whatever value was sent, or null when nothing is ready (internal/concurrent channel)"},
		"fn:async.channel.trySend": {setup: `    let ch = channel.make(1);`, probes: []string{`channel.trySend(ch, 1)`, `channel.trySend(channel.make(0), 1)`}},

		"fn:async.sync.mutexLock":    {setup: `    let m = sync.mutexNew();`, probes: []string{`sync.mutexLock(m)`}},
		"fn:async.sync.mutexNew":     {probes: []string{`sync.mutexNew()`}},
		"fn:async.sync.mutexTryLock": {setup: `    let m = sync.mutexNew();`, probes: []string{`sync.mutexTryLock(m)`}},
		"fn:async.sync.mutexUnlock": {setup: `    let m = sync.mutexNew();
    sync.mutexLock(m);`, probes: []string{`sync.mutexUnlock(m)`}},
		"fn:async.sync.rwmutexLock":  {setup: `    let rw = sync.rwmutexNew();`, probes: []string{`sync.rwmutexLock(rw)`}},
		"fn:async.sync.rwmutexNew":   {probes: []string{`sync.rwmutexNew()`}},
		"fn:async.sync.rwmutexRLock": {setup: `    let rw = sync.rwmutexNew();`, probes: []string{`sync.rwmutexRLock(rw)`}},
		"fn:async.sync.rwmutexRUnlock": {setup: `    let rw = sync.rwmutexNew();
    sync.rwmutexRLock(rw);`, probes: []string{`sync.rwmutexRUnlock(rw)`}},
		"fn:async.sync.rwmutexTryLock":  {setup: `    let rw = sync.rwmutexNew();`, probes: []string{`sync.rwmutexTryLock(rw)`}},
		"fn:async.sync.rwmutexTryRLock": {setup: `    let rw = sync.rwmutexNew();`, probes: []string{`sync.rwmutexTryRLock(rw)`}},
		"fn:async.sync.rwmutexUnlock": {setup: `    let rw = sync.rwmutexNew();
    sync.rwmutexLock(rw);`, probes: []string{`sync.rwmutexUnlock(rw)`}},
		"fn:async.sync.semaphoreAcquire": {setup: `    let sem = sync.semaphoreNew(1);`, probes: []string{`sync.semaphoreAcquire(sem)`}},
		"fn:async.sync.semaphoreNew":     {probes: []string{`sync.semaphoreNew(2)`}},
		"fn:async.sync.semaphoreRelease": {setup: `    let sem = sync.semaphoreNew(1);
    sync.semaphoreAcquire(sem);`, probes: []string{`sync.semaphoreRelease(sem)`}},
		"fn:async.sync.semaphoreTryAcquire": {setup: `    let sem = sync.semaphoreNew(1);
    let full = sync.semaphoreNew(1);
    sync.semaphoreAcquire(full);`, probes: []string{`sync.semaphoreTryAcquire(sem)`, `sync.semaphoreTryAcquire(full)`}},
		"fn:async.sync.waitgroupAdd": {setup: `    let wg = sync.waitgroupNew();`, probes: []string{`sync.waitgroupAdd(wg, 1)`}},
		"fn:async.sync.waitgroupDone": {setup: `    let wg = sync.waitgroupNew();
    sync.waitgroupAdd(wg, 1);`, probes: []string{`sync.waitgroupDone(wg)`}},
		"fn:async.sync.waitgroupNew":  {probes: []string{`sync.waitgroupNew()`}},
		"fn:async.sync.waitgroupWait": {setup: `    let wg = sync.waitgroupNew();`, probes: []string{`sync.waitgroupWait(wg)`}},

		"fn:log.close":               {setup: auditDLog, probes: []string{`log.close(log.stderr())`}},
		"fn:log.custom":              {reviewed: "wraps an instance whose class has a handle method in a Logger, else raises (internal/evaluator/eval_watch_log.go logCustom); not probed because a handler class cannot be declared inside a probe function"},
		"fn:log.debug":               {setup: auditDLog, probes: []string{`log.debug("x")`, `log.debug("x", {"k": 1})`, `log.debug(lg, "x")`, `log.debug(lg, "x", {"k": 1})`}},
		"fn:log.error":               {setup: auditDLog, probes: []string{`log.error("x")`, `log.error(lg, "x", {"k": 1})`}},
		"fn:log.file":                {setup: auditDLog, probes: []string{`keepLog(log.file(lp))`, `keepLog(log.file(lp, {"level": "warn"}))`}},
		"fn:log.info":                {setup: auditDLog, probes: []string{`log.info("x")`, `log.info(lg, "x", {"k": 1})`}},
		"fn:log.stderr":              {setup: auditDLog, probes: []string{`keepLog(log.stderr())`}},
		"fn:log.stdout":              {setup: auditDLog, probes: []string{`keepLog(log.stdout({"level": "error"}))`}},
		"fn:log.syslog":              {setup: auditDLog, probes: []string{`keepLog(log.syslog({"network": "udp", "address": "127.0.0.1:9"}))`}},
		"fn:log.toStream":            {setup: auditDLog, probes: []string{`keepLog(log.toStream(m))`}},
		"fn:log.warn":                {setup: auditDLog, probes: []string{`log.warn("x")`, `log.warn(lg, "x", {"k": 1})`}},
		"method:log.Logger.close":    {setup: auditDLog, probes: []string{`log.stderr().close()`}},
		"method:log.Logger.debug":    {setup: auditDLog, probes: []string{`lg.debug("x", {"k": 1})`}},
		"method:log.Logger.error":    {setup: auditDLog, probes: []string{`lg.error("x")`}},
		"method:log.Logger.info":     {setup: auditDLog, probes: []string{`lg.info("x")`}},
		"method:log.Logger.level":    {setup: auditDLog, probes: []string{`lg.level()`}},
		"method:log.Logger.setLevel": {setup: auditDLog, probes: []string{`lg.setLevel("warn")`}},
		"method:log.Logger.warn":     {setup: auditDLog, probes: []string{`lg.warn("x")`}},

		"fn:metrics.counter":  {probes: []string{`metrics.counter("audit_c")`, `metrics.counter("audit_l", {"help": "h", "labels": ["k"]})`}},
		"fn:metrics.duration": {probes: []string{`metrics.duration(metrics.now())`}},
		"fn:metrics.gauge":    {probes: []string{`metrics.gauge("audit_g", {"help": "h"})`}},
		"fn:metrics.get": {setup: `    metrics.inc("audit_legacy");
    metrics.counter("audit_dl", {"labels": ["k"]});`, probes: []string{`metrics.get("audit_legacy")`, `metrics.get("audit_missing")`, `metrics.get("audit_dl", {"k": "v"})`}},
		"fn:metrics.histogram":    {probes: []string{`metrics.histogram("audit_h", {"buckets": [1.0f, 2.0f]})`}},
		"fn:metrics.inc":          {setup: `    metrics.counter("audit_l", {"labels": ["k"]});`, probes: []string{`metrics.inc("audit_legacy")`, `metrics.inc("audit_legacy", 2)`, `metrics.inc("audit_l", 1, {"k": "v"})`}},
		"fn:metrics.now":          {probes: []string{`metrics.now()`}},
		"fn:metrics.observe":      {setup: `    metrics.histogram("audit_h", {"labels": ["k"]});`, probes: []string{`metrics.observe("audit_h", 0.5f, {"k": "v"})`}},
		"fn:metrics.reset":        {setup: `    metrics.inc("audit_legacy");`, probes: []string{`metrics.reset("audit_legacy")`, `metrics.reset()`}},
		"fn:metrics.set":          {probes: []string{`metrics.set("audit_legacy", 3)`}},
		"fn:metrics.snapshot":     {setup: `    metrics.set("audit_legacy", 3);`, probes: []string{`metrics.snapshot()`}},
		"fn:metrics.toPrometheus": {setup: `    metrics.set("audit_legacy", 3);`, probes: []string{`metrics.toPrometheus()`}},

		"fn:trace.end":   {setup: `    let sp = trace.start("audit");`, probes: []string{`trace.end(sp)`}},
		"fn:trace.event": {setup: `    let sp = trace.start("audit");`, probes: []string{`trace.event(sp, "e")`, `trace.event(sp, "e", {"k": 1})`}},
		"fn:trace.exportOtlp": {uses: []string{"http"}, setup: `    let srv = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> { return {"status": 200, "body": "{}"}; });
    let stop = func(): void { http.close(srv); };
    defer stop();
    trace.end(trace.start("audit"));`, probes: []string{`trace.exportOtlp("http://" + http.serverAddr(srv), {"timeoutMs": 5000})`}},
		"fn:trace.reset":      {probes: []string{`trace.reset()`}},
		"fn:trace.snapshot":   {setup: `    trace.end(trace.start("audit"));`, probes: []string{`trace.snapshot()`}},
		"fn:trace.start":      {setup: `    let root = trace.start("audit");`, probes: []string{`trace.start("a")`, `trace.start("b", {"k": 1}, {"parent": root})`}},
		"fn:trace.toOtlpJson": {probes: []string{`trace.toOtlpJson()`, `trace.toOtlpJson({"serviceName": "audit"})`}},

		"fn:profile.elapsed":       {probes: []string{`profile.elapsed(profile.now())`}},
		"fn:profile.gc":            {probes: []string{`profile.gc()`}},
		"fn:profile.memStats":      {probes: []string{`profile.memStats()`}},
		"fn:profile.now":           {probes: []string{`profile.now()`}},
		"fn:profiler.beginCapture": {reviewed: "returns null and leaves a capture open on the calling task, which a probe cannot close afterwards (internal/native/profiler_capture.go beginCapture; pinned by profiler_capture_parity_test.go)"},
		"fn:profiler.endCapture":   {setup: "profiler.beginCapture();", probes: []string{`profiler.endCapture()`}},
		"fn:profiler.captureDepth": {probes: []string{`profiler.captureDepth()`}},
		"fn:profiler.cpu":          {probes: []string{`profiler.cpu()`}},
		"fn:profiler.delta":        {probes: []string{`profiler.delta(profiler.snapshot())`}},
		"fn:profiler.memory":       {probes: []string{`profiler.memory()`}},
		"fn:profiler.peak":         {probes: []string{`profiler.peak()`}},
		"fn:profiler.snapshot":     {probes: []string{`profiler.snapshot()`}},

		"fn:watch.snapshot": {setup: auditDFiles, probes: []string{`watch.snapshot(d)`, `watch.snapshot(p)`, `watch.snapshot(d + "/missing")`}},
		"fn:watch.start": {setup: auditDFiles + `
    list<any> watchers = [];
    let stopAll = func(): void { for (any w in watchers) { watch.stop(w); } };
    defer stopAll();
    let keepWatch = func(any w): any { watchers.push(w); return w; };`, probes: []string{`keepWatch(watch.start(d, func(dict<string, any> ev): void {}))`, `keepWatch(watch.start(d, func(dict<string, any> ev): void {}, {"recursive": true}))`}},
		"fn:watch.stop": {setup: auditDFiles, probes: []string{`watch.stop(watch.start(d, func(dict<string, any> ev): void {}))`}},
		"fn:watch.wait": {setup: auditDFiles, probes: []string{`watch.wait(d, 0, 1)`}},

		"fn:store._cacheDelete": {setup: `    let c = store._cacheNew(4);
    store._cacheSet(c, "k", "v", 9223372036854775807);`, probes: []string{`store._cacheDelete(c, "k")`, `store._cacheDelete(c, "missing")`}},
		"fn:store._cacheGet": {setup: `    let c = store._cacheNew(4);
    store._cacheSet(c, "k", "v", 9223372036854775807);`, probes: []string{`store._cacheGet(c, "k")`, `store._cacheGet(c, "missing")`}},
		"fn:store._cacheNew": {probes: []string{`store._cacheNew(4)`}},
		"fn:store._cacheSet": {setup: `    let c = store._cacheNew(4);`, probes: []string{`store._cacheSet(c, "k", "v", 9223372036854775807)`}},
		"fn:store.clear":     {setup: `    let h = store.new();`, probes: []string{`store.clear(h)`}},
		"fn:store.compareAndSet": {setup: `    let h = store.new();
    store.set(h, "a", 1);`, probes: []string{`store.compareAndSet(h, "a", 1, 2)`, `store.compareAndSet(h, "a", 5, 2)`}},
		"fn:store.delete": {setup: `    let h = store.new();
    store.set(h, "a", 1);`, probes: []string{`store.delete(h, "a")`, `store.delete(h, "b")`}},
		"fn:store.get": {setup: `    let h = store.new();
    store.set(h, "a", 1);
    store.set(h, "s", "x");`, probes: []string{`store.get(h, "a")`, `store.get(h, "s")`, `store.get(h, "missing")`}, dynamic: "returns a deep copy of whatever value was stored, or null (internal/native store get)"},
		"fn:store.getOrSet": {setup: `    let h = store.new();
    store.set(h, "a", 1);`, probes: []string{`store.getOrSet(h, "a", 2)`, `store.getOrSet(h, "b", "x")`}, dynamic: "returns the existing or newly stored value, which can be any value (internal/native store getOrSet)"},
		"fn:store.has": {setup: `    let h = store.new();
    store.set(h, "a", 1);`, probes: []string{`store.has(h, "a")`, `store.has(h, "b")`}},
		"fn:store.incr": {setup: `    let h = store.new();`, probes: []string{`store.incr(h, "n", 2)`}},
		"fn:store.keys": {setup: `    let h = store.new();
    store.set(h, "a", 1);
    store.set(h, 2, 1);`, probes: []string{`store.keys(h)`}},
		"fn:store.len": {setup: `    let h = store.new();`, probes: []string{`store.len(h)`}},
		"fn:store.new": {probes: []string{`store.new()`}, dynamic: "always a native Store handle, but its kind name collides with the store.Store class: declaring Store types the handle as the class and TestCatalogClassMethodsExistOnConstructedValues then expects class methods on it"},
		"fn:store.set": {setup: `    let h = store.new();`, probes: []string{`store.set(h, "a", 1)`}},
		"fn:store.values": {setup: `    let h = store.new();
    store.set(h, "a", 1);
    store.set(h, "b", "x");`, probes: []string{`store.values(h)`}},
		"method:store.Store.clear": {setup: `    let st = store.Store();`, probes: []string{`st.clear()`}},
		"method:store.Store.set":   {setup: `    let st = store.Store();`, probes: []string{`st.set("a", 1)`}},

		"fn:resources_native.exists": {setup: auditDFiles + `
    string root = resources_native.root(d);`, probes: []string{`resources_native.exists(root, "a.txt", "explicit")`, `resources_native.exists(root, "missing.txt", "explicit")`}},
		"fn:resources_native.path": {setup: auditDFiles + `
    string root = resources_native.root(d);`, probes: []string{`resources_native.path(root, "a.txt", "explicit")`}},
		"fn:resources_native.root": {setup: auditDFiles, probes: []string{`resources_native.root(d)`}},

		"fn:smtp.message": {probes: []string{`smtp.message({"from": "a@example.com", "to": ["b@example.com"], "subject": "s", "text": "t"})`}},
		"fn:smtp.send":    {reviewed: "delivers through an SMTP server and returns {ok, recipients} (internal/evaluator/smtp.go smtpSendBuiltin); needs an SMTP server"},

		"fn:transformers.pool": {uses: []string{"ndarray"}, setup: `    let hidden = ndarray.ones([1, 2, 3]);
    let mask = ndarray.ones([1, 2]);`, probes: []string{`transformers.pool(hidden, mask)`, `transformers.pool(hidden, mask, {"pooling": "max", "normalize": false})`}},
		"fn:transformers.tokenize": {setup: auditDTokenizer, probes: []string{`transformers.tokenize(tok, ["hello world", "hello"])`, `transformers.tokenize(tok, ["hello"], {"maxLength": 8, "padding": "max_length"})`}},

		"fn:onnx.session":                 {reviewed: "returns an onnx.Session instance or raises; needs --allow-onnx, the ONNX Runtime library and a model file (internal/evaluator/eval_onnx.go onnxSession)"},
		"method:onnx.Session.close":       {reviewed: "releases the session, returns null (internal/evaluator/eval_onnx.go onnxSessionClass close); needs a loaded model"},
		"method:onnx.Session.inputNames":  {reviewed: "returns the model's input names as a list of strings (internal/evaluator/eval_onnx.go onnxSessionClass inputnames, onnxStringList); needs a loaded model"},
		"method:onnx.Session.outputNames": {reviewed: "returns the model's output names as a list of strings (internal/evaluator/eval_onnx.go onnxSessionClass outputnames, onnxStringList); needs a loaded model"},
		"method:onnx.Session.run":         {reviewed: "returns a dict mapping each output name to a float64 ndarray (internal/evaluator/eval_onnx.go onnxSessionClass run); needs a loaded model"},

		"fn:ext.call":            {reviewed: "returns the extension's decoded reply (internal/evaluator/ext.go extCallInternal); needs a running extension", dynamic: "the value the extension function returns"},
		"fn:ext.callWithOptions": {reviewed: "returns the extension's decoded reply (internal/evaluator/ext.go extCallWithOptions, extCallInternal); needs a running extension", dynamic: "the value the extension function returns"},
		"fn:ext.close":           {reviewed: "closes the connection, returns null (internal/evaluator/ext.go extClose); needs a running extension"},
		"fn:ext.connect":         {reviewed: "returns native.ExtensionHandle after a handshake or raises (internal/evaluator/ext.go extConnect, registerExtHandle); needs an extension server"},
		"fn:ext.functions":       {reviewed: "returns the extension's function names as a sorted list of strings (internal/evaluator/ext.go extBuiltins functions); needs a running extension"},
		"fn:ext.load":            {reviewed: "starts a registered extension and returns native.ExtensionHandle or raises (internal/evaluator/ext.go extLoad, registerExtHandle); needs an installed extension"},

		"fn:amqp.ack":             {reviewed: "acks a delivery, returns null (internal/evaluator/eval_messaging.go amqpAck); needs a broker"},
		"fn:amqp.channel":         {reviewed: "returns native.AMQPChannelHandle (internal/evaluator/eval_messaging.go amqpChannel); needs a broker"},
		"fn:amqp.close":           {reviewed: "closes a connection or channel, returns null (internal/evaluator/eval_messaging.go amqpClose); needs a broker"},
		"fn:amqp.declareExchange": {reviewed: "returns null (internal/evaluator/eval_messaging.go amqpDeclareExchange); needs a broker"},
		"fn:amqp.declareQueue":    {reviewed: "returns {name, messages, consumers} (internal/evaluator/eval_messaging.go amqpDeclareQueue); needs a broker"},
		"fn:amqp.dial":            {reviewed: "returns native.AMQPConnectionHandle or raises (internal/evaluator/eval_messaging.go amqpDial); needs a broker"},
		"fn:amqp.nack":            {reviewed: "nacks a delivery with requeue, returns null (internal/evaluator/eval_messaging.go amqpNack); live in tests/stdlib/messaging_nack_live_test.gb"},
		"fn:amqp.get":             {reviewed: "returns a delivery dict, or null when the queue is empty (internal/evaluator/eval_messaging.go amqpGet); needs a broker"},
		"fn:amqp.publish":         {reviewed: "returns null (internal/evaluator/eval_messaging.go amqpPublish); needs a broker"},
		"fn:amqp.queueBind":       {reviewed: "returns null (internal/evaluator/eval_messaging.go amqpQueueBind); needs a broker"},
		"fn:kafka.close":          {reviewed: "closes a writer or reader, returns null (internal/evaluator/eval_messaging.go kafkaClose); needs a broker"},
		"fn:kafka.commit":         {reviewed: "returns null (internal/evaluator/eval_messaging.go kafkaCommit); needs a broker"},
		"fn:kafka.read":           {reviewed: "returns a record dict, or null on timeout (internal/evaluator/eval_messaging.go kafkaRead); needs a broker"},
		"fn:kafka.reader":         {reviewed: "returns native.KafkaReaderHandle or raises (internal/evaluator/eval_messaging.go kafkaReader); needs a broker"},
		"fn:kafka.write":          {reviewed: "returns null (internal/evaluator/eval_messaging.go kafkaWrite); needs a broker"},
		"fn:kafka.writer":         {reviewed: "returns native.KafkaWriterHandle or raises (internal/evaluator/eval_messaging.go kafkaWriter); needs a broker"},

		"method:messaging.MessageQueue.nack":                  {reviewed: "interface default raising NotSupportedError (stdlib/messaging/contract.gb MessageQueue); parity in messaging_nack_parity_test.go"},
		"method:messaging.ManagedMessageQueue.consumeUntil":   {reviewed: "interface method declared void (stdlib/messaging/contract.gb ManagedMessageQueue; stdlib/messaging/sqs.gb consumeUntil); needs a broker"},
		"method:messaging.ManagedMessageTopic.subscribeUntil": {reviewed: "interface method declared void (stdlib/messaging/contract.gb ManagedMessageTopic; stdlib/messaging/sns.gb subscribeUntil); needs a broker"},
	})

	registerCatalogAudit(map[string]catalogAuditEntry{
		"method:llm.Conversation.run":                {setup: auditDFake, probes: []string{`llm.conversation(f).run("hello")`, `llm.conversation(f).run([{"role": "user", "content": "hi"}], {"maxTurns": 2})`}},
		"method:llm.FakeClient.analyzeImage":         {reviewed: "declared dict<string, any> but always throws LlmError not scripted (stdlib/llm/scripted.gb FakeClient.analyzeImage)"},
		"method:llm.FakeClient.chat":                 {setup: auditDFake, probes: []string{`f.chat([{"role": "user", "content": "x"}], {})`}},
		"method:llm.FakeClient.chatStream":           {setup: auditDFake, probes: []string{`f.chatStream([{"role": "user", "content": "x"}], {}, func(string t): void {})`}},
		"method:llm.FakeClient.embed":                {reviewed: "declared dict<string, any> but always throws LlmError not scripted (stdlib/llm/scripted.gb FakeClient.embed)"},
		"method:llm.FakeClient.generateImage":        {reviewed: "declared dict<string, any> but always throws LlmError not scripted (stdlib/llm/scripted.gb FakeClient.generateImage)"},
		"method:llm.FakeClient.remaining":            {setup: auditDFake, probes: []string{`f.remaining()`}},
		"method:llm.azure.AzureClient.analyzeImage":  {reviewed: "declared dict<string, any> (stdlib/llm/openai.gb OpenaiClient, inherited by stdlib/llm/azure.gb AzureClient analyzeImage); calls the Azure OpenAI API"},
		"method:llm.azure.AzureClient.chat":          {reviewed: "declared dict<string, any> (stdlib/llm/openai.gb OpenaiClient, inherited by stdlib/llm/azure.gb AzureClient chat); calls the Azure OpenAI API"},
		"method:llm.azure.AzureClient.chatStream":    {reviewed: "declared dict<string, any> (stdlib/llm/openai.gb OpenaiClient, inherited by stdlib/llm/azure.gb AzureClient chatStream); calls the Azure OpenAI API"},
		"method:llm.azure.AzureClient.embed":         {reviewed: "declared dict<string, any> (stdlib/llm/openai.gb OpenaiClient, inherited by stdlib/llm/azure.gb AzureClient embed); calls the Azure OpenAI API"},
		"method:llm.azure.AzureClient.embedBatch":    {reviewed: "declared dict<string, any> (stdlib/llm/openai.gb OpenaiClient, inherited by stdlib/llm/azure.gb AzureClient embedBatch); calls the Azure OpenAI API"},
		"method:llm.azure.AzureClient.generateImage": {reviewed: "declared dict<string, any> (stdlib/llm/openai.gb OpenaiClient, inherited by stdlib/llm/azure.gb AzureClient generateImage); calls the Azure OpenAI API"},
		"method:llm.azure.AzureClient.get":           {reviewed: "declared dict<string, any> (stdlib/llm/openai.gb OpenaiClient, inherited by stdlib/llm/azure.gb AzureClient get); calls the Azure OpenAI API"},
		"method:llm.azure.AzureClient.models":        {reviewed: "declared list<dict<string, any>> (stdlib/llm/openai.gb OpenaiClient, inherited by stdlib/llm/azure.gb AzureClient models); calls the Azure OpenAI API"},
		"method:llm.azure.AzureClient.post":          {reviewed: "declared dict<string, any> (stdlib/llm/openai.gb OpenaiClient, inherited by stdlib/llm/azure.gb AzureClient post); calls the Azure OpenAI API"},

		"method:mcp.Client.callTool":          {setup: auditDMcp, probes: []string{`c.callTool("greet", {"who": "ada"})`, `c.callTool("greet", {"who": "ada"}, {"onProgress": func(dict<string, any> n): void {}})`}},
		"method:mcp.Client.close":             {setup: auditDMcp, probes: []string{`c.close()`}},
		"method:mcp.Client.getPrompt":         {setup: auditDMcp, probes: []string{`c.getPrompt("topic", {"name": "x"})`}},
		"method:mcp.Client.llmTools":          {setup: auditDMcp, probes: []string{`c.llmTools()`}},
		"method:mcp.Client.prompts":           {setup: auditDMcp, probes: []string{`c.prompts()`}},
		"method:mcp.Client.readResource":      {setup: auditDMcp, probes: []string{`c.readResource("mem://a")`, `c.readResource("mem://x/7")`}},
		"method:mcp.Client.request":           {setup: auditDMcp, probes: []string{`c.request("tools/list")`}},
		"method:mcp.Client.resourceTemplates": {setup: auditDMcp, probes: []string{`c.resourceTemplates()`}},
		"method:mcp.Client.resources":         {setup: auditDMcp, probes: []string{`c.resources()`}},
		"method:mcp.Client.tools":             {setup: auditDMcp, probes: []string{`c.tools()`}},
		"method:mcp.Context.cancelled":        {setup: `    let ctx = mcp.Context({}, null, -1);`, probes: []string{`ctx.cancelled()`}},
		"method:mcp.Context.log": {setup: `    list<dict<string, any>> sent = [];
    let ctx = mcp.Context({}, func(dict<string, any> n): void { sent.push(n); }, 0);`, probes: []string{`ctx.log("info", "x")`, `ctx.log("error", {"k": 1}, "audit")`}},
		"method:mcp.Context.progress": {setup: `    list<dict<string, any>> sent = [];
    let ctx = mcp.Context({"progressToken": "t"}, func(dict<string, any> n): void { sent.push(n); }, -1);`, probes: []string{`ctx.progress(1)`, `ctx.progress(2.5f, 10, "half")`}},
		"method:mcp.Server.capabilities": {setup: auditDMcp, probes: []string{`s.capabilities()`}},
		"method:mcp.Server.handle":       {setup: auditDMcp, probes: []string{`s.handle({"jsonrpc": "2.0", "id": 1, "method": "tools/list"})`, `s.handle({"jsonrpc": "2.0", "method": "notifications/initialized"})`}},
		"method:mcp.Server.httpHandler":  {setup: auditDMcp, probes: []string{`s.httpHandler()`}},
		"method:mcp.Server.prompt": {setup: auditDMcp + `
    func other(string a): string { return a; }`, probes: []string{`s.prompt(other)`}},
		"method:mcp.Server.resource":         {setup: auditDMcp, probes: []string{`s.resource("mem://b", func(): string { return "B"; })`}},
		"method:mcp.Server.resourceTemplate": {setup: auditDMcp, probes: []string{`s.resourceTemplate("mem://y/{id}", func(string id): string { return id; })`}},
		"method:mcp.Server.serveHttp":        {reviewed: "declared void; serves Streamable HTTP until the process stops (stdlib/mcp/server.gb Server.serveHttp); not probed because it never returns"},
		"method:mcp.Server.serveStdio":       {reviewed: "declared void; serves stdin/stdout until stdin closes (stdlib/mcp/server.gb Server.serveStdio); not probed because it takes over the process streams"},
		"method:mcp.Server.tool": {setup: auditDMcp + `
    func shout(string text): string { return text.upper(); }`, probes: []string{`s.tool(shout, {"description": "Shouts."})`}},
		"method:mcp.Session.cancel":        {setup: `    let sess = mcp.Session();`, probes: []string{`sess.cancel(1)`}},
		"method:mcp.Session.initialized":   {setup: `    let sess = mcp.Session();`, probes: []string{`sess.initialized()`}},
		"method:mcp.Session.legacyVersion": {setup: `    let sess = mcp.Session();`, probes: []string{`sess.legacyVersion()`}},
		"method:mcp.Session.takeCancelled": {setup: `    let sess = mcp.Session();
    sess.cancel(1);`, probes: []string{`sess.takeCancelled(1)`, `sess.takeCancelled(2)`}},
		"method:mcp.ToolResult.toDict": {probes: []string{`mcp.result([mcp.text("x")]).toDict()`}},
	})
}
