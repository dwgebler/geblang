package bytecode_test

// auditThen runs expr after setup, then cleanup, and probes the saved value so the resources it used are closed first.
func auditThen(setup, expr, cleanup string) catalogAuditEntry {
	return catalogAuditEntry{setup: setup + "\n    let zzgot = " + expr + ";\n    " + cleanup, probes: []string{"zzgot"}}
}

const auditDBSetup = `let conn = db.open("sqlite", ":memory:");
    db.exec(conn, "create table t(id integer primary key, name text)");
    db.exec(conn, "insert into t(name) values (?), (?)", "a", "b");`

const auditRowClass = "class ZzRow { int id; string name; }"

const auditDBConnSetup = `let conn = db.connect("sqlite::memory:");
    conn.exec("create table t(id integer primary key, name text)");
    conn.exec("insert into t(name) values (?), (?)", "a", "b");`

const auditHTTPServer = `let server = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
        return {"status": 200, "body": "line\n{\"a\": 1}\n", "headers": {"Content-Type": "application/json", "Set-Cookie": ["a=1", "b=2"]}};
    });
    let base = "http://" + http.serverAddr(server) + "/";`

const auditSSEServer = `let server = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
        return {"status": 200, "body": "event: ping\ndata: 1\nid: 7\n\n", "headers": {"Content-Type": "text/event-stream"}};
    });
    let stream = http.requestStream({"url": "http://" + http.serverAddr(server) + "/"});`

const auditDeadURL = `let zzl = net.listenTcp("127.0.0.1:0");
    let dead = "http://" + net.localAddr(zzl) + "/";
    net.close(zzl);`

const auditRequest = `let rq = http.Request({"method": "POST", "path": "/a", "query": "n=5&b=true&m=1&m=2&x=zz", "remoteAddr": "10.0.0.9:5", "body": "{\"x\": 1}", "headers": {"Content-Type": "application/json", "Cookie": "s=1", "X-A": ["1", "2"]}, "params": {"id": "7"}});`

const auditPNG = `let png = bytes.fromBase64("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==");`

const auditWSServer = `let server = http.listen("127.0.0.1:0", func(dict<string, any> request): dict<string, any> {
        return websocket.upgrade(func(websocket.WebSocketHandle conn): void {
            websocket.sendText(conn, websocket.readText(conn));
            websocket.sendBytes(conn, websocket.readBytes(conn));
        });
    });
    let ws = websocket.connect("ws://" + http.serverAddr(server) + "/");`

func withUses(uses []string, entry catalogAuditEntry) catalogAuditEntry {
	entry.uses = uses
	return entry
}

func auditBrowser(note string) catalogAuditEntry {
	return catalogAuditEntry{reviewed: note + " (internal/evaluator/eval_browser_page.go; needs a launched Chrome and --allow-browser, so it cannot run offline)"}
}

func auditBrowserHandle(note string) catalogAuditEntry {
	return catalogAuditEntry{reviewed: note + " (internal/evaluator/eval_browser.go; needs a launched Chrome and --allow-browser, so it cannot run offline)"}
}

func init() {
	registerCatalogAudit(map[string]catalogAuditEntry{
		// db functional surface
		"fn:db.open": auditThen("", `db.open("sqlite", ":memory:")`, "db.close(zzgot);"),
		"fn:db.connect": {setup: `let a = db.connect("sqlite", ":memory:");
    let b = db.connect("sqlite::memory:");
    let c = db.connect({"driver": "sqlite", "dsn": ":memory:"});
    let got = [a, b, c];
    a.close(); b.close(); c.close();`, probes: []string{"got[0]", "got[1]", "got[2]"}},
		"fn:db.exec":      auditThen(auditDBSetup, `db.exec(conn, "insert into t(name) values (?)", "c")`, "db.close(conn);"),
		"fn:db.driver":    {setup: auditDBSetup + "\n    let obj = db.connect(\"sqlite\", \":memory:\");\n    defer obj.close();\n    defer db.close(conn);", probes: []string{"db.driver(conn)", "db.driver(obj)"}},
		"fn:db.query":     auditThen(auditDBSetup, `db.query(conn, "select * from t where id > ?", 0)`, "db.close(conn);"),
		"fn:db.prepare":   auditThen(auditDBSetup, `db.prepare(conn, "select * from t")`, "db.stmtClose(zzgot); db.close(conn);"),
		"fn:db.begin":     auditThen(auditDBSetup, `db.begin(conn, 1000, {"isolation": "serializable"})`, "db.rollback(zzgot); db.close(conn);"),
		"fn:db.commit":    {setup: auditDBSetup + "\n    let tx = db.begin(conn);", probes: []string{"db.commit(tx); db.close(conn)"}},
		"fn:db.rollback":  {setup: auditDBSetup + "\n    let tx = db.begin(conn);", probes: []string{"db.rollback(tx); db.close(conn)"}},
		"fn:db.configure": {setup: auditDBSetup, probes: []string{`db.configure(conn, {"maxOpenConns": 2}); db.close(conn)`}},
		"fn:db.stats":     auditThen(auditDBSetup, "db.stats(conn)", "db.close(conn);"),
		"fn:db.optimize":  {setup: auditDBSetup, probes: []string{"db.optimize(conn); db.close(conn)"}},
		"fn:db.close":     {setup: auditDBSetup, probes: []string{"db.close(conn)"}},
		"fn:db.migrate":   auditThen(auditDBSetup, `db.migrate(conn, [{"id": "1", "sql": "create table m(x int)"}])`, "db.close(conn);"),
		"fn:db.stmtExec":  auditThen(auditDBSetup+"\n    let st = db.prepare(conn, \"update t set name = ? where id = ?\");", `db.stmtExec(st, "z", 1)`, "db.stmtClose(st); db.close(conn);"),
		"fn:db.stmtQuery": auditThen(auditDBSetup+"\n    let st = db.prepare(conn, \"select * from t where id = ?\");", `db.stmtQuery(st, 1)`, "db.stmtClose(st); db.close(conn);"),
		"fn:db.stmtClose": {setup: auditDBSetup + "\n    let st = db.prepare(conn, \"select 1\");", probes: []string{"db.stmtClose(st); db.close(conn)"}},
		"fn:db.txExec":    auditThen(auditDBSetup+"\n    let tx = db.begin(conn);", `db.txExec(tx, "insert into t(name) values (?)", "c")`, "db.commit(tx); db.close(conn);"),
		"fn:db.txQuery":   auditThen(auditDBSetup+"\n    let tx = db.begin(conn);", `db.txQuery(tx, "select * from t where id = ?", 1)`, "db.commit(tx); db.close(conn);"),

		// db.Connection
		"method:db.Connection.driver":           auditThen(auditDBConnSetup, "conn.driver()", "conn.close();"),
		"method:db.Connection.exec":             auditThen(auditDBConnSetup, `conn.exec("insert into t(name) values (?)", "c")`, "conn.close();"),
		"method:db.Connection.execWithTimeout":  auditThen(auditDBConnSetup, `conn.execWithTimeout(1000, "insert into t(name) values (?)", "c")`, "conn.close();"),
		"method:db.Connection.query":            auditThen(auditDBConnSetup, `conn.query("select * from t")`, "zzgot.close(); conn.close();"),
		"method:db.Connection.queryWithTimeout": auditThen(auditDBConnSetup, `conn.queryWithTimeout(1000, "select * from t")`, "zzgot.close(); conn.close();"),
		"method:db.Connection.queryOne": {decls: auditRowClass, setup: auditDBConnSetup + `
    let got = [conn.queryOne("select * from t where id = ?", 1), conn.queryOne("select * from t where id = ?", 9), conn.queryOne(ZzRow, "select * from t where id = ?", 2)];
    conn.close();`, probes: []string{"got[0]", "got[1]", "got[2]"}, dynamic: "a dict<string, any> row, null when no row matches, or an instance of the class passed as the leading argument"},
		"method:db.Connection.begin":     auditThen(auditDBConnSetup, `conn.begin(1000, {"isolation": "readCommitted"})`, "zzgot.rollback(); conn.close();"),
		"method:db.Connection.prepare":   auditThen(auditDBConnSetup, `conn.prepare("select * from t")`, "zzgot.close(); conn.close();"),
		"method:db.Connection.configure": {setup: auditDBConnSetup, probes: []string{`conn.configure({"maxOpenConns": 2}); conn.close()`}},
		"method:db.Connection.stats":     auditThen(auditDBConnSetup, "conn.stats()", "conn.close();"),
		"method:db.Connection.optimize":  {setup: auditDBConnSetup, probes: []string{"conn.optimize(); conn.close()"}},
		"method:db.Connection.migrate":   auditThen(auditDBConnSetup, `conn.migrate([{"id": "1", "sql": "create table m(x int)"}])`, "conn.close();"),
		"method:db.Connection.close":     {setup: auditDBConnSetup, probes: []string{"conn.close()"}},

		// db.Transaction
		"method:db.Transaction.exec":  auditThen(auditDBConnSetup+"\n    let tx = conn.begin();", `tx.exec("insert into t(name) values (?)", "c")`, "tx.commit(); conn.close();"),
		"method:db.Transaction.query": auditThen(auditDBConnSetup+"\n    let tx = conn.begin();", `tx.query("select * from t")`, "zzgot.close(); tx.commit(); conn.close();"),
		"method:db.Transaction.queryOne": {decls: auditRowClass, setup: auditDBConnSetup + `
    let tx = conn.begin();
    let got = [tx.queryOne("select * from t where id = ?", 1), tx.queryOne("select * from t where id = ?", 9), tx.queryOne(ZzRow, "select * from t where id = ?", 2)];
    tx.commit();
    conn.close();`, probes: []string{"got[0]", "got[1]", "got[2]"}, dynamic: "a dict<string, any> row, null when no row matches, or an instance of the class passed as the leading argument"},
		"method:db.Transaction.commit":   {setup: auditDBConnSetup + "\n    let tx = conn.begin();", probes: []string{"tx.commit(); conn.close()"}},
		"method:db.Transaction.rollback": {setup: auditDBConnSetup + "\n    let tx = conn.begin();", probes: []string{"tx.rollback(); conn.close()"}},

		// db.Statement
		"method:db.Statement.exec":  auditThen(auditDBConnSetup+"\n    let st = conn.prepare(\"update t set name = ? where id = ?\");", `st.exec("z", 1)`, "st.close(); conn.close();"),
		"method:db.Statement.query": auditThen(auditDBConnSetup+"\n    let st = conn.prepare(\"select * from t where id = ?\");", "st.query(1)", "zzgot.close(); st.close(); conn.close();"),
		"method:db.Statement.queryOne": {decls: auditRowClass, setup: auditDBConnSetup + `
    let st = conn.prepare("select * from t where id = ?");
    let got = [st.queryOne(1), st.queryOne(9), st.queryOne(ZzRow, 2)];
    st.close();
    conn.close();`, probes: []string{"got[0]", "got[1]", "got[2]"}, dynamic: "a dict<string, any> row, null when no row matches, or an instance of the class passed as the leading argument"},
		"method:db.Statement.close": {setup: auditDBConnSetup + "\n    let st = conn.prepare(\"select 1\");", probes: []string{"st.close(); conn.close()"}},

		// db.Rows
		"method:db.Rows.next": {setup: auditDBConnSetup + `
    let rows = conn.query("select * from t");
    let got = [rows.next(), rows.next(), rows.next()];
    conn.close();`, probes: []string{"got[0]", "got[2]"}},
		"method:db.Rows.row": {decls: auditRowClass, setup: auditDBConnSetup + `
    let rows = conn.query("select * from t");
    let before = rows.row();
    rows.next();
    let first = rows.row();
    rows.close();
    let view = conn.query("select * from t").as(ZzRow);
    view.next();
    let mapped = view.row();
    view.close();
    conn.close();`, probes: []string{"before", "first", "mapped"}, dynamic: "a dict<string, any> row, an instance of the target class on a Rows.as view, or null before the first next() and once exhausted"},
		"method:db.Rows.columns": auditThen(auditDBConnSetup, `conn.query("select * from t").columns()`, "conn.close();"),
		"method:db.Rows.close":   {setup: auditDBConnSetup + "\n    let rows = conn.query(\"select * from t\");", probes: []string{"rows.close(); conn.close()"}},
		"method:db.Rows.all": {decls: auditRowClass, setup: auditDBConnSetup + `
    let got = [conn.query("select * from t").all(), conn.query("select * from t").as(ZzRow).all()];
    conn.close();`, probes: []string{"got[0]", "got[1]"}, dynamic: "dict<string, any> rows, or instances of the target class on a Rows.as view"},
		"method:db.Rows.toList": {decls: auditRowClass, setup: auditDBConnSetup + `
    let got = [conn.query("select * from t").toList(), conn.query("select * from t").as(ZzRow).toList()];
    conn.close();`, probes: []string{"got[0]", "got[1]"}, dynamic: "dict<string, any> rows, or instances of the target class on a Rows.as view"},
		"method:db.Rows.length":  auditThen(auditDBConnSetup, `conn.query("select * from t").length()`, "conn.close();"),
		"method:db.Rows.isEmpty": auditThen(auditDBConnSetup, `conn.query("select * from t where id = 9").isEmpty()`, "conn.close();"),
		"method:db.Rows.get": {decls: auditRowClass, setup: auditDBConnSetup + `
    let got = [conn.query("select * from t").get(1), conn.query("select * from t").get(5), conn.query("select * from t").as(ZzRow).get(0)];
    conn.close();`, probes: []string{"got[0]", "got[1]", "got[2]"}, dynamic: "a dict<string, any> row, an instance of the target class on a Rows.as view, or null past the end"},
		"method:db.Rows.first": {decls: auditRowClass, setup: auditDBConnSetup + `
    let got = [conn.query("select * from t").first(), conn.query("select * from t where id = 9").first(), conn.query("select * from t").as(ZzRow).first()];
    conn.close();`, probes: []string{"got[0]", "got[1]", "got[2]"}, dynamic: "a dict<string, any> row, an instance of the target class on a Rows.as view, or null when there is no row"},
		"method:db.Rows.as": {decls: auditRowClass, setup: auditDBConnSetup + `
    let got = conn.query("select * from t").as(ZzRow);
    got.close();
    conn.close();`, probes: []string{"got"}},
		"method:db.Rows.mapTo": {decls: auditRowClass, setup: auditDBConnSetup + `
    let got = conn.query("select * from t").mapTo(ZzRow);
    conn.close();`, probes: []string{"got"}, dynamic: "instances of the class passed as target"},

		// http server handles
		"fn:http.listen":      auditThen("", `http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> { return {"status": 204}; })`, "http.close(zzgot);"),
		"fn:http.serve":       {reviewed: "void: blocks serving until the process stops, so it cannot return inside a probe (internal/evaluator/eval_http_server.go httpServe)"},
		"fn:http.close":       {setup: auditHTTPServer, probes: []string{"http.close(server)"}},
		"fn:http.shutdown":    {setup: auditHTTPServer, probes: []string{"http.shutdown(server, 1000)"}},
		"fn:http.wait":        {setup: auditHTTPServer + "\n    http.close(server);", probes: []string{"http.wait(server)"}},
		"fn:http.serverAddr":  auditThen(auditHTTPServer, "http.serverAddr(server)", "http.close(server);"),
		"fn:http.serverStats": auditThen(auditHTTPServer, "http.serverStats(server)", "http.close(server);"),
		"fn:http.serverCert": {setup: `let plain = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> { return {"status": 204}; });
    let secure = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> { return {"status": 204}; }, {"tls": {"selfSigned": true}});
    let got = [http.serverCert(plain), http.serverCert(secure)];
    http.close(plain);
    http.close(secure);`, probes: []string{"got[0]", "got[1]"}},
		"fn:http.stream":      {probes: []string{"http.stream(func(http.StreamHandle s): void { http.streamWrite(s, \"x\"); })"}},
		"fn:http.streamWrite": {reviewed: "void; needs the StreamHandle that only exists inside a server's http.stream handler (internal/evaluator/eval_http_client.go httpStreamWrite), exercised by tests/stdlib/http_stream_write_timeout_test.gb"},
		"fn:http.streamFlush": {reviewed: "void; needs the StreamHandle that only exists inside a server's http.stream handler (internal/evaluator/eval_http_client.go httpStreamFlush), exercised by tests/stdlib/http_stream_write_timeout_test.gb"},
		"fn:http.streamClose": {reviewed: "void; needs the StreamHandle that only exists inside a server's http.stream handler (internal/evaluator/eval_http_client.go httpStreamClose)"},

		// http client functions
		"fn:http.get":                auditThen(auditHTTPServer, `http.get(base, {"X-A": "1"})`, "http.close(server);"),
		"fn:http.post":               auditThen(auditHTTPServer, `http.post(base, "x" as bytes, {"X-A": "1"})`, "http.close(server);"),
		"fn:http.postJson":           auditThen(auditHTTPServer, `http.postJson(base, {"a": 1})`, "http.close(server);"),
		"fn:http.requestWithOptions": auditThen(auditHTTPServer, `http.requestWithOptions({"method": "GET", "url": base})`, "http.close(server);"),
		"fn:http.requestStream":      auditThen(auditHTTPServer, `http.requestStream({"url": base})`, "zzgot.close(); http.close(server);"),
		"fn:http.request":            {setup: auditHTTPServer, probes: []string{`http.request("http://127.0.0.1/")`, `http.request("GET", base, "")`, `http.request("POST", base, "x", {"X-A": "1"})`}},
		"fn:http.build":              {probes: []string{`http.build("http://127.0.0.1/")`}},
		"fn:http.newClient":          {probes: []string{`http.newClient({"timeoutMs": 1000})`, "http.newClient()"}},
		"fn:http.newCookieJar":       {probes: []string{"http.newCookieJar()"}},
		"fn:http.fetchAll":           auditThen(auditHTTPServer, `http.fetchAll([{"url": base}, http.build(base)], {"limit": 1})`, "await zzgot; http.close(server);"),
		"fn:http.getAll":             auditThen(auditHTTPServer, "http.getAll([base])", "await zzgot; http.close(server);"),
		"fn:http.fetchStream":        auditThen(auditHTTPServer, `http.fetchStream([{"url": base}])`, "zzgot.next(); http.close(server);"),
		"fn:http.parseJson":          {probes: []string{`http.parseJson(http.response("{\"a\": [1]}"))`, `http.parseJson(http.response("3"))`}, dynamic: "the decoded JSON value of the body, any JSON shape"},
		"fn:http.jsonResponse":       {probes: []string{`http.jsonResponse({"a": 1}, 201)`}},
		"fn:http.response":           {probes: []string{`http.response("x", 201, {"X-A": "1"})`, `http.response({"status": 201, "body": "x"})`}},
		"fn:http.redirect":           {probes: []string{`http.redirect("/next", 301)`}},

		// http.FetchStream
		"method:http.FetchStream.next": {setup: auditHTTPServer + `
    let fs = http.fetchStream([{"url": base}]);
    let got = [fs.next(), fs.next()];
    http.close(server);`, probes: []string{"got[0]", "got[1]"}},
		"method:http.FetchStream.nextAsync": {setup: auditHTTPServer + `
    let fs = http.fetchStream([{"url": base}]);
    let task = fs.nextAsync();
    await task;
    http.close(server);`, probes: []string{"task"}},
		"method:http.FetchStream.remaining": auditThen(auditHTTPServer+"\n    let fs = http.fetchStream([{\"url\": base}]);", "fs.remaining()", "fs.next(); http.close(server);"),
		"method:http.FetchStream.done":      auditThen(auditHTTPServer+"\n    let fs = http.fetchStream([{\"url\": base}]);\n    fs.next();", "fs.done()", "http.close(server);"),

		// http.StreamResponse
		"method:http.StreamResponse.read": {setup: auditHTTPServer + `
    let s = http.requestStream({"url": base});
    let got = [s.read(), s.read(), s.read()];
    s.close();
    http.close(server);`, probes: []string{"got[0]", "got[2]"}},
		"method:http.StreamResponse.nextEvent": {setup: auditSSEServer + `
    let got = [stream.nextEvent(), stream.nextEvent()];
    stream.close();
    http.close(server);`, probes: []string{"got[0]", "got[1]"}},
		"method:http.StreamResponse.nextAwsEvent": {setup: auditSSEServer + `
    stream.close();
    let got = stream.nextAwsEvent();
    http.close(server);`, probes: []string{"got"}, reviewed: "the non-null arm is {headers: dict, payload: bytes} (internal/evaluator/eval_http_request_stream.go nextawsevent), exercised by tests/stdlib/http_stream_events_test.gb"},
		"method:http.StreamResponse.status":       auditThen(auditHTTPServer+"\n    let s = http.requestStream({\"url\": base});", "s.status()", "s.close(); http.close(server);"),
		"method:http.StreamResponse.headers":      auditThen(auditHTTPServer+"\n    let s = http.requestStream({\"url\": base});", "s.headers()", "s.close(); http.close(server);"),
		"method:http.StreamResponse.headerValues": auditThen(auditHTTPServer+"\n    let s = http.requestStream({\"url\": base});", `s.headerValues("Set-Cookie")`, "s.close(); http.close(server);"),
		"method:http.StreamResponse.done":         auditThen(auditHTTPServer+"\n    let s = http.requestStream({\"url\": base});", "s.done()", "s.close(); http.close(server);"),
		"method:http.StreamResponse.close":        {setup: auditHTTPServer + "\n    let s = http.requestStream({\"url\": base});", probes: []string{"s.close(); http.close(server)"}},

		// http.Request
		"method:http.Request.header":          {setup: auditRequest, probes: []string{`rq.header("x-a")`, `rq.header("missing")`}},
		"method:http.Request.headerValues":    {setup: auditRequest, probes: []string{`rq.headerValues("x-a")`}},
		"method:http.Request.json":            {setup: auditRequest, probes: []string{"rq.json()"}, dynamic: "the decoded JSON value of the body, any JSON shape"},
		"method:http.Request.bodyText":        {setup: auditRequest, probes: []string{"rq.bodyText()"}},
		"method:http.Request.bodyBytes":       {setup: auditRequest, probes: []string{"rq.bodyBytes()"}},
		"method:http.Request.text":            {setup: auditRequest, probes: []string{"rq.text()"}},
		"method:http.Request.scheme":          {setup: auditRequest, probes: []string{"rq.scheme()"}},
		"method:http.Request.isSecure":        {setup: auditRequest, probes: []string{"rq.isSecure()"}},
		"method:http.Request.host":            {setup: auditRequest, probes: []string{"rq.host()"}},
		"method:http.Request.clientIp":        {setup: auditRequest, probes: []string{"rq.clientIp()"}},
		"method:http.Request.viaTrustedProxy": {setup: auditRequest, probes: []string{"rq.viaTrustedProxy()"}},
		"method:http.Request.clientCert":      {setup: auditRequest, probes: []string{"rq.clientCert()"}, reviewed: "the non-null arm is the verified mTLS peer certificate dict the server stores in _clientCert (internal/evaluator/eval_http_server.go nativeRequestClientCert), exercised by tests/stdlib/http_mtls_test.gb"},
		"method:http.Request.isMethod":        {setup: auditRequest, probes: []string{`rq.isMethod("post")`}},
		"method:http.Request.isJson":          {setup: auditRequest, probes: []string{"rq.isJson()"}},
		"method:http.Request.cookie":          {setup: auditRequest, probes: []string{`rq.cookie("s")`, `rq.cookie("missing")`}},
		"method:http.Request.query":           {setup: auditRequest, probes: []string{`rq.query("n")`, `rq.query("missing")`}},
		"method:http.Request.queryInt":        {setup: auditRequest, probes: []string{`rq.queryInt("n")`, `rq.queryInt("x")`}},
		"method:http.Request.queryBool":       {setup: auditRequest, probes: []string{`rq.queryBool("b")`, `rq.queryBool("x")`}},
		"method:http.Request.queryAll":        {setup: auditRequest, probes: []string{`rq.queryAll("m")`}},
		"method:http.Request.routeParam":      {setup: auditRequest, probes: []string{`rq.routeParam("id")`, `rq.routeParam("missing")`}},
		"method:http.Request.routeParams":     {setup: auditRequest, probes: []string{"rq.routeParams()"}},
		"method:http.Request.toDict":          {setup: auditRequest, probes: []string{"rq.toDict()"}},
		"method:http.Request.inspect":         {setup: auditRequest, probes: []string{"rq.inspect()"}},

		// http.Response
		"method:http.Response.withHeader":    {probes: []string{`http.response("x").withHeader("X-A", "1")`}},
		"method:http.Response.withBody":      {probes: []string{`http.response("x").withBody("y")`}},
		"method:http.Response.withStatus":    {probes: []string{`http.response("x").withStatus(404)`}},
		"method:http.Response.status":        {probes: []string{`http.response("x", 201).status()`}},
		"method:http.Response.ok":            {probes: []string{`http.response("x").ok()`}},
		"method:http.Response.isSuccessful":  {probes: []string{`http.response("x").isSuccessful()`}},
		"method:http.Response.isRedirect":    {probes: []string{`http.redirect("/x").isRedirect()`}},
		"method:http.Response.isClientError": {probes: []string{`http.response("x", 400).isClientError()`}},
		"method:http.Response.isServerError": {probes: []string{`http.response("x", 503).isServerError()`}},
		"method:http.Response.isNotFound":    {probes: []string{`http.response("x", 404).isNotFound()`}},
		"method:http.Response.isError": {uses: []string{"net"}, setup: auditDeadURL + `
    let got = await http.getAll([dead]);`, probes: []string{"got[0].isError()", `http.response("x").isError()`}},
		"method:http.Response.error": {uses: []string{"net"}, setup: auditDeadURL + `
    let got = await http.getAll([dead]);`, probes: []string{"got[0].error()", `http.response("x").error()`}},
		"method:http.Response.body":         {probes: []string{`http.response("x").body()`, `http.response("x").withBody(5).body()`}, dynamic: "the raw body field, whatever value the response was built or withBody'd with"},
		"method:http.Response.text":         {probes: []string{`http.response("x").text()`}},
		"method:http.Response.bytes":        {probes: []string{`http.response("x").bytes()`}},
		"method:http.Response.json":         {probes: []string{`http.jsonResponse({"a": [1]}).json()`, `http.jsonResponse([1]).json()`}, dynamic: "the decoded JSON value of the body, any JSON shape"},
		"method:http.Response.header":       {probes: []string{`http.response("x", 200, {"X-A": "1"}).header("x-a")`, `http.response("x").header("x-a")`}},
		"method:http.Response.headers":      {probes: []string{`http.response("x", 200, {"X-A": "1"}).headers()`}},
		"method:http.Response.headerValues": {probes: []string{`http.response("x").withHeader("Set-Cookie", "a=1").withHeader("Set-Cookie", "b=2").headerValues("Set-Cookie")`}},
		"method:http.Response.url":          auditThen(auditHTTPServer, "http.get(base).url()", "http.close(server);"),
		"method:http.Response.toDict":       {probes: []string{`http.response("x").toDict()`}},
		"method:http.Response.inspect":      {probes: []string{`http.response("x").inspect()`}},

		// http.Client
		"method:http.Client.get":              auditThen(auditHTTPServer+"\n    let c = http.newClient();", `c.get(base, {"X-A": "1"})`, "http.close(server);"),
		"method:http.Client.post":             auditThen(auditHTTPServer+"\n    let c = http.newClient();", `c.post(base, "x", {"X-A": "1"})`, "http.close(server);"),
		"method:http.Client.request":          auditThen(auditHTTPServer+"\n    let c = http.newClient();", `c.request({"method": "GET", "url": base})`, "http.close(server);"),
		"method:http.Client.getAsync":         auditThen(auditHTTPServer+"\n    let c = http.newClient();", "c.getAsync(base)", "await zzgot; http.close(server);"),
		"method:http.Client.postAsync":        auditThen(auditHTTPServer+"\n    let c = http.newClient();", `c.postAsync(base, "x")`, "await zzgot; http.close(server);"),
		"method:http.Client.requestAsync":     auditThen(auditHTTPServer+"\n    let c = http.newClient();", `c.requestAsync({"url": base})`, "await zzgot; http.close(server);"),
		"method:http.Client.fetchAll":         auditThen(auditHTTPServer+"\n    let c = http.newClient();", `c.fetchAll([{"url": base}], {"limit": 1})`, "await zzgot; http.close(server);"),
		"method:http.Client.fetchStream":      auditThen(auditHTTPServer+"\n    let c = http.newClient();", `c.fetchStream([{"url": base}])`, "zzgot.next(); http.close(server);"),
		"method:http.Client.setTimeout":       {setup: "let c = http.newClient();", probes: []string{"c.setTimeout(1000)"}},
		"method:http.Client.setBaseUrl":       {setup: "let c = http.newClient();", probes: []string{`c.setBaseUrl("http://127.0.0.1/")`}},
		"method:http.Client.setDefaultHeader": {setup: "let c = http.newClient();", probes: []string{`c.setDefaultHeader("X-A", "1")`}},
		"method:http.Client.attachCookieJar":  {setup: "let c = http.newClient();", probes: []string{"c.attachCookieJar(http.newCookieJar())"}},
		"method:http.Client.cookieJar":        {setup: "let c = http.newClient();", probes: []string{"c.cookieJar()"}},

		// http.Builder
		"method:http.Builder.method":        {setup: `let b = http.build("http://127.0.0.1/");`, probes: []string{`b.method("PUT")`}},
		"method:http.Builder.header":        {setup: `let b = http.build("http://127.0.0.1/");`, probes: []string{`b.header("X-A", "1")`}},
		"method:http.Builder.body":          {setup: `let b = http.build("http://127.0.0.1/");`, probes: []string{`b.body("x")`}},
		"method:http.Builder.timeout":       {setup: `let b = http.build("http://127.0.0.1/");`, probes: []string{"b.timeout(1000)"}},
		"method:http.Builder.withMethod":    {setup: `let b = http.build("http://127.0.0.1/");`, probes: []string{`b.withMethod("PUT")`}},
		"method:http.Builder.withHeader":    {setup: `let b = http.build("http://127.0.0.1/");`, probes: []string{`b.withHeader("X-A", "1")`}},
		"method:http.Builder.withHeaders":   {setup: `let b = http.build("http://127.0.0.1/");`, probes: []string{`b.withHeaders({"X-A": "1"})`}},
		"method:http.Builder.withQuery":     {setup: `let b = http.build("http://127.0.0.1/");`, probes: []string{`b.withQuery("q", "1")`}},
		"method:http.Builder.withBody":      {setup: `let b = http.build("http://127.0.0.1/");`, probes: []string{`b.withBody("x")`}},
		"method:http.Builder.withBodyFile":  {setup: `let b = http.build("http://127.0.0.1/");`, probes: []string{`b.withBodyFile("upload.bin")`}},
		"method:http.Builder.withJson":      {setup: `let b = http.build("http://127.0.0.1/");`, probes: []string{`b.withJson({"a": 1})`}},
		"method:http.Builder.withBearer":    {setup: `let b = http.build("http://127.0.0.1/");`, probes: []string{`b.withBearer("t")`}},
		"method:http.Builder.withBasicAuth": {setup: `let b = http.build("http://127.0.0.1/");`, probes: []string{`b.withBasicAuth("u", "p")`}},
		"method:http.Builder.withTimeout":   {setup: `let b = http.build("http://127.0.0.1/");`, probes: []string{"b.withTimeout(1000)"}},
		"method:http.Builder.send":          auditThen(auditHTTPServer, "http.build(base).send()", "http.close(server);"),

		// http.CookieJar
		"method:http.CookieJar.setCookies":     {setup: "let jar = http.newCookieJar();", probes: []string{`jar.setCookies("http://127.0.0.1/", [{"name": "a", "value": "1"}])`}},
		"method:http.CookieJar.receiveCookies": {setup: "let jar = http.newCookieJar();", probes: []string{`jar.receiveCookies("http://127.0.0.1/", {"Set-Cookie": ["a=1", "b=2"]})`}},
		"method:http.CookieJar.cookies": {setup: `let jar = http.newCookieJar();
    jar.setCookies("http://127.0.0.1/", [{"name": "a", "value": "1"}]);`, probes: []string{`jar.cookies("http://127.0.0.1/")`}},
		"method:http.CookieJar.clear": {setup: "let jar = http.newCookieJar();", probes: []string{"jar.clear()"}},

		// net
		"fn:net.joinHostPort":  {probes: []string{`net.joinHostPort("::1", 80)`, `net.joinHostPort("h", "80")`}},
		"fn:net.splitHostPort": {probes: []string{`net.splitHostPort("[::1]:80")`}},
		"fn:net.lookupHost":    {probes: []string{`net.lookupHost("127.0.0.1")`}},
		"fn:net.listenTcp":     auditThen("", `net.listenTcp("127.0.0.1:0")`, "net.close(zzgot);"),
		"fn:net.connectTcp":    auditThen(`let l = net.listenTcp("127.0.0.1:0");`, `net.connectTcp(net.localAddr(l), {"timeoutMs": 1000})`, `net.close(zzgot); net.close(l);`),
		"fn:net.accept": auditThen(`let l = net.listenTcp("127.0.0.1:0");
    let c = net.connectTcp(net.localAddr(l));`, "net.accept(l)", "net.close(zzgot); net.close(c); net.close(l);"),
		"fn:net.read": auditThen(`let l = net.listenTcp("127.0.0.1:0");
    let c = net.connectTcp(net.localAddr(l));
    let a = net.accept(l);
    net.write(c, "hello");`, "net.read(a, 5)", "net.close(a); net.close(c); net.close(l);"),
		"fn:net.write": auditThen(`let l = net.listenTcp("127.0.0.1:0");
    let c = net.connectTcp(net.localAddr(l));
    let a = net.accept(l);`, `net.write(c, "x" as bytes)`, "net.close(a); net.close(c); net.close(l);"),
		"fn:net.close":     {setup: `let l = net.listenTcp("127.0.0.1:0");`, probes: []string{"net.close(l)"}},
		"fn:net.localAddr": auditThen(`let l = net.listenTcp("127.0.0.1:0");`, "net.localAddr(l)", "net.close(l);"),
		"fn:net.remoteAddr": auditThen(`let l = net.listenTcp("127.0.0.1:0");
    let c = net.connectTcp(net.localAddr(l));`, "net.remoteAddr(c)", "net.close(c); net.close(l);"),
		"fn:net.setDeadline":   {setup: `let l = net.listenTcp("127.0.0.1:0");`, probes: []string{"net.setDeadline(l, 1000); net.close(l)"}},
		"fn:net.clearDeadline": {setup: `let l = net.listenTcp("127.0.0.1:0");`, probes: []string{"net.clearDeadline(l); net.close(l)"}},
		"fn:net.serve":         auditThen("", `net.serve("127.0.0.1", 0, func(dict<string, any> sock): void { net.close(sock["handle"]); })`, `net.closeListener(zzgot["handle"]);`),
		"fn:net.closeListener": {setup: `let s = net.serve("127.0.0.1", 0, func(dict<string, any> sock): void { net.close(sock["handle"]); });`, probes: []string{`net.closeListener(s["handle"])`}},
		"fn:net.serverStats":   auditThen(`let s = net.serve("127.0.0.1", 0, func(dict<string, any> sock): void { net.close(sock["handle"]); });`, `net.serverStats(s["handle"])`, `net.closeListener(s["handle"]);`),
		"fn:net.dial": auditThen(`let l = net.listenTcp("127.0.0.1:0");
    let port = net.splitHostPort(net.localAddr(l))["port"] as int;`, `net.dial("127.0.0.1", port, {"timeoutMs": 1000})`, `net.close(zzgot["handle"]); net.close(l);`),
		"fn:net.dialUdp":   auditThen(`let u = net.listenUdp("127.0.0.1:0");`, "net.dialUdp(net.localAddr(u))", "net.close(zzgot); net.close(u);"),
		"fn:net.listenUdp": auditThen("", `net.listenUdp("127.0.0.1:0")`, "net.close(zzgot);"),
		"fn:net.writeTo":   auditThen(`let u = net.listenUdp("127.0.0.1:0");`, `net.writeTo(u, net.localAddr(u), "hi")`, "net.close(u);"),
		"fn:net.readFrom": auditThen(`let u = net.listenUdp("127.0.0.1:0");
    net.writeTo(u, net.localAddr(u), "hi" as bytes);`, "net.readFrom(u, 64)", "net.close(u);"),
		"fn:net.parseIp":            {probes: []string{`net.parseIp("1.2.3.4")`, `net.parseIp("::1")`}},
		"fn:net.parseCidr":          {probes: []string{`net.parseCidr("10.0.0.0/8")`, `net.parseCidr("2001:db8::/32")`}},
		"fn:net.cidrContains":       {probes: []string{`net.cidrContains("10.0.0.0/8", "10.1.2.3")`}},
		"fn:net.cidrRange":          {probes: []string{`net.cidrRange("10.0.0.0/30")`, `net.cidrRange("2001:db8::/32")`}},
		"fn:net.isIpv4":             {probes: []string{`net.isIpv4("1.2.3.4")`}},
		"fn:net.isIpv6":             {probes: []string{`net.isIpv6("::1")`}},
		"fn:net.ipToBytes":          {probes: []string{`net.ipToBytes("1.2.3.4")`}},
		"fn:net.ipFromBytes":        {probes: []string{`net.ipFromBytes(net.ipToBytes("::1"))`}},
		"fn:net.ipSet":              {probes: []string{`net.ipSet(["10.0.0.0/8", "1.2.3.4"])`, "net.ipSet()"}},
		"method:net.IpSet.add":      {setup: "let s = net.ipSet();", probes: []string{`s.add("1.2.3.4", 60)`}},
		"method:net.IpSet.remove":   {setup: `let s = net.ipSet(["1.2.3.4"]);`, probes: []string{`s.remove("1.2.3.4")`}},
		"method:net.IpSet.contains": {setup: `let s = net.ipSet(["10.0.0.0/8"]);`, probes: []string{`s.contains("10.1.1.1")`}},
		"method:net.IpSet.size":     {setup: `let s = net.ipSet(["10.0.0.0/8"]);`, probes: []string{"s.size()"}},
		"method:net.IpSet.entries":  {setup: `let s = net.ipSet(["10.0.0.0/8", "1.2.3.4"]);`, probes: []string{"s.entries()"}},
		"method:net.IpSet.dropped":  {setup: `let s = net.ipSet(["10.0.0.0/8"]);`, probes: []string{"s.dropped()"}},
		"method:net.IpSet.clear":    {setup: `let s = net.ipSet(["10.0.0.0/8"]);`, probes: []string{"s.clear()"}},

		// web
		"fn:web.new":    {probes: []string{"web.new()"}},
		"fn:web.use":    {setup: "let app = web.new();", probes: []string{"web.use(app, func(dict<string, any> req, dict<string, any> res): dict<string, any> { return res; })"}},
		"fn:web.before": {setup: "let app = web.new();", probes: []string{"web.before(app, func(dict<string, any> req): ?dict<string, any> { return null; })"}},
		"fn:web.after":  {setup: "let app = web.new();", probes: []string{"web.after(app, func(dict<string, any> req, dict<string, any> res): dict<string, any> { return res; })"}},
		"fn:web.route":  {setup: "let app = web.new();", probes: []string{`web.route(app, "PUT", "/c", func(dict<string, any> req): dict<string, any> { return {"status": 204}; })`}},
		"fn:web.get":    {setup: "let app = web.new();", probes: []string{`web.get(app, "/a/:id", func(dict<string, any> req): dict<string, any> { return {"status": 200, "body": "x"}; })`}},
		"fn:web.post":   {setup: "let app = web.new();", probes: []string{`web.post(app, "/b", func(dict<string, any> req): dict<string, any> { return {"status": 201}; })`}},
		"fn:web.handle": {setup: `let app = web.new();
    web.get(app, "/a/:id", func(dict<string, any> req): string { return "x"; });`, probes: []string{`web.handle(app, {"method": "GET", "path": "/a/1"})`, `web.handle(app, {"method": "GET", "path": "/missing"})`}},
		"fn:web.headerPolicy":    {probes: []string{`web.headerPolicy(web.new(), {"default": {"X-A": "1"}})`}},
		"fn:web.withHeader":      {probes: []string{`web.withHeader({"status": 200, "body": ""}, "X-A", "1")`}},
		"fn:web.parseMultipart":  {probes: []string{`web.parseMultipart({"body": "--B\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\n1\r\n--B\r\nContent-Disposition: form-data; name=\"f\"; filename=\"x.txt\"\r\nContent-Type: text/plain\r\n\r\nhey\r\n--B--\r\n", "headers": {"Content-Type": "multipart/form-data; boundary=B"}})`}},
		"fn:web.serveFileMarker": {probes: []string{`web.serveFileMarker({"path": "index.html"})`}, dynamic: "an opaque native serve-file marker (typeof serveFile) that has no declarable type name"},
		"fn:web.serveFilePath":   {probes: []string{`web.serveFilePath(web.serveFileMarker({"path": "index.html"}))`, `web.serveFilePath("index.html")`}},

		// websocket
		"fn:websocket.upgrade": {probes: []string{"websocket.upgrade(func(websocket.WebSocketHandle conn): void { websocket.close(conn); })"}},
		"fn:websocket.connect": withUses([]string{"http"}, auditThen(`let server = http.listen("127.0.0.1:0", func(dict<string, any> request): dict<string, any> {
        return websocket.upgrade(func(websocket.WebSocketHandle conn): void { websocket.readText(conn); });
    });`, `websocket.connect("ws://" + http.serverAddr(server) + "/", {}, {"maxMessageBytes": 1024})`, `websocket.sendText(zzgot, "bye"); websocket.close(zzgot); http.close(server);`)),
		"fn:websocket.sendText":  {uses: []string{"http"}, setup: auditWSServer, probes: []string{`websocket.sendText(ws, "hi"); websocket.readText(ws); websocket.sendBytes(ws, "x" as bytes); websocket.readBytes(ws); websocket.close(ws); http.close(server)`}},
		"fn:websocket.sendBytes": {uses: []string{"http"}, setup: auditWSServer + "\n    websocket.sendText(ws, \"hi\");\n    websocket.readText(ws);", probes: []string{`websocket.sendBytes(ws, "x" as bytes); websocket.readBytes(ws); websocket.close(ws); http.close(server)`}},
		"fn:websocket.readText":  withUses([]string{"http"}, auditThen(auditWSServer+"\n    websocket.sendText(ws, \"hi\");", "websocket.readText(ws)", `websocket.sendBytes(ws, "x" as bytes); websocket.readBytes(ws); websocket.close(ws); http.close(server);`)),
		"fn:websocket.readBytes": withUses([]string{"http"}, auditThen(auditWSServer+"\n    websocket.sendText(ws, \"hi\");\n    websocket.readText(ws);\n    websocket.sendBytes(ws, \"x\" as bytes);", "websocket.readBytes(ws)", "websocket.close(ws); http.close(server);")),
		"fn:websocket.close": {uses: []string{"http"}, setup: auditWSServer + `
    websocket.sendText(ws, "hi");
    websocket.readText(ws);
    websocket.sendBytes(ws, "x" as bytes);
    websocket.readBytes(ws);`, probes: []string{"websocket.close(ws); http.close(server)"}},

		// browser
		"fn:browser.compareImages": {uses: []string{"bytes"}, setup: auditPNG, probes: []string{"browser.compareImages(png, png)", `browser.compareImages(png, png, {"threshold": 0.2})`}},
		"fn:browser.launch":        auditBrowserHandle("returns a Browser instance over a launched Chrome or raises (browserLaunch)"),

		"method:browser.Browser.newPage":    auditBrowserHandle("returns a Page instance via openPage"),
		"method:browser.Browser.newContext": auditBrowserHandle("returns a Context instance"),
		"method:browser.Browser.pages":      auditBrowserHandle("returns a list of Page instances via listPages"),
		"method:browser.Browser.version":    auditBrowserHandle("returns runtime.String of the CDP product version"),
		"method:browser.Browser.close":      auditBrowserHandle("returns null"),

		"method:browser.Context.newPage":      auditBrowserHandle("returns a Page instance via openPage"),
		"method:browser.Context.pages":        auditBrowserHandle("returns a list of Page instances via listPages"),
		"method:browser.Context.cookies":      auditBrowserHandle("returns cookieList: a list of cookie dicts with string, bool and number fields"),
		"method:browser.Context.setCookie":    auditBrowserHandle("returns null"),
		"method:browser.Context.clearCookies": auditBrowserHandle("returns null"),
		"method:browser.Context.close":        auditBrowserHandle("returns null"),

		"method:browser.Page.goto":              auditBrowser("returns the document request's url, status and headers after p.Navigate, or null without one"),
		"method:browser.Page.reload":            auditBrowser("returns null after p.Reload"),
		"method:browser.Page.goBack":            auditBrowser("returns runtime.Bool from the history move"),
		"method:browser.Page.goForward":         auditBrowser("returns runtime.Bool from the history move"),
		"method:browser.Page.waitForNavigation": auditBrowser("returns null after p.WaitNavigation"),
		"method:browser.Page.setContent":        auditBrowser("returns null"),
		"method:browser.Page.addInitScript":     auditBrowser("returns null"),
		"method:browser.Page.bringToFront":      auditBrowser("returns null"),
		"method:browser.Page.evaluate":          {reviewed: "returns rawToValue of the JS result: the JSON-decoded value or null (internal/evaluator/eval_browser_page.go pageEvaluate; needs a launched Chrome and --allow-browser)", dynamic: "whatever JSON-serializable value the page script produces"},
		"method:browser.Page.waitFor":           auditBrowser("returns null once the selector reaches the state, else raises TimeoutError; timeoutOrOpts is an int or an opts dict"),
		"method:browser.Page.waitForFunction":   {reviewed: "returns rawToValue of the first truthy result (internal/evaluator/eval_browser_page.go waitForFunction; needs a launched Chrome and --allow-browser)", dynamic: "whatever truthy JSON-serializable value the page expression produces"},
		"method:browser.Page.waitForRequest":    auditBrowser("returns requestDict: url, method, headers and status fields"),
		"method:browser.Page.waitForResponse":   auditBrowser("returns requestDict plus a body string or null"),
		"method:browser.Page.requests":          auditBrowser("returns a list of requestDict values"),
		"method:browser.Page.consoleMessages":   auditBrowser("returns a list of {type, text, url, line, column} dicts"),
		"method:browser.Page.pageErrors":        auditBrowser("returns a list of {message, url, line, column} dicts"),
		"method:browser.Page.clearConsole":      auditBrowser("returns null"),
		"method:browser.Page.onDialog":          auditBrowser("returns null"),
		"method:browser.Page.dialogs":           auditBrowser("returns a list of {type, message, defaultPrompt, accepted} dicts"),
		"method:browser.Page.setDownloadPath":   auditBrowser("returns null"),
		"method:browser.Page.waitForDownload":   auditBrowser("returns orderedDict of the path, suggestedName and url strings"),
		"method:browser.Page.click":             auditBrowser("returns null after clickElement"),
		"method:browser.Page.dblclick":          auditBrowser("returns null"),
		"method:browser.Page.hover":             auditBrowser("returns null"),
		"method:browser.Page.focus":             auditBrowser("returns null"),
		"method:browser.Page.check":             auditBrowser("returns null"),
		"method:browser.Page.uncheck":           auditBrowser("returns null"),
		"method:browser.Page.type":              auditBrowser("returns null"),
		"method:browser.Page.fill":              auditBrowser("returns null"),
		"method:browser.Page.select":            auditBrowser("returns null"),
		"method:browser.Page.setInputFiles":     auditBrowser("returns null; paths is a string or list<string>"),
		"method:browser.Page.press":             auditBrowser("returns null after p.Press"),
		"method:browser.Page.keyDown":           auditBrowser("returns null after p.KeyDown"),
		"method:browser.Page.keyUp":             auditBrowser("returns null after p.KeyUp"),
		"method:browser.Page.mouseMove":         auditBrowser("returns null after p.MouseMove"),
		"method:browser.Page.mouseDown":         auditBrowser("returns null after p.MouseDown"),
		"method:browser.Page.mouseUp":           auditBrowser("returns null after p.MouseUp"),
		"method:browser.Page.mouseClick":        auditBrowser("returns null after p.MouseClick"),
		"method:browser.Page.drag":              auditBrowser("returns null"),
		"method:browser.Page.wheel":             auditBrowser("returns null after p.Wheel"),
		"method:browser.Page.text":              auditBrowser("returns the element's textContent string, or null when nothing matches (queryElement)"),
		"method:browser.Page.texts":             auditBrowser("returns the JSON list of textContent strings"),
		"method:browser.Page.attribute":         auditBrowser("returns getAttribute's string, or null (queryElement)"),
		"method:browser.Page.innerHTML":         auditBrowser("returns innerHTML string, or null (queryElement)"),
		"method:browser.Page.inputValue":        auditBrowser("returns el.value string; raises when nothing matches (onElement)"),
		"method:browser.Page.count":             auditBrowser("returns the querySelectorAll length as an int"),
		"method:browser.Page.isVisible":         auditBrowser("returns the boolean jsVisible check"),
		"method:browser.Page.isEnabled":         auditBrowser("returns a boolean from onElement"),
		"method:browser.Page.boundingBox":       auditBrowser("returns {x, y, width, height} JSON-decoded numbers (int or decimal), or null when nothing matches"),
		"method:browser.Page.content":           auditBrowser("returns the outerHTML string"),
		"method:browser.Page.title":             auditBrowser("returns the document.title string"),
		"method:browser.Page.url":               auditBrowser("returns the location.href string"),
		"method:browser.Page.setViewport":       auditBrowser("returns null after setViewport"),
		"method:browser.Page.setUserAgent":      auditBrowser("returns null"),
		"method:browser.Page.emulateMedia":      auditBrowser("returns null"),
		"method:browser.Page.setTimezone":       auditBrowser("returns null"),
		"method:browser.Page.setLocale":         auditBrowser("returns null"),
		"method:browser.Page.setOffline":        auditBrowser("returns null"),
		"method:browser.Page.setExtraHeaders":   auditBrowser("returns null"),
		"method:browser.Page.emulateFocus":      auditBrowser("returns null"),
		"method:browser.Page.screenshot":        auditBrowser("returns null after writing the file"),
		"method:browser.Page.screenshotBytes":   auditBrowser("returns runtime.Bytes of the image"),
		"method:browser.Page.matchScreenshot":   auditBrowser("returns compareResultDict plus matched and created flags"),
		"method:browser.Page.pdf":               auditBrowser("returns null after writing the file"),
		"method:browser.Page.startScreencast":   auditBrowser("returns null after p.StartScreencast"),
		"method:browser.Page.stopScreencast":    auditBrowser("returns the frame count as an int"),
		"method:browser.Page.cookies":           auditBrowser("returns cookieList: a list of cookie dicts"),
		"method:browser.Page.setCookie":         auditBrowser("returns null"),
		"method:browser.Page.clearCookies":      auditBrowser("returns null"),
		"method:browser.Page.route":             auditBrowser("returns null after registering the interceptor"),
		"method:browser.Page.close":             auditBrowser("returns null"),
	})
}
