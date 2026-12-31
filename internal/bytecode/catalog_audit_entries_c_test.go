package bytecode_test

const groupCCapture = `    let cap = io.memory();`

func init() {
	registerCatalogAudit(map[string]catalogAuditEntry{
		// archive_native
		"fn:archive_native.zipWrite":   {probes: []string{`archive_native.zipWrite([{"name": "a.txt", "data": "hi"}])`}},
		"fn:archive_native.zipRead":    {probes: []string{`archive_native.zipRead(archive_native.zipWrite([{"name": "a.txt", "data": "hi"}]))`, `archive_native.zipRead(archive_native.zipWrite([{"name": "a.txt", "data": "hi"}]), 1024)`}},
		"fn:archive_native.tarWrite":   {probes: []string{`archive_native.tarWrite([{"name": "a.txt", "data": "hi"}])`}},
		"fn:archive_native.tarRead":    {probes: []string{`archive_native.tarRead(archive_native.tarWrite([{"name": "a.txt", "data": "hi"}]))`}},
		"fn:archive_native.tarGzWrite": {probes: []string{`archive_native.tarGzWrite([{"name": "a.txt", "data": "hi"}])`}},
		"fn:archive_native.tarGzRead":  {probes: []string{`archive_native.tarGzRead(archive_native.tarGzWrite([{"name": "a.txt", "data": "hi"}]))`, `archive_native.tarGzRead(archive_native.tarGzWrite([{"name": "a.txt", "data": "hi"}]), 1024)`}},
		"fn:archive_native.create": {
			setup:  groupCArchiveWriter("c.zip"),
			probes: []string{`w`},
		},
		"fn:archive_native.addFile": {
			setup:  groupCArchiveWriter("f.zip"),
			probes: []string{`archive_native.addFile(w, "x.txt", bytes.fromString("x"))`},
			uses:   []string{"bytes"},
		},
		"fn:archive_native.addDir": {
			setup:  groupCArchiveWriter("d.zip"),
			probes: []string{`archive_native.addDir(w, "dir")`},
		},
		"fn:archive_native.closeWriter": {
			setup:  `    let w = archive_native.create(io.tempDir() + "/w.zip", "zip");`,
			probes: []string{`archive_native.closeWriter(w)`},
		},
		"fn:archive_native.open": {
			setup:  groupCArchiveSetup + "\n    let r = archive_native.open(p, \"zip\");\n    defer archive_native.closeReader(r);",
			probes: []string{`r`},
		},
		"fn:archive_native.next": {
			setup: groupCArchiveSetup + `
    string empty = io.tempDir() + "/e.zip";
    io.writeBytes(empty, archive_native.zipWrite([]));
    let r = archive_native.open(p, "zip");
    defer archive_native.closeReader(r);
    let er = archive_native.open(empty, "zip");
    defer archive_native.closeReader(er);`,
			probes: []string{`archive_native.next(r)`, `archive_native.next(er)`},
		},
		"fn:archive_native.readBytes": {
			setup:  groupCArchiveEntrySetup,
			probes: []string{`archive_native.readBytes(m["handle"], 2)`},
		},
		"fn:archive_native.validateEntry": {
			setup:  groupCArchiveEntrySetup,
			probes: []string{`archive_native.validateEntry(m["handle"])`},
			uses:   []string{"bytes"},
		},
		"fn:archive_native.closeEntry": {
			setup:  groupCArchiveEntrySetup,
			probes: []string{`archive_native.closeEntry(m["handle"])`},
			uses:   []string{"bytes"},
		},
		"fn:archive_native.closeReader": {
			setup:  groupCArchiveSetup + "\n    let r = archive_native.open(p, \"zip\");",
			probes: []string{`archive_native.closeReader(r)`},
			uses:   []string{"bytes"},
		},
		"fn:archive_native.extractEntry": {
			setup:  groupCArchiveEntrySetup,
			probes: []string{`archive_native.extractEntry(m["handle"], io.tempDir(), false, 1024, 1024)`},
			uses:   []string{"bytes"},
		},

		// args
		"fn:args.parse": {probes: []string{`args.parse(["--name", "x"], {"name": {"type": "string"}})`}},
		"fn:args.help":  {probes: []string{`args.help("prog", {"name": {"type": "string"}})`}},

		// calendar_native
		"fn:calendar_native.addPeriod": {probes: []string{`calendar_native.addPeriod(1700000000, 0, 1, 1, "UTC")`}},
		"fn:calendar_native.candidate": {probes: []string{
			`calendar_native.candidate(1700000000, "daily", 1, 2, "UTC", [])`,
			`calendar_native.candidate(1706659200, "monthly", 1, 1, "UTC", [])`,
		}},
		"fn:calendar_native.indexNear": {probes: []string{`calendar_native.indexNear(1700000000, 1700500000, "daily", 1, "UTC", [])`}},
		"fn:calendar_native.localDate": {probes: []string{`calendar_native.localDate(1700000000, "Europe/London")`}},
		"fn:calendar_native.validDate": {probes: []string{`calendar_native.validDate("2024-02-29")`, `calendar_native.validDate("2023-02-29")`}},

		// cli
		"fn:cli.choose": {
			setup:  groupCCapture,
			probes: []string{`cli.withContext({"stdin": "2\n", "stdout": cap, "quiet": true}, func(): string { return cli.choose("Pick", ["a", "b"]); })`, `cli.withContext({"stdin": "\n", "stdout": cap, "quiet": true}, func(): string { return cli.choose("Pick", ["a", "b"], 1); })`},
		},
		"fn:cli.confirm": {
			setup:  groupCCapture,
			probes: []string{`cli.withContext({"stdin": "y\n", "stdout": cap, "quiet": true}, func(): bool { return cli.confirm("Go?"); })`, `cli.withContext({"stdin": "\n", "stdout": cap, "quiet": true}, func(): bool { return cli.confirm("Go?", true); })`},
		},
		"fn:cli.multiChoose": {
			setup:  groupCCapture,
			probes: []string{`cli.withContext({"stdin": "1,2\n", "stdout": cap, "quiet": true, "terminal": false}, func(): list<string> { return cli.multiChoose("Pick", ["a", "b", "c"]); })`, `cli.withContext({"stdin": "\n", "stdout": cap, "quiet": true, "terminal": false}, func(): list<string> { return cli.multiChoose("Pick", ["a", "b"], [0]); })`},
		},
		"fn:cli.password": {
			setup:  groupCCapture,
			probes: []string{`cli.withContext({"stdin": "pw\n", "stdout": cap, "quiet": true}, func(): string { return cli.password("pw: "); })`},
		},
		"fn:cli.secret": {
			setup:  groupCCapture,
			probes: []string{`cli.withContext({"stdin": "pw\n", "stdout": cap, "quiet": true}, func(): string { return cli.secret(); })`},
		},
		"fn:cli.prompt": {
			setup:  groupCCapture,
			probes: []string{`cli.withContext({"stdin": "ada\n", "stdout": cap, "quiet": true}, func(): string { return cli.prompt("name", "x"); })`},
		},
		"fn:cli.promptDecimal": {
			setup: groupCCapture,
			probes: []string{
				`cli.withContext({"stdin": "1.50\n", "stdout": cap, "quiet": true}, func(): ?decimal { return cli.promptDecimal("amount"); })`,
				`cli.withContext({"stdin": "", "stdout": cap, "quiet": true}, func(): ?decimal { return cli.promptDecimal("amount", {}); })`,
			},
		},
		"fn:cli.promptInt": {
			setup: groupCCapture,
			probes: []string{
				`cli.withContext({"stdin": "12\n", "stdout": cap, "quiet": true}, func(): ?int { return cli.promptInt("n", {"min": 1}); })`,
				`cli.withContext({"stdin": "", "stdout": cap, "quiet": true}, func(): ?int { return cli.promptInt("n"); })`,
			},
		},
		"fn:cli.readLine": {
			setup: groupCCapture,
			probes: []string{
				`cli.withContext({"stdin": "line\n", "stdout": cap, "quiet": true}, func(): ?string { return cli.readLine("> "); })`,
				`cli.withContext({"stdin": "", "stdout": cap, "quiet": true}, func(): ?string { return cli.readLine(); })`,
			},
		},
		"fn:cli.isTerminal": {
			setup:  groupCCapture,
			probes: []string{`cli.withContext({"terminal": false}, func(): bool { return cli.isTerminal("stdout"); })`, `cli.withContext({"terminal": false}, func(): bool { return cli.isTerminal(); })`},
		},
		"fn:cli.help":      {probes: []string{`cli.help("prog", {"name": {"type": "string"}})`}},
		"fn:cli.parseArgs": {probes: []string{`cli.parseArgs(["--n", "3"], {"n": {"type": "int", "min": 1}})`}},
		"fn:cli.progressRender": {
			setup:  groupCCapture,
			probes: []string{`cli.withContext({"stderr": cap}, func(): void { cli.progressRender(1, 2, 10, "x"); })`},
		},
		"fn:cli.progressFinish": {
			setup:  groupCCapture,
			probes: []string{`cli.withContext({"stderr": cap}, func(): void { cli.progressFinish("done"); })`},
		},
		"fn:cli.spinnerTick": {
			setup:  groupCCapture,
			probes: []string{`cli.withContext({"stderr": cap}, func(): int { return cli.spinnerTick(0, "wait"); })`},
		},
		"fn:cli.spinnerStop": {
			setup:  groupCCapture,
			probes: []string{`cli.withContext({"stderr": cap}, func(): void { cli.spinnerStop("done"); })`},
		},
		"fn:cli.stripAnsi": {probes: []string{`cli.stripAnsi("\u{1b}[31mred\u{1b}[0m")`}},
		"fn:cli.style":     {probes: []string{`cli.style("x", {"fg": "red", "bold": true})`}},
		"fn:cli.table":     {probes: []string{`cli.table([["a", "b"], ["c", "d"]])`, `cli.table([{"k": 1}], {"columns": ["k"]})`}},
		"fn:cli.withContext": {
			setup:   groupCCapture,
			probes:  []string{`cli.withContext({"stdout": cap}, func(): int { return 1; })`, `cli.withContext({"stdout": cap}, func(): string { return "s"; })`},
			dynamic: "returns whatever the body callable returns (internal/evaluator/eval_cli_context.go cliWithContext)",
		},

		// compress
		"fn:compress.gzip":           {probes: []string{`compress.gzip(bytes.fromString("abc"))`}, uses: []string{"bytes"}},
		"fn:compress.gunzip":         {probes: []string{`compress.gunzip(compress.gzip(bytes.fromString("abc")))`, `compress.gunzip(compress.gzip(bytes.fromString("abc")), 10)`}, uses: []string{"bytes"}},
		"fn:compress.deflate":        {probes: []string{`compress.deflate(bytes.fromString("abc"))`, `compress.deflate(bytes.fromString("abc"), {"format": "raw", "level": 9})`}, uses: []string{"bytes"}},
		"fn:compress.inflate":        {probes: []string{`compress.inflate(compress.deflate(bytes.fromString("abc")))`, `compress.inflate(compress.deflate(bytes.fromString("abc")), {"maxBytes": 10})`}, uses: []string{"bytes"}},
		"fn:compress.inflatePartial": {probes: []string{`compress.inflatePartial(compress.deflate(bytes.fromString("abc")))`, `compress.inflatePartial(bytes.fromString("x"), {})`}, uses: []string{"bytes"}},

		// cron
		"fn:cron.isValid":     {probes: []string{`cron.isValid("*/5 * * * *")`, `cron.isValid("nope")`}},
		"fn:cron.nextAfter":   {probes: []string{`cron.nextAfter("0 * * * *", 1700000000)`, `cron.nextAfter("0 0 1 * 1", 1700000000, {"dayMatch": "and"})`}},
		"fn:cron.nextN":       {probes: []string{`cron.nextN("0 * * * *", 1700000000, 3)`, `cron.nextN("0 * * * *", 1700000000, 2, {})`}},
		"fn:semver.compare":   {probes: []string{`semver.compare("1.2", "v1.10.0")`}},
		"fn:semver.satisfies": {probes: []string{`semver.satisfies("1.54.0", ">=1.50 <2")`}},
		"fn:semver.isValid":   {probes: []string{`semver.isValid("1.x")`}},
		"fn:cron.parse":       {probes: []string{`cron.parse("*/15 9-17 * * 1-5")`, `cron.parse("@daily")`}},

		// crypt
		"fn:crypt.sign": {
			setup:  "    let priv = crypt.generateEcKey();",
			probes: []string{`crypt.sign("ES256", priv, "hello")`, `crypt.sign("ES256", bytes.fromString(priv), bytes.fromString("hello"), {"ecdsaFormat": "raw"})`},
		},
		"fn:crypt.verify": {
			setup:  "    let priv = crypt.generateEcKey();\n    let sig = crypt.sign(\"ES256\", priv, \"hello\");",
			probes: []string{`crypt.verify("ES256", crypt.publicKey(priv), "hello", sig)`, `crypt.verify("ES256", crypt.jwk(priv), bytes.fromString("hello"), sig, {"ecdsaFormat": "der"})`},
		},
		"fn:crypt.aesEncrypt": {
			setup:  `    bytes key = bytes.fromHex(crypt.randomHex(32));`,
			probes: []string{`crypt.aesEncrypt(key, "hello")`, `crypt.aesEncrypt(key, bytes.fromString("hello"), bytes.fromString("ad"))`},
			uses:   []string{"bytes"},
		},
		"fn:crypt.aesDecrypt": {
			setup:  "    bytes key = bytes.fromHex(crypt.randomHex(32));\n    let enc = crypt.aesEncrypt(key, \"hello\");",
			probes: []string{`crypt.aesDecrypt(key, enc["nonce"] as bytes, enc["ciphertext"] as bytes)`},
			uses:   []string{"bytes"},
		},
		"fn:crypt.chacha20Encrypt": {
			setup:  `    bytes key = bytes.fromHex(crypt.randomHex(32));`,
			probes: []string{`crypt.chacha20Encrypt(key, "hello")`},
			uses:   []string{"bytes"},
		},
		"fn:crypt.chacha20Decrypt": {
			setup:  "    bytes key = bytes.fromHex(crypt.randomHex(32));\n    let enc = crypt.chacha20Encrypt(key, \"hello\");",
			probes: []string{`crypt.chacha20Decrypt(key, enc["nonce"] as bytes, enc["ciphertext"] as bytes)`},
			uses:   []string{"bytes"},
		},
		"fn:crypt.argon2idHash":   {probes: []string{`crypt.argon2idHash("pw", {"memory": 1024, "time": 1, "parallelism": 1})`}},
		"fn:crypt.argon2idVerify": {probes: []string{`crypt.argon2idVerify("pw", crypt.argon2idHash("pw", {"memory": 1024, "time": 1, "parallelism": 1}))`}},
		"fn:crypt.asn1Decode": {
			probes:  []string{`crypt.asn1Decode(bytes.fromHex("300602010102010a"))`, `crypt.asn1Decode(bytes.fromHex("020105"))`, `crypt.asn1Decode(bytes.fromHex("0403010203"))`},
			uses:    []string{"bytes"},
			dynamic: "the DER value decides the result: list, int, bytes, string, bool or a context-tag dict (internal/native/crypt_x509.go)",
		},
		"fn:crypt.base64Encode":           {probes: []string{`crypt.base64Encode("hi")`}},
		"fn:crypt.base64Decode":           {probes: []string{`crypt.base64Decode("aGk=")`}},
		"fn:crypt.bcryptHash":             {probes: []string{`crypt.bcryptHash("pw", 4)`}},
		"fn:crypt.bcryptVerify":           {probes: []string{`crypt.bcryptVerify("pw", crypt.bcryptHash("pw", 4))`}},
		"fn:crypt.blake2b":                {probes: []string{`crypt.blake2b("x")`, `crypt.blake2b(bytes.fromString("x"))`}, uses: []string{"bytes"}},
		"fn:crypt.crc32":                  {probes: []string{`crypt.crc32("x")`, `crypt.crc32(bytes.fromString("x"))`}, uses: []string{"bytes"}},
		"fn:crypt.aesCbcEncrypt":          {probes: []string{`crypt.aesCbcEncrypt(bytes.fromHex("00".repeat(16)), bytes.fromHex("00".repeat(16)), "x")`, `crypt.aesCbcEncrypt(bytes.fromHex("00".repeat(32)), bytes.fromHex("00".repeat(16)), bytes.fromHex("00".repeat(16)), {"padding": "none"})`}, uses: []string{"bytes"}},
		"fn:crypt.aesCbcDecrypt":          {probes: []string{`crypt.aesCbcDecrypt(bytes.fromHex("00".repeat(16)), bytes.fromHex("00".repeat(16)), bytes.fromHex("00".repeat(16)), {"padding": "none"})`, `crypt.aesCbcDecrypt(bytes.fromHex("00".repeat(16)), bytes.fromHex("00".repeat(16)), crypt.aesCbcEncrypt(bytes.fromHex("00".repeat(16)), bytes.fromHex("00".repeat(16)), "x"))`}, uses: []string{"bytes"}},
		"fn:crypt.rc4":                    {probes: []string{`crypt.rc4(bytes.fromString("Key"), bytes.fromString("x"))`}, uses: []string{"bytes"}},
		"fn:crypt.md5":                    {probes: []string{`crypt.md5("x")`}},
		"fn:crypt.sha1":                   {probes: []string{`crypt.sha1("x")`}},
		"fn:crypt.sha256":                 {probes: []string{`crypt.sha256("x")`, `crypt.sha256(bytes.fromString("x"))`}, uses: []string{"bytes"}},
		"fn:crypt.sha3_256":               {probes: []string{`crypt.sha3_256("x")`}},
		"fn:crypt.sha384":                 {probes: []string{`crypt.sha384("x")`}},
		"fn:crypt.sha512":                 {probes: []string{`crypt.sha512("x")`}},
		"fn:crypt.hmac":                   {probes: []string{`crypt.hmac("sha256", "k", "m")`, `crypt.hmac("sha1", bytes.fromString("k"), bytes.fromString("m"))`}, uses: []string{"bytes"}},
		"fn:crypt.hmacBytes":              {probes: []string{`crypt.hmacBytes("sha512", "k", "m")`}},
		"fn:crypt.hmacSha256":             {probes: []string{`crypt.hmacSha256("k", "m")`}},
		"fn:crypt.hmacSha256Bytes":        {probes: []string{`crypt.hmacSha256Bytes("k", bytes.fromString("m"))`}, uses: []string{"bytes"}},
		"fn:crypt.randomHex":              {probes: []string{`crypt.randomHex(4)`}},
		"fn:crypt.generateEcKey":          {probes: []string{`crypt.generateEcKey()`, `crypt.generateEcKey("P-384")`}},
		"fn:crypt.generateEd25519Key":     {probes: []string{`crypt.generateEd25519Key()`}},
		"fn:crypt.generateRsaKey":         {probes: []string{`crypt.generateRsaKey(2048)`}},
		"fn:crypt.publicKey":              {probes: []string{`crypt.publicKey(crypt.generateEd25519Key())`}},
		"fn:crypt.generateCsr":            {probes: []string{`crypt.generateCsr({"key": crypt.generateEcKey(), "subject": {"commonName": "a.example"}, "dnsNames": ["a.example"]})`}},
		"fn:crypt.generateSelfSignedCert": {probes: []string{`crypt.generateSelfSignedCert({"subject": {"commonName": "localhost"}, "keyType": "EC-P256"})`}},
		"fn:crypt.parseCert":              {probes: []string{`crypt.parseCert(crypt.generateSelfSignedCert({"subject": {"commonName": "localhost"}, "keyType": "EC-P256"})["cert"] as string)`}},
		"fn:crypt.signCertificate": {
			setup:  groupCCASetup,
			probes: []string{`crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": caKey, "validDays": 30})`},
		},
		"fn:crypt.verifyCertChain": {
			setup:  groupCCASetup + "\n    string leaf = crypt.signCertificate({\"csr\": csr, \"caCert\": ca[\"cert\"], \"caKey\": caKey});",
			probes: []string{`crypt.verifyCertChain({"leaf": leaf, "roots": [ca["cert"]]})`},
		},
		"fn:crypt.jwk":               {probes: []string{`crypt.jwk(crypt.generateEcKey())`, `crypt.jwk(crypt.publicKey(crypt.generateEd25519Key()), {"kid": "k1"})`}},
		"fn:crypt.jwks":              {probes: []string{`crypt.jwks([crypt.publicKey(crypt.generateEcKey())])`}},
		"fn:crypt.jwtSign":           {probes: []string{`crypt.jwtSign({"sub": "1"}, "secret")`, `crypt.jwtSign({"sub": "1"}, crypt.generateEcKey(), {"alg": "ES256"})`}},
		"fn:crypt.jwtDecode":         {probes: []string{`crypt.jwtDecode(crypt.jwtSign({"sub": "1"}, "secret"))`}},
		"fn:crypt.jwtVerify":         {probes: []string{`crypt.jwtVerify(crypt.jwtSign({"sub": "1"}, "secret"), "secret")`, `crypt.jwtVerify(crypt.jwtSign({"sub": "1"}, "secret"), "other", {})`}},
		"fn:crypt.jwtVerifyDetailed": {probes: []string{`crypt.jwtVerifyDetailed(crypt.jwtSign({"sub": "1"}, "secret"), "secret")`, `crypt.jwtVerifyDetailed("bad", "secret")`}},
		"fn:crypt.jwtSignES256":      {probes: []string{`crypt.jwtSignES256({"sub": "1"}, crypt.generateEcKey())`}},
		"fn:crypt.jwtVerifyES256": {
			setup:  `    string key = crypt.generateEcKey();`,
			probes: []string{`crypt.jwtVerifyES256(crypt.jwtSignES256({"sub": "1"}, key), crypt.publicKey(key))`, `crypt.jwtVerifyES256("a.b.c", crypt.publicKey(key))`},
		},
		"fn:crypt.jwtSignRS256": {probes: []string{`crypt.jwtSignRS256({"sub": "1"}, crypt.generateRsaKey(2048))`}},
		"fn:crypt.jwtVerifyRS256": {
			setup:  `    string key = crypt.generateRsaKey(2048);`,
			probes: []string{`crypt.jwtVerifyRS256(crypt.jwtSignRS256({"sub": "1"}, key), crypt.publicKey(key))`, `crypt.jwtVerifyRS256("a.b.c", crypt.publicKey(key))`},
		},
		"fn:crypt.jweEncrypt": {
			setup:  `    bytes cek = bytes.fromHex(crypt.randomHex(32));`,
			probes: []string{`crypt.jweEncrypt("data", cek, {"alg": "dir", "enc": "A256GCM"})`},
			uses:   []string{"bytes"},
		},
		"fn:crypt.jweDecrypt": {
			setup:  `    bytes cek = bytes.fromHex(crypt.randomHex(32));`,
			probes: []string{`crypt.jweDecrypt(crypt.jweEncrypt("data", cek, {"alg": "dir", "enc": "A256GCM"}), cek)`},
			uses:   []string{"bytes"},
		},
		"fn:crypt.passwordHash":   {probes: []string{`crypt.passwordHash("pw", {"algorithm": "bcrypt", "cost": 4})`}},
		"fn:crypt.passwordVerify": {probes: []string{`crypt.passwordVerify("pw", crypt.passwordHash("pw", {"algorithm": "bcrypt", "cost": 4}))`, `crypt.passwordVerify("pw", "junk")`}},
		"fn:crypt.pkcs12Decode": {
			reviewed: "needs a PFX fixture; returns a runtime.Dict with key (PEM string), cert (PEM string or null) and caCerts (list of PEM strings) or an error (internal/native/crypt_pki.go crypt.pkcs12Decode registration)",
		},
		"fn:crypt.parseAndroidAttestation": {
			reviewed: "needs an Android attestation certificate; returns a runtime.Dict of the parsed extension fields or an error (internal/native/crypt_x509.go crypt.parseAndroidAttestation registration)",
		},

		// csv
		"fn:csv.parse":     {probes: []string{`csv.parse("a,b\n1,2\n")`, `csv.parse("a;b", {"delimiter": ";", "trimSpace": true})`}},
		"fn:csv.parseDict": {probes: []string{`csv.parseDict("a,b\n1,2\n")`}},
		"fn:csv.stringify": {probes: []string{`csv.stringify([["a", 1], ["b", 2]])`, `csv.stringify([{"a": 1}], {"delimiter": ";"})`}},
		"fn:csv.reader": {
			setup:  "    let r = csv.reader(\"a,b\\n\");\n    defer r.close();",
			probes: []string{`r`},
		},
		"fn:csv.stream": {
			reviewed: "needs a handler object implementing CsvStreamInterface, which a probe cannot declare; returns runtime.Int event count (internal/evaluator/eval_stream_readers.go csvStream)",
		},

		// datetime functions
		"fn:datetime.addDays":        {probes: []string{`datetime.addDays(1700000000, 2)`}},
		"fn:datetime.addMonths":      {probes: []string{`datetime.addMonths(1700000000, 2)`}},
		"fn:datetime.addSeconds":     {probes: []string{`datetime.addSeconds(1700000000, 2)`}},
		"fn:datetime.addYears":       {probes: []string{`datetime.addYears(1700000000, 2)`}},
		"fn:datetime.diff":           {probes: []string{`datetime.diff(1700000000, 1700090061)`}},
		"fn:datetime.format":         {probes: []string{`datetime.format(1700000000, "%Y-%m-%d")`}},
		"fn:datetime.formatDate":     {probes: []string{`datetime.formatDate(1700000000)`}},
		"fn:datetime.formatHTTP":     {probes: []string{`datetime.formatHTTP(1700000000)`}},
		"fn:datetime.formatRFC3339":  {probes: []string{`datetime.formatRFC3339(1700000000)`}},
		"fn:datetime.formatTime":     {probes: []string{`datetime.formatTime(1700000000)`}},
		"fn:datetime.fromUnixMillis": {probes: []string{`datetime.fromUnixMillis(1700000000123)`}},
		"fn:datetime.fromUnixNanos":  {probes: []string{`datetime.fromUnixNanos(1700000000123456789)`}},
		"fn:datetime.make":           {probes: []string{`datetime.make(2024, 2, 29)`, `datetime.make(2024, 2, 29, 1, 2, 3)`}},
		"fn:datetime.monthName":      {probes: []string{`datetime.monthName(2)`}},
		"fn:datetime.now":            {probes: []string{`datetime.now()`, `datetime.now("Europe/London")`}},
		"fn:datetime.nowInstant":     {probes: []string{`datetime.nowInstant()`}},
		"fn:datetime.nowUnix":        {probes: []string{`datetime.nowUnix()`}},
		"fn:datetime.parse":          {probes: []string{`datetime.parse("2024-01-02T03:04:05Z")`, `datetime.parse("2024-01-02", "%Y-%m-%d")`}},
		"fn:datetime.parseRFC3339":   {probes: []string{`datetime.parseRFC3339("2024-01-02T03:04:05Z")`}},
		"fn:datetime.partsInZone":    {probes: []string{`datetime.partsInZone(1700000000, "America/New_York")`}},
		"fn:datetime.sleep":          {probes: []string{`datetime.sleep(0)`}},
		"fn:datetime.toLocal":        {probes: []string{`datetime.toLocal(1700000000, "Asia/Tokyo")`}},
		"fn:datetime.toUtc":          {probes: []string{`datetime.toUtc(1700000000)`}},
		"fn:datetime.unix":           {probes: []string{`datetime.unix(1700000000)`}},
		"fn:datetime.weekdayName":    {probes: []string{`datetime.weekdayName(1)`, `datetime.weekdayName(9)`}},

		// datetime.Duration
		"method:datetime.Duration.abs":       {probes: []string{`datetime.Duration(-90).abs()`}},
		"method:datetime.Duration.add":       {probes: []string{`datetime.Duration(60).add(datetime.Duration(30))`}},
		"method:datetime.Duration.inMillis":  {probes: []string{`datetime.Duration(90).inMillis()`}},
		"method:datetime.Duration.inNanos":   {probes: []string{`datetime.Duration(90).inNanos()`}},
		"method:datetime.Duration.inSeconds": {probes: []string{`datetime.Duration(90).inSeconds()`}},
		"method:datetime.Duration.negate":    {probes: []string{`datetime.Duration(90).negate()`}},
		"method:datetime.Duration.seconds":   {probes: []string{`datetime.Duration(90).seconds()`}},
		"method:datetime.Duration.sub":       {probes: []string{`datetime.Duration(60).sub(datetime.Duration(30))`}},
		"method:datetime.Duration.toDict":    {probes: []string{`datetime.Duration(90061).toDict()`, `datetime.fromUnixMillis(1500).diff(datetime.fromUnixMillis(0)).toDict()`}},
		"method:datetime.Duration.toString":  {probes: []string{`datetime.Duration(3600).toString()`}},

		// datetime.Instant
		"method:datetime.Instant.add":           {setup: groupCInstant, probes: []string{`i.add(datetime.Duration(3600))`}},
		"method:datetime.Instant.addDays":       {setup: groupCInstant, probes: []string{`i.addDays(1)`}},
		"method:datetime.Instant.addMonths":     {setup: groupCInstant, probes: []string{`i.addMonths(1)`}},
		"method:datetime.Instant.addSeconds":    {setup: groupCInstant, probes: []string{`i.addSeconds(1)`}},
		"method:datetime.Instant.addYears":      {setup: groupCInstant, probes: []string{`i.addYears(1)`}},
		"method:datetime.Instant.copy":          {setup: groupCInstant, probes: []string{`i.copy()`}},
		"method:datetime.Instant.day":           {setup: groupCInstant, probes: []string{`i.day()`}},
		"method:datetime.Instant.dayOfYear":     {setup: groupCInstant, probes: []string{`i.dayOfYear()`}},
		"method:datetime.Instant.diff":          {setup: groupCInstant, probes: []string{`i.diff(datetime.Instant(1700003600))`}},
		"method:datetime.Instant.equals":        {setup: groupCInstant, probes: []string{`i.equals(datetime.Instant(1700000000))`}},
		"method:datetime.Instant.format":        {setup: groupCInstant, probes: []string{`i.format("%Y")`}},
		"method:datetime.Instant.formatHTTP":    {setup: groupCInstant, probes: []string{`i.formatHTTP()`}},
		"method:datetime.Instant.formatRFC3339": {setup: groupCInstant, probes: []string{`i.formatRFC3339()`}},
		"method:datetime.Instant.hour":          {setup: groupCInstant, probes: []string{`i.hour()`}},
		"method:datetime.Instant.inZone":        {setup: groupCInstant, probes: []string{`i.inZone(datetime.Zone("America/New_York"))`, `i.inZone("Asia/Tokyo")`}},
		"method:datetime.Instant.isAfter":       {setup: groupCInstant, probes: []string{`i.isAfter(datetime.Instant(1))`}},
		"method:datetime.Instant.isBefore":      {setup: groupCInstant, probes: []string{`i.isBefore(datetime.Instant(1))`}},
		"method:datetime.Instant.isWeekend":     {setup: groupCInstant, probes: []string{`i.isWeekend()`}},
		"method:datetime.Instant.minute":        {setup: groupCInstant, probes: []string{`i.minute()`}},
		"method:datetime.Instant.month":         {setup: groupCInstant, probes: []string{`i.month()`}},
		"method:datetime.Instant.parts":         {setup: groupCInstant, probes: []string{`i.parts()`, `datetime.fromUnixMillis(1500).parts()`}},
		"method:datetime.Instant.second":        {setup: groupCInstant, probes: []string{`i.second()`}},
		"method:datetime.Instant.sub":           {setup: groupCInstant, probes: []string{`i.sub(datetime.Duration(60))`}},
		"method:datetime.Instant.toLocal":       {setup: groupCInstant, probes: []string{`i.toLocal(datetime.Zone("Asia/Tokyo"))`, `i.toLocal("Asia/Tokyo")`}},
		"method:datetime.Instant.toString":      {setup: groupCInstant, probes: []string{`i.toString()`}},
		"method:datetime.Instant.toUnix":        {setup: groupCInstant, probes: []string{`i.toUnix()`}},
		"method:datetime.Instant.toUnixMillis":  {setup: groupCInstant, probes: []string{`i.toUnixMillis()`}},
		"method:datetime.Instant.toUnixNanos":   {setup: groupCInstant, probes: []string{`i.toUnixNanos()`}},
		"method:datetime.Instant.toUtc":         {setup: groupCInstant, probes: []string{`i.toUtc()`}},
		"method:datetime.Instant.unix":          {setup: groupCInstant, probes: []string{`i.unix()`}},
		"method:datetime.Instant.weekday":       {setup: groupCInstant, probes: []string{`i.weekday()`}},
		"method:datetime.Instant.year":          {setup: groupCInstant, probes: []string{`i.year()`}},

		// datetime.Zone
		"method:datetime.Zone.name":     {probes: []string{`datetime.Zone("Europe/London").name()`}},
		"method:datetime.Zone.offset":   {probes: []string{`datetime.Zone("UTC").offset()`}},
		"method:datetime.Zone.offsetAt": {probes: []string{`datetime.Zone("Europe/London").offsetAt(datetime.Instant(1700000000))`}},
		"method:datetime.Zone.toString": {probes: []string{`datetime.Zone("Europe/London").toString()`}},

		// dotenv
		"fn:dotenv.parse": {probes: []string{`dotenv.parse("A=1\nB=two\n")`}},
		"fn:dotenv.apply": {probes: []string{`dotenv.apply({"GEBLANG_AUDIT_DOTENV_APPLY": "1"})`}},
		"fn:dotenv.load": {
			setup:  "    string p = io.tempFile(\"env-*\");\n    io.writeText(p, \"A=1\\n\");",
			probes: []string{`dotenv.load(p)`},
		},
		"fn:dotenv.loadAndApply": {
			setup:  "    string p = io.tempFile(\"env-*\");\n    io.writeText(p, \"GEBLANG_AUDIT_DOTENV_LOAD=1\\n\");",
			probes: []string{`dotenv.loadAndApply(p)`},
		},

		// errors
		"fn:errors.new":                     {probes: []string{`errors.new("ValueError", "bad")`, `errors.new("RuntimeError")`}},
		"fn:errors.message":                 {setup: groupCCaught, probes: []string{`errors.message(err)`}},
		"fn:errors.class":                   {setup: groupCCaught, probes: []string{`errors.class(err)`}},
		"fn:errors.is":                      {setup: groupCCaught, probes: []string{`errors.is(err, "Error")`}},
		"fn:errors.wrap":                    {setup: groupCCaught, probes: []string{`errors.wrap(err, "context")`}},
		"fn:errors.stackTrace":              {setup: groupCCaught, probes: []string{`errors.stackTrace(err)`}},
		"fn:errors.frames":                  {setup: groupCCaught, probes: []string{`errors.frames(err)`}},
		"fn:errors.hasStackTrace":           {setup: groupCCaught, probes: []string{`errors.hasStackTrace(err)`}},
		"method:errors.StackTrace.first":    {setup: groupCCaught, probes: []string{`errors.stackTrace(err).first()`, `errors.stackTrace(ValueError("x")).first()`}},
		"method:errors.StackTrace.frames":   {setup: groupCCaught, probes: []string{`errors.stackTrace(err).frames()`}},
		"method:errors.StackTrace.length":   {setup: groupCCaught, probes: []string{`errors.stackTrace(err).length()`}},
		"method:errors.StackTrace.toList":   {setup: groupCCaught, probes: []string{`errors.stackTrace(err).toList()`}},
		"method:errors.StackTrace.toString": {setup: groupCCaught, probes: []string{`errors.stackTrace(err).toString()`}},
		"method:errors.Frame.function":      {setup: groupCFrame, probes: []string{`frame.function()`}},
		"method:errors.Frame.line":          {setup: groupCFrame, probes: []string{`frame.line()`}},
		"method:errors.Frame.module":        {setup: groupCFrame, probes: []string{`frame.module()`}},
		"method:errors.Frame.file":          {setup: groupCFrame, probes: []string{`frame.file()`}},
		"method:errors.Frame.toDict":        {setup: groupCFrame, probes: []string{`frame.toDict()`}},
		"method:errors.Frame.toString":      {setup: groupCFrame, probes: []string{`frame.toString()`}},

		// html
		"fn:html.parse": {probes: []string{`html.parse("<p class=\"a\">hi</p>")`, `html.parse(bytes.fromHex("61"), {"contentType": "text/html"})`}, uses: []string{"bytes"}},

		// i18n_native
		"fn:i18n_native.interpolate": {probes: []string{`i18n_native.interpolate("Hi {name}", {"name": "Ada"})`}},

		// json
		"fn:json.parse": {
			probes:  []string{`json.parse("{\"a\": 1}")`, `json.parse("[1, 2]")`, `json.parse("\"s\"")`, `json.parse("null")`, `json.parse("{\"a\": 1, \"a\": 2}", {"allowDuplicateKeys": true})`},
			dynamic: "the JSON document decides the value: dict, list, string, number, bool or null (internal/native/convert.go)",
		},
		"fn:json.parseAs": {
			probes:  []string{`json.parseAs("{\"total\": 5, \"width\": 10, \"label\": \"x\"}", widgets.ProgressBar)`},
			uses:    []string{"cli.widgets"},
			dynamic: "returns an instance of the target class passed at runtime",
		},
		"fn:json.reader": {
			setup:  "    let r = json.reader(\"[1]\");\n    defer r.close();",
			probes: []string{`r`},
		},
		"fn:json.stream": {
			reviewed: "needs a handler object implementing JsonStreamInterface, which a probe cannot declare; returns runtime.Int event count (internal/evaluator/eval_stream_readers.go jsonStream)",
		},
		"fn:json.stringify":        {probes: []string{`json.stringify({"a": 1})`, `json.stringify([1, 2], {"indent": 2, "sortKeys": true})`}},
		"fn:json.tryParse":         {probes: []string{`json.tryParse("{\"a\": 1}")`, `json.tryParse("{", {})`}},
		"fn:json.validate":         {probes: []string{`json.validate("{}")`, `json.validate("{", {"allowDuplicateKeys": true})`}},
		"fn:json.validateDetailed": {probes: []string{`json.validateDetailed("{}")`, `json.validateDetailed("{")`}},
		"fn:json.write": {
			setup:  groupCCapture,
			probes: []string{`json.write({"a": 1}, cap)`},
		},

		// locale
		"fn:locale.canonicalTag":   {probes: []string{`locale.canonicalTag("en-gb")`}},
		"fn:locale.compare":        {probes: []string{`locale.compare("a", "b", "en")`, `locale.compare("a", "A", "en", {"sensitivity": "base"})`}},
		"fn:locale.currencyInfo":   {probes: []string{`locale.currencyInfo("usd")`}},
		"fn:locale.formatCurrency": {probes: []string{`locale.formatCurrency(12, "USD", "en-US")`, `locale.formatCurrency(1.5, "EUR", "de-DE", {})`, `locale.formatCurrency(1.5f, "GBP", "en-GB")`}},
		"fn:locale.formatDate":     {probes: []string{`locale.formatDate(datetime.Instant(1700000000), "en-US")`, `locale.formatDate(datetime.Instant(1700000000), "fr-FR", "long", "Europe/Paris")`}, uses: []string{"datetime"}},
		"fn:locale.formatNumber":   {probes: []string{`locale.formatNumber(1234567, "en-US")`, `locale.formatNumber(1234.5, "de-DE", {})`, `locale.formatNumber(1.5f, "en-US")`}},
		"fn:locale.pluralCategory": {probes: []string{`locale.pluralCategory(1, "en")`}},

		// mailparse_native
		"fn:mailparse_native.parse": {
			probes: []string{`mailparse_native.parse(bytes.fromString("From: a@example.com\r\nSubject: hi\r\n\r\nbody\r\n"), 1048576, 10, 65536, 1048576)`},
			uses:   []string{"bytes"},
		},

		// markdown
		"fn:markdown.parse":      {probes: []string{`markdown.parse("# T\n\ntext")`}},
		"fn:markdown.renderHtml": {probes: []string{`markdown.renderHtml("# T")`, `markdown.renderHtml("<b>x</b>", {"unsafe": true})`}},
		"fn:markdown.stripText":  {probes: []string{`markdown.stripText("**b** _i_")`}},

		// path
		"fn:path.abs":   {probes: []string{`path.abs("x")`}},
		"fn:path.base":  {probes: []string{`path.base("/a/b.txt")`}},
		"fn:path.clean": {probes: []string{`path.clean("/a/../b/./c")`}},
		"fn:path.dir":   {probes: []string{`path.dir("/a/b.txt")`}},
		"fn:path.ext":   {probes: []string{`path.ext("/a/b.txt")`}},
		"fn:path.glob": {
			setup:  "    string d = io.tempDir();\n    io.writeText(d + \"/a.txt\", \"\");",
			probes: []string{`path.glob(d + "/*.txt")`},
		},
		"fn:path.join": {probes: []string{`path.join("a", "b", "c")`}},
		"fn:path.real": {probes: []string{`path.real(io.tempDir())`}},
		"fn:path.rel":  {probes: []string{`path.rel("/a", "/a/b/c")`}},

		// pcre
		"fn:pcre.compile":              {probes: []string{`pcre.compile("a(?=b)")`, `pcre.compile("a", "i")`}},
		"fn:pcre.find":                 {probes: []string{`pcre.find("a(?=b)", "xab")`, `pcre.find("z", "xab", "i")`}},
		"fn:pcre.findAll":              {probes: []string{`pcre.findAll("\\d", "a1b2")`}},
		"fn:pcre.match":                {probes: []string{`pcre.match("(?<d>\\d)", "a1")`, `pcre.match("z", "a1")`}},
		"fn:pcre.matchAll":             {probes: []string{`pcre.matchAll("\\d", "a1b2")`}},
		"fn:pcre.quote":                {probes: []string{`pcre.quote("a.b")`}},
		"fn:pcre.replace":              {probes: []string{`pcre.replace("(\\d)", "<$1>", "a1")`}},
		"fn:pcre.split":                {probes: []string{`pcre.split(",", "a,b")`}},
		"fn:pcre.test":                 {probes: []string{`pcre.test("(a)\\1", "aa")`}},
		"method:pcre.Pattern.find":     {probes: []string{`pcre.compile("\\d").find("a1")`, `pcre.compile("\\d").find("a")`}},
		"method:pcre.Pattern.findAll":  {probes: []string{`pcre.compile("\\d").findAll("a1b2")`}},
		"method:pcre.Pattern.match":    {probes: []string{`pcre.compile("(\\d)").match("a1")`, `pcre.compile("\\d").match("a")`}},
		"method:pcre.Pattern.matchAll": {probes: []string{`pcre.compile("(\\d)").matchAll("a1b2")`}},
		"method:pcre.Pattern.replace":  {probes: []string{`pcre.compile("(\\d)").replace("<$1>", "a1")`}},
		"method:pcre.Pattern.split":    {probes: []string{`pcre.compile(",").split("a,b")`}},
		"method:pcre.Pattern.test":     {probes: []string{`pcre.compile("\\d").test("a1")`}},

		// re
		"fn:re.compile":              {probes: []string{`re.compile("a+")`}},
		"fn:re.find":                 {probes: []string{`re.find("\\d", "a1")`, `re.find("\\d", "a")`}},
		"fn:re.findAll":              {probes: []string{`re.findAll("\\d", "a1b2")`}},
		"fn:re.match":                {probes: []string{`re.match("(?P<d>\\d)", "a1")`, `re.match("\\d", "a")`}},
		"fn:re.matchAll":             {probes: []string{`re.matchAll("(\\d)", "a1b2")`}},
		"fn:re.replace":              {probes: []string{`re.replace("\\d", "#", "a1")`}},
		"fn:re.set":                  {probes: []string{`re.set(["a", "b"])`}},
		"fn:re.split":                {probes: []string{`re.split(",", "a,b")`}},
		"fn:re.test":                 {probes: []string{`re.test("\\d", "a1")`}},
		"method:re.Pattern.find":     {probes: []string{`re.compile("\\d").find("a1")`, `re.compile("\\d").find("a")`}},
		"method:re.Pattern.findAll":  {probes: []string{`re.compile("\\d").findAll("a1b2")`}},
		"method:re.Pattern.match":    {probes: []string{`re.compile("(\\d)").match("a1")`, `re.compile("\\d").match("a")`}},
		"method:re.Pattern.matchAll": {probes: []string{`re.compile("(\\d)").matchAll("a1b2")`}},
		"method:re.Pattern.replace":  {probes: []string{`re.compile("\\d").replace("#", "a1")`}},
		"method:re.Pattern.split":    {probes: []string{`re.compile(",").split("a,b")`}},
		"method:re.Pattern.test":     {probes: []string{`re.compile("\\d").test("a1")`}},
		"method:re.RegexSet.match":   {probes: []string{`re.set(["a", "b"]).match("xb")`, `re.set(["a"]).match("z")`}},
		"method:re.RegexSet.size":    {probes: []string{`re.set(["a", "b"]).size()`}},
		"method:re.RegexSet.test":    {probes: []string{`re.set(["a", "b"]).test("xb")`}},

		// schema
		"fn:schema.validate": {probes: []string{`schema.validate(1, {"type": "integer"})`, `schema.validate("x", {"type": "integer"})`}},

		// secrets
		"fn:secrets.constantTimeEqual": {probes: []string{`secrets.constantTimeEqual("a", "a")`, `secrets.constantTimeEqual(bytes.fromString("a"), bytes.fromString("b"))`}, uses: []string{"bytes"}},
		"fn:secrets.getEnv":            {probes: []string{`secrets.getEnv("GEBLANG_AUDIT_UNSET_VARIABLE")`, `secrets.getEnv("PATH")`}},
		"fn:secrets.randomBase64":      {probes: []string{`secrets.randomBase64(8)`}},
		"fn:secrets.randomBytes":       {probes: []string{`secrets.randomBytes(8)`}},
		"fn:secrets.randomHex":         {probes: []string{`secrets.randomHex(8)`}},
		"fn:secrets.randomInt":         {probes: []string{`secrets.randomInt(1, 3)`}},
		"fn:secrets.readFile": {
			setup:  "    string p = io.tempFile(\"secret-*\");\n    io.writeText(p, \"s3cret\");",
			probes: []string{`secrets.readFile(p)`},
		},
		"fn:secrets.requireEnv": {probes: []string{`secrets.requireEnv("PATH")`}},

		// serde
		"fn:serde.parse": {
			probes:  []string{`serde.parse("json", "{\"a\": 1}")`, `serde.parse("toml", "a = 1")`, `serde.parse("json", "1")`, `serde.parse("yaml", "- 1")`},
			dynamic: "the document and format decide the value: dict, list or scalar (internal/native/convert.go)",
		},
		"fn:serde.stringify": {probes: []string{`serde.stringify("json", {"a": 1})`, `serde.stringify("yaml", [1])`}},

		// template
		"fn:template.renderString": {probes: []string{`template.renderString("Hello {{.name}}", {"name": "Ada"})`}},
		"fn:template.load": {
			setup:  groupCTemplateFile,
			probes: []string{`template.load(d + "/t.txt")`},
		},
		"method:template.Engine.load": {
			setup:  groupCTemplateFile,
			probes: []string{`template.Engine(d).load("t.txt")`},
		},
		"method:template.Engine.render": {
			setup:  groupCTemplateFile,
			probes: []string{`template.Engine(d).render("t.txt", {"name": "Ada"})`},
		},
		"method:template.Engine.dir": {
			probes: []string{`template.Engine("views").dir()`},
		},
		"method:template.Template.name":     {probes: []string{`template.Template("x").name()`}},
		"method:template.Template.render":   {probes: []string{`template.Template("{{.a}}").render({"a": 1})`}},
		"method:template.Template.toString": {probes: []string{`template.Template("{{.a}}").toString()`}},
		"method:template.Template.path": {
			setup:  groupCTemplateFile,
			probes: []string{`template.load(d + "/t.txt").path()`, `template.Template("x").path()`},
		},

		// time
		"fn:time.elapsed":      {probes: []string{`time.elapsed(time.now())`}},
		"fn:time.elapsedFloat": {probes: []string{`time.elapsedFloat(time.unixFloat())`}},
		"fn:time.humanize":     {probes: []string{`time.humanize(1500)`}},
		"fn:time.monotonic":    {probes: []string{`time.monotonic()`}},
		"fn:time.monotonicNs":  {probes: []string{`time.monotonicNs()`}},
		"fn:time.now":          {probes: []string{`time.now()`}},
		"fn:time.sleep":        {probes: []string{`time.sleep(0)`}},
		"fn:time.unix":         {probes: []string{`time.unix()`}},
		"fn:time.unixDecimal":  {probes: []string{`time.unixDecimal()`}},
		"fn:time.unixFloat":    {probes: []string{`time.unixFloat()`}},
		"fn:time.unixMicro":    {probes: []string{`time.unixMicro()`}},
		"fn:time.unixMilli":    {probes: []string{`time.unixMilli()`}},
		"fn:time.unixNano":     {probes: []string{`time.unixNano()`}},

		// toml
		"fn:toml.parse": {probes: []string{`toml.parse("a = 1\n[t]\nb = \"x\"\n")`}},
		"fn:toml.parseAs": {
			probes:  []string{`toml.parseAs("total = 5\nlabel = \"x\"\n", widgets.ProgressBar)`},
			uses:    []string{"cli.widgets"},
			dynamic: "returns an instance of the target class passed at runtime",
		},
		"fn:toml.stringify":        {probes: []string{`toml.stringify({"a": 1})`, `toml.stringify({"b": 1, "a": 2}, {"sortKeys": true})`}},
		"fn:toml.tryParse":         {probes: []string{`toml.tryParse("a = 1")`, `toml.tryParse("= =")`}},
		"fn:toml.validate":         {probes: []string{`toml.validate("a = 1")`, `toml.validate("= =")`}},
		"fn:toml.validateDetailed": {probes: []string{`toml.validateDetailed("a = 1")`, `toml.validateDetailed("= =")`}},

		// url
		"fn:url.decode":               {probes: []string{`url.decode("a%20b")`}},
		"fn:url.encode":               {probes: []string{`url.encode("a b")`}},
		"fn:url.joinPath":             {probes: []string{`url.joinPath("https://x.example", "v1", "users")`}},
		"fn:url.parse":                {probes: []string{`url.parse("https://x.example:8080/p?q=1#f")`}},
		"fn:url.stringify":            {probes: []string{`url.stringify({"scheme": "https", "host": "x.example", "path": "/p"})`}},
		"method:url.URL.fragment":     {setup: groupCURL, probes: []string{`u.fragment()`}},
		"method:url.URL.host":         {setup: groupCURL, probes: []string{`u.host()`}},
		"method:url.URL.normalize":    {setup: groupCURL, probes: []string{`u.normalize()`}},
		"method:url.URL.password":     {setup: groupCURL, probes: []string{`u.password()`, `url.URL("https://a:b@x.example/").password()`}},
		"method:url.URL.path":         {setup: groupCURL, probes: []string{`u.path()`}},
		"method:url.URL.port":         {setup: groupCURL, probes: []string{`u.port()`}},
		"method:url.URL.query":        {setup: groupCURL, probes: []string{`u.query()`}},
		"method:url.URL.resolve":      {setup: groupCURL, probes: []string{`u.resolve("../other")`, `u.resolve(url.URL("https://y.example/"))`}},
		"method:url.URL.scheme":       {setup: groupCURL, probes: []string{`u.scheme()`}},
		"method:url.URL.toDict":       {setup: groupCURL, probes: []string{`u.toDict()`}},
		"method:url.URL.toString":     {setup: groupCURL, probes: []string{`u.toString()`}},
		"method:url.URL.username":     {setup: groupCURL, probes: []string{`u.username()`, `url.URL("https://a:b@x.example/").username()`}},
		"method:url.URL.withFragment": {setup: groupCURL, probes: []string{`u.withFragment("g")`}},
		"method:url.URL.withHost":     {setup: groupCURL, probes: []string{`u.withHost("y.example")`}},
		"method:url.URL.withPath":     {setup: groupCURL, probes: []string{`u.withPath("/z")`}},
		"method:url.URL.withQuery":    {setup: groupCURL, probes: []string{`u.withQuery({"k": "v"})`, `u.withQuery("k=v")`}},
		"method:url.URL.withScheme":   {setup: groupCURL, probes: []string{`u.withScheme("http")`}},

		// xml
		"fn:xml.parse": {probes: []string{`xml.parse("<a x=\"1\"><b>t</b></a>")`}},
		"fn:xml.parseAs": {
			probes:  []string{`xml.parseAs("<p><total>5</total><label>x</label></p>", widgets.ProgressBar)`},
			uses:    []string{"cli.widgets"},
			dynamic: "returns an instance of the target class passed at runtime",
		},
		"fn:xml.reader": {
			setup:  "    let r = xml.reader(\"<a/>\");\n    defer r.close();",
			probes: []string{`r`},
		},
		"fn:xml.stream": {
			reviewed: "needs a handler object implementing XmlStreamInterface, which a probe cannot declare; returns runtime.Int event count (internal/evaluator/eval_stream_readers.go xmlStream)",
		},
		"fn:xml.stringify":        {probes: []string{`xml.stringify(xml.parse("<a><b>t</b></a>"))`}},
		"fn:xml.tryParse":         {probes: []string{`xml.tryParse("<a/>")`, `xml.tryParse("<a")`}},
		"fn:xml.validate":         {probes: []string{`xml.validate("<a/>")`, `xml.validate("<a")`}},
		"fn:xml.validateDetailed": {probes: []string{`xml.validateDetailed("<a/>")`, `xml.validateDetailed("<a")`}},

		// yaml
		"fn:yaml.parse": {
			probes:  []string{`yaml.parse("a: 1")`, `yaml.parse("- 1\n- 2")`, `yaml.parse("x")`},
			dynamic: "the document decides the value: mapping, sequence or scalar (internal/native/convert.go)",
		},
		"fn:yaml.parseAs": {
			probes:  []string{`yaml.parseAs("total: 5\nlabel: x\n", widgets.ProgressBar)`},
			uses:    []string{"cli.widgets"},
			dynamic: "returns an instance of the target class passed at runtime",
		},
		"fn:yaml.reader": {
			setup:  "    let r = yaml.reader(\"a: 1\");\n    defer r.close();",
			probes: []string{`r`},
		},
		"fn:yaml.stream": {
			reviewed: "needs a handler object implementing YamlStreamInterface, which a probe cannot declare; returns runtime.Int event count (internal/evaluator/eval_stream_readers.go yamlStream)",
		},
		"fn:yaml.stringify":        {probes: []string{`yaml.stringify({"a": 1})`, `yaml.stringify({"b": 1, "a": 2}, {"sortKeys": true})`}},
		"fn:yaml.tryParse":         {probes: []string{`yaml.tryParse("a: 1")`, `yaml.tryParse("a: [")`}},
		"fn:yaml.validate":         {probes: []string{`yaml.validate("a: 1")`, `yaml.validate("a: [")`}},
		"fn:yaml.validateDetailed": {probes: []string{`yaml.validateDetailed("a: 1")`, `yaml.validateDetailed("a: [")`}},

		// reflect
		"fn:reflect.class":        {probes: []string{`reflect.class("archive.ArchiveEntry")`, `reflect.class("NoSuchClassAnywhere")`}, uses: []string{"archive"}},
		"fn:reflect.className":    {probes: []string{`reflect.className(archive.ArchiveEntry)`, `reflect.className(1)`}, uses: []string{"archive"}},
		"fn:reflect.classes":      {probes: []string{`reflect.classes()`}},
		"fn:reflect.constructors": {probes: []string{`reflect.constructors(archive.ArchiveEntry)`}, uses: []string{"archive"}},
		"fn:reflect.decorator":    {probes: []string{`reflect.decorator(archive.ArchiveEntry, "missing")`}, uses: []string{"archive"}},
		"fn:reflect.decorators":   {probes: []string{`reflect.decorators(archive.ArchiveEntry)`}, uses: []string{"archive"}},
		"fn:reflect.doc":          {probes: []string{`reflect.doc(archive.zipRead)`}, uses: []string{"archive"}},
		"fn:reflect.docs":         {probes: []string{`reflect.docs(archive.zipRead)`}, uses: []string{"archive"}},
		"fn:reflect.enumBacking":  {reviewed: "no enum is importable from a probe; returns runtime.String backing type or runtime.Null (internal/native/reflect_enum.go ReflectEnumBacking)"},
		"fn:reflect.enumCases":    {reviewed: "no enum is importable from a probe; returns a runtime.List of {name, value, fields} dicts (internal/native/reflect_enum.go ReflectEnumCases)"},
		"fn:reflect.exports":      {probes: []string{`reflect.exports(reflect.module("archive"))`}, uses: []string{"archive"}},
		"fn:reflect.fields":       {probes: []string{`reflect.fields(archive.ArchiveEntry)`, `reflect.fields(widgets.ManagedProgress, true)`}, uses: []string{"archive", "cli.widgets"}},
		"fn:reflect.function":     {probes: []string{`reflect.function("zzdescribe")`, `reflect.function("noSuchFunctionAnywhere")`}},
		"fn:reflect.functionName": {probes: []string{`reflect.functionName(archive.zipRead)`, `reflect.functionName(func(): int { return 1; })`}, uses: []string{"archive"}},
		"fn:reflect.getField": {
			setup:   "    let e = archive.ArchiveEntry({\"name\": \"n\", \"size\": 1, \"isDir\": false, \"safeName\": true, \"kind\": \"f\", \"handle\": null});",
			probes:  []string{`reflect.getField(e, "name")`, `reflect.getField(e, "size")`},
			uses:    []string{"archive"},
			dynamic: "returns the named field's value, whose type depends on the field",
		},
		"fn:reflect.reaches":          {probes: []string{`reflect.reaches([[1]], 1)`, `reflect.reaches({"a": [2]}, [2])`}},
		"fn:reflect.hasDecorator":     {probes: []string{`reflect.hasDecorator(archive.ArchiveEntry, "immutable")`}, uses: []string{"archive"}},
		"fn:reflect.interface":        {probes: []string{`reflect.interface("vectorstore.VectorStore")`, `reflect.interface("NoSuchInterface")`}, uses: []string{"vectorstore"}},
		"fn:reflect.interfaceMethods": {probes: []string{`reflect.interfaceMethods(vectorstore.VectorStore)`}, uses: []string{"vectorstore"}},
		"fn:reflect.interfaceParents": {probes: []string{`reflect.interfaceParents(vectorstore.VectorStore)`}, uses: []string{"vectorstore"}},
		"fn:reflect.interfaces":       {probes: []string{`reflect.interfaces(vectorstore.MemoryVectorStore)`}, uses: []string{"vectorstore"}},
		"fn:reflect.isBuiltin":        {probes: []string{`reflect.isBuiltin(archive.ArchiveEntry)`}, uses: []string{"archive"}},
		"fn:reflect.location":         {probes: []string{`reflect.location(archive.ArchiveEntry)`, `reflect.location(reflect.typeOf)`}, uses: []string{"archive"}},
		"fn:reflect.method":           {probes: []string{`reflect.method(archive.ArchiveEntry, "close")`, `reflect.method(archive.ArchiveEntry, "nope")`}, uses: []string{"archive"}},
		"fn:reflect.methods":          {probes: []string{`reflect.methods(archive.ArchiveEntry)`}, uses: []string{"archive"}},
		"fn:reflect.module":           {probes: []string{`reflect.module("archive")`}, uses: []string{"archive"}},
		"fn:reflect.parameters":       {probes: []string{`reflect.parameters(archive.zipRead)`}, uses: []string{"archive"}},
		"fn:reflect.parent":           {probes: []string{`reflect.parent(widgets.ManagedProgress)`, `reflect.parent(archive.ArchiveEntry)`}, uses: []string{"archive", "cli.widgets"}},
		"fn:reflect.parentClass":      {probes: []string{`reflect.parentClass(widgets.ManagedProgress)`, `reflect.parentClass(archive.ArchiveEntry)`}, uses: []string{"archive", "cli.widgets"}},
		"fn:reflect.parentType":       {probes: []string{`reflect.parentType(widgets.ManagedProgress)`, `reflect.parentType(archive.ArchiveEntry)`}, uses: []string{"archive", "cli.widgets"}},
		"fn:reflect.resolveClass":     {probes: []string{`reflect.resolveClass(widgets.ManagedProgress, "ProgressBar")`, `reflect.resolveClass(archive.zipRead, "Nope")`}, uses: []string{"archive", "cli.widgets"}},
		"fn:reflect.resolveEnum":      {probes: []string{`reflect.resolveEnum(archive.zipRead, "Nope")`}, uses: []string{"archive"}},
		"fn:reflect.returnClass":      {probes: []string{`reflect.returnClass(archive.open)`}, uses: []string{"archive"}},
		"fn:reflect.returnType":       {probes: []string{`reflect.returnType(archive.zipRead)`}, uses: []string{"archive"}},
		"fn:reflect.setField": {
			setup:   "    let e = archive.ArchiveEntry({\"name\": \"n\", \"size\": 1, \"isDir\": false, \"safeName\": true, \"kind\": \"f\", \"handle\": null});",
			probes:  []string{`reflect.setField(e, "name", "m")`},
			uses:    []string{"archive"},
			dynamic: "returns the instance it was given (internal/evaluator/eval_reflect.go reflectSetField)",
		},
		"fn:reflect.staticMethod":   {probes: []string{`reflect.staticMethod(money.Money, "__deserialize")`, `reflect.staticMethod(money.Money, "nope")`}, uses: []string{"money"}},
		"fn:reflect.staticMethods":  {probes: []string{`reflect.staticMethods(money.Money)`}, uses: []string{"money"}},
		"fn:reflect.typeBindings":   {probes: []string{`reflect.typeBindings(lrucache.LruCache<string, int>(2))`}, uses: []string{"lrucache"}},
		"fn:reflect.typeOf":         {probes: []string{`reflect.typeOf(1)`}},
		"fn:reflect.typeParameters": {probes: []string{`reflect.typeParameters(lrucache.LruCache)`}, uses: []string{"lrucache"}},
	})
}

const groupCArchiveSetup = `    string p = io.tempDir() + "/r.zip";
    io.writeBytes(p, archive_native.zipWrite([{"name": "a.txt", "data": "hi"}]));`

const groupCArchiveEntrySetup = groupCArchiveSetup + `
    let r = archive_native.open(p, "zip");
    defer archive_native.closeReader(r);
    dict<string, any> m = archive_native.next(r) as dict<string, any>;`

func groupCArchiveWriter(name string) string {
	return "    let w = archive_native.create(io.tempDir() + \"/" + name + "\", \"zip\");\n    defer archive_native.closeWriter(w);"
}

const groupCCASetup = `    string caKey = crypt.generateEcKey();
    let ca = crypt.generateSelfSignedCert({"subject": {"commonName": "Root"}, "key": caKey});
    string csr = crypt.generateCsr({"key": crypt.generateEcKey(), "subject": {"commonName": "leaf.example"}});`

const groupCInstant = `    let i = datetime.Instant(1700000000);`

const groupCCaught = `    Error err = ValueError("unset");
    try {
        throw ValueError("boom");
    } catch (Error caught) {
        err = caught;
    }`

const groupCFrame = groupCCaught + `
    errors.Frame frame = errors.stackTrace(err).first() as errors.Frame;`

const groupCTemplateFile = `    string d = io.tempDir();
    io.writeText(d + "/t.txt", "Hi {{.name}}");`

const groupCURL = `    let u = url.URL("https://x.example:8080/a/b?q=1#f");`
