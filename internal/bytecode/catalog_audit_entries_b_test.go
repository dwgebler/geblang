package bytecode_test

const auditSeedHex = `"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"`

func init() {
	registerCatalogAudit(map[string]catalogAuditEntry{
		"fn:binary.pack":        {probes: []string{`binary.pack(">IHB", 1, 2, 3)`}},
		"fn:binary.size":        {probes: []string{`binary.size(">IHB")`}},
		"fn:binary.unpack":      {probes: []string{`binary.unpack(">Hf2s", binary.pack(">Hf2s", 7, 1.5f, "ab"))`}},
		"fn:binary.unpackNamed": {probes: []string{`binary.unpackNamed([{"name": "a", "type": ">H"}], binary.pack(">H", 7))`, `binary.unpackNamed([{"name": "a", "type": ">d"}, {"name": "b", "type": "2s"}], binary.pack(">d2s", 1.5f, "ab"))`}},

		"fn:bytes.concat":        {probes: []string{`bytes.concat(bytes.fromString("a"), bytes.fromString("b"))`, `bytes.concat(bytes.fromString("a"), bytes.fromString("b"), bytes.fromString("c"))`, `bytes.concat()`}},
		"fn:bytes.fromBase64":    {probes: []string{`bytes.fromBase64("aGk=")`}},
		"fn:bytes.fromBase64Url": {probes: []string{`bytes.fromBase64Url("aGk")`}},
		"fn:bytes.fromHex":       {probes: []string{`bytes.fromHex("6869")`}},
		"fn:bytes.fromList":      {probes: []string{`bytes.fromList([104, 105])`}},
		"fn:bytes.fromString":    {probes: []string{`bytes.fromString("hi")`, `bytes.fromString("hi", "utf-8")`}},
		"fn:bytes.rawString":     {probes: []string{`bytes.rawString(bytes.fromList([255, 104]))`}},
		"fn:bytes.toBase64":      {probes: []string{`bytes.toBase64(bytes.fromString("hi"))`}},
		"fn:bytes.toBase64Url":   {probes: []string{`bytes.toBase64Url(bytes.fromString("hi"))`}},
		"fn:bytes.toHex":         {probes: []string{`bytes.toHex(bytes.fromString("hi"))`}},
		"fn:bytes.toString":      {probes: []string{`bytes.toString(bytes.fromString("hi"))`, `bytes.toString(bytes.fromString("hi"), "utf-8")`}},

		"fn:clone.deep":      {probes: []string{`clone.deep([1, [2]])`, `clone.deep({"a": 1})`}, dynamic: "returns a copy of its argument, so the result has the argument's type"},
		"fn:freeze.deep":     {probes: []string{`freeze.deep([1, [2]])`, `freeze.deep({"a": 1})`}, dynamic: "returns its argument frozen, so the result has the argument's type"},
		"fn:freeze.shallow":  {probes: []string{`freeze.shallow([1, 2])`, `freeze.shallow({"a": 1})`}, dynamic: "returns its argument frozen, so the result has the argument's type"},
		"fn:freeze.isFrozen": {probes: []string{`freeze.isFrozen([1])`, `freeze.isFrozen(freeze.deep([1]))`}},

		"fn:collections.all":             {probes: []string{`collections.all([1, 2], func(int x): bool { return x > 0; })`}},
		"fn:collections.any":             {probes: []string{`collections.any([1, 2], func(int x): bool { return x > 1; })`}},
		"fn:collections.averageBy":       {probes: []string{`collections.averageBy([1, 2], func(int x): int { return x; })`, `collections.averageBy([], func(int x): int { return x; })`}},
		"fn:collections.bfs":             {probes: []string{`collections.bfs({"a": ["b"], "b": []}, "a")`}},
		"fn:collections.binarySearch":    {probes: []string{`collections.binarySearch([1, 2, 3], 2)`, `collections.binarySearch([1, 2, 3], 9)`}},
		"fn:collections.bottomK":         {probes: []string{`collections.bottomK([3, 1, 2], 2)`}},
		"fn:collections.chunk":           {probes: []string{`collections.chunk([1, 2, 3], 2)`}},
		"fn:collections.contains":        {probes: []string{`collections.contains([1, 2], 2)`, `collections.contains({"a": 1}, "a")`, `collections.contains({1, 2}, 3)`, `collections.contains("abc", "b")`, `collections.contains(bytes.fromString("abc"), bytes.fromString("bc"))`}, uses: []string{"bytes"}},
		"fn:collections.containsBy":      {probes: []string{`collections.containsBy([1, 2], 4, func(int x): int { return x * 2; })`}},
		"fn:collections.dfs":             {probes: []string{`collections.dfs({"a": ["b"], "b": []}, "a")`}},
		"fn:collections.difference":      {probes: []string{`collections.difference([1, 2], [2])`}},
		"fn:collections.differenceBy":    {probes: []string{`collections.differenceBy([1, 2], [2], func(int x): int { return x; })`}},
		"fn:collections.dropWhile":       {probes: []string{`collections.dropWhile([1, 2, 3], func(int x): bool { return x < 2; })`}},
		"fn:collections.enumerate":       {probes: []string{`collections.enumerate(["a", "b"])`}},
		"fn:collections.filter":          {probes: []string{`collections.filter([1, 2], func(int x): bool { return x > 1; })`}},
		"fn:collections.find":            {probes: []string{`collections.find([1, 2], func(int x): bool { return x > 1; })`, `collections.find([1, 2], func(int x): bool { return x > 5; })`}, dynamic: "returns an element of the caller's list, or null when none matches"},
		"fn:collections.findLast":        {probes: []string{`collections.findLast([1, 2], func(int x): bool { return x > 0; })`, `collections.findLast([1, 2], func(int x): bool { return x > 5; })`}, dynamic: "returns an element of the caller's list, or null when none matches"},
		"fn:collections.flatMap":         {probes: []string{`collections.flatMap([1, 2], func(int x): list<int> { return [x, x]; })`}},
		"fn:collections.flatten":         {probes: []string{`collections.flatten([[1], [2, 3]])`}},
		"fn:collections.frequencies":     {probes: []string{`collections.frequencies(["a", "b", "a"])`}},
		"fn:collections.groupBy":         {probes: []string{`collections.groupBy([1, 2, 3], func(int x): int { return x % 2; })`}},
		"fn:collections.indexBy":         {probes: []string{`collections.indexBy([1, 2], func(int x): bool { return x > 1; })`}},
		"fn:collections.intersection":    {probes: []string{`collections.intersection([1, 2], [2, 3])`}},
		"fn:collections.intersectionBy":  {probes: []string{`collections.intersectionBy([1, 2], [2, 3], func(int x): int { return x; })`}},
		"fn:collections.isEmpty":         {probes: []string{`collections.isEmpty([])`, `collections.isEmpty({"a": 1})`, `collections.isEmpty("")`, `collections.isEmpty(bytes.fromString(""))`}, uses: []string{"bytes"}},
		"fn:collections.join":            {probes: []string{`collections.join([1, "b"], ",")`}},
		"fn:collections.lazyFilter":      {probes: []string{`collections.lazyFilter([1, 2], func(int x): bool { return x > 1; })`}},
		"fn:collections.lazyMap":         {probes: []string{`collections.lazyMap([1, 2], func(int x): int { return x * 2; })`}},
		"fn:collections.length":          {probes: []string{`collections.length([1, 2])`, `collections.length("abc")`, `collections.length({"a": 1})`, `collections.length({1, 2})`, `collections.length(bytes.fromString("abc"))`}, uses: []string{"bytes"}},
		"fn:collections.lowerBound":      {probes: []string{`collections.lowerBound([1, 2, 3], 2)`}},
		"fn:collections.map":             {probes: []string{`collections.map([1, 2], func(int x): int { return x * 2; })`}},
		"fn:collections.maxBy":           {probes: []string{`collections.maxBy([1, 3, 2], func(int x): int { return x; })`, `collections.maxBy([], func(int x): int { return x; })`}, dynamic: "returns an element of the caller's list, or null when it is empty"},
		"fn:collections.minBy":           {probes: []string{`collections.minBy([1, 3, 2], func(int x): int { return x; })`, `collections.minBy([], func(int x): int { return x; })`}, dynamic: "returns an element of the caller's list, or null when it is empty"},
		"fn:collections.mode":            {probes: []string{`collections.mode([1, 2, 2])`, `collections.mode(["a", "b", "b"])`, `collections.mode([])`}, dynamic: "returns an element of the caller's list, or null when it is empty"},
		"fn:collections.partition":       {probes: []string{`collections.partition([1, 2, 3], func(int x): bool { return x > 1; })`}},
		"fn:collections.range":           {probes: []string{`collections.range(0, 4, 2)`, `collections.range(0, 3)`, `collections.range(3)`}},
		"fn:collections.reduce":          {probes: []string{`collections.reduce([1, 2], func(int acc, int x): int { return acc + x; }, 0)`, `collections.reduce(["a"], func(string acc, string x): string { return acc + x; }, "")`}, dynamic: "returns whatever the caller's reducer and initial value produce"},
		"fn:collections.reverse":         {uses: []string{"bytes"}, probes: []string{`collections.reverse([1, 2])`, `collections.reverse("ab")`, `collections.reverse(bytes.fromString("ab"))`}},
		"fn:collections.scan":            {probes: []string{`collections.scan([1, 2], 0, func(int acc, int x): int { return acc + x; })`}},
		"fn:collections.shortestPath":    {probes: []string{`collections.shortestPath({"a": ["b"], "b": []}, "a", "b")`, `collections.shortestPath({"a": [], "b": []}, "a", "b")`}},
		"fn:collections.sort":            {probes: []string{`collections.sort([3, 1, 2])`}},
		"fn:collections.sortBy":          {probes: []string{`collections.sortBy([3, 1, 2], func(int x): int { return x; })`, `collections.sortBy([3, 1, 2], func(int x): int { return x; }, true)`}},
		"fn:collections.sorted":          {probes: []string{`collections.sorted([3, 1, 2])`, `collections.sorted([3, 1, 2], func(int a, int b): bool { return a < b; })`}},
		"fn:collections.sumBy":           {probes: []string{`collections.sumBy([1, 2], func(int x): int { return x; })`, `collections.sumBy([1, 2], func(int x): float { return x as float; })`, `collections.sumBy([1, 2], func(int x): decimal { return 0.5; })`, `collections.sumBy([], func(int x): int { return x; })`}},
		"fn:collections.take":            {probes: []string{`collections.take([1, 2, 3], 2)`}},
		"fn:collections.takeWhile":       {probes: []string{`collections.takeWhile([1, 2, 3], func(int x): bool { return x < 2; })`}},
		"fn:collections.topBy":           {probes: []string{`collections.topBy([1, 3, 2], func(int x): int { return x; }, 2)`}},
		"fn:collections.topK":            {probes: []string{`collections.topK([1, 3, 2], 2)`}},
		"fn:collections.topologicalSort": {probes: []string{`collections.topologicalSort({"a": ["b"], "b": []})`}},
		"fn:collections.unique":          {probes: []string{`collections.unique([1, 1, 2])`}},
		"fn:collections.uniqueBy":        {probes: []string{`collections.uniqueBy([1, 2, 3], func(int x): int { return x % 2; })`}},
		"fn:collections.unzip":           {probes: []string{`collections.unzip([[1, "a"], [2, "b"]])`}},
		"fn:collections.upperBound":      {probes: []string{`collections.upperBound([1, 2, 3], 2)`}},
		"fn:collections.windowed":        {probes: []string{`collections.windowed([1, 2, 3], 2)`, `collections.windowed([1, 2, 3, 4], 2, 2)`}},
		"fn:collections.zip":             {probes: []string{`collections.zip([1, 2], ["a", "b"])`}},
		"fn:collections.zipWith":         {probes: []string{`collections.zipWith([1, 2], [3, 4], func(int a, int b): int { return a + b; })`}},

		"fn:complex.fromPolar":          {probes: []string{`complex.fromPolar(1.0f, 0.5f)`}},
		"fn:complex.of":                 {probes: []string{`complex.of(1.0f, 2.0f)`}},
		"method:complex.Complex.abs":    {setup: `complex.Complex z = complex.of(3.0f, 4.0f);`, probes: []string{`z.abs()`}},
		"method:complex.Complex.add":    {setup: `complex.Complex z = complex.of(3.0f, 4.0f);`, probes: []string{`z.add(z)`, `z.add(1.0f)`}},
		"method:complex.Complex.arg":    {setup: `complex.Complex z = complex.of(3.0f, 4.0f);`, probes: []string{`z.arg()`}},
		"method:complex.Complex.conj":   {setup: `complex.Complex z = complex.of(3.0f, 4.0f);`, probes: []string{`z.conj()`}},
		"method:complex.Complex.div":    {setup: `complex.Complex z = complex.of(3.0f, 4.0f);`, probes: []string{`z.div(z)`, `z.div(2.0f)`}},
		"method:complex.Complex.equals": {setup: `complex.Complex z = complex.of(3.0f, 4.0f);`, probes: []string{`z.equals(z)`, `z.equals(3.0f)`}},
		"method:complex.Complex.exp":    {setup: `complex.Complex z = complex.of(3.0f, 4.0f);`, probes: []string{`z.exp()`}},
		"method:complex.Complex.im":     {setup: `complex.Complex z = complex.of(3.0f, 4.0f);`, probes: []string{`z.im()`}},
		"method:complex.Complex.mul":    {setup: `complex.Complex z = complex.of(3.0f, 4.0f);`, probes: []string{`z.mul(z)`, `z.mul(2.0f)`}},
		"method:complex.Complex.neg":    {setup: `complex.Complex z = complex.of(3.0f, 4.0f);`, probes: []string{`z.neg()`}},
		"method:complex.Complex.pow":    {setup: `complex.Complex z = complex.of(3.0f, 4.0f);`, probes: []string{`z.pow(z)`, `z.pow(2.0f)`}},
		"method:complex.Complex.re":     {setup: `complex.Complex z = complex.of(3.0f, 4.0f);`, probes: []string{`z.re()`}},
		"method:complex.Complex.sqrt":   {setup: `complex.Complex z = complex.of(3.0f, 4.0f);`, probes: []string{`z.sqrt()`}},
		"method:complex.Complex.sub":    {setup: `complex.Complex z = complex.of(3.0f, 4.0f);`, probes: []string{`z.sub(z)`, `z.sub(1.0f)`}},

		"fn:dataframe.col":         {probes: []string{`dataframe.col("a")`}},
		"fn:dataframe.lit":         {probes: []string{`dataframe.lit(1)`}},
		"fn:dataframe.concat":      {probes: []string{`dataframe.concat([dataframe.fromDict({"a": [1]}), dataframe.fromDict({"a": [2]})])`}},
		"fn:dataframe.fromCsv":     {probes: []string{`dataframe.fromCsv("a,b\n1,x\n")`, `dataframe.fromCsv("a\n1\n", {"types": {"a": "string"}})`}},
		"fn:dataframe.fromDict":    {probes: []string{`dataframe.fromDict({"a": [1, 2]})`}},
		"fn:dataframe.fromJson":    {probes: []string{`dataframe.fromJson("[{\"a\": 1}]")`}},
		"fn:dataframe.fromRecords": {probes: []string{`dataframe.fromRecords([{"a": 1}, {"b": "x"}])`}},
		"fn:dataframe.fromQuery": {uses: []string{"db"}, setup: `let viaHandle = func(): dataframe.DataFrame {
        let c = db.open("sqlite", ":memory:");
        let df = dataframe.fromQuery(c, "SELECT 1 AS a WHERE 1 = ?", 1);
        db.close(c);
        return df;
    };
    let viaConnection = func(): dataframe.DataFrame {
        let c = db.connect("sqlite", ":memory:");
        let df = dataframe.fromQuery(c, "SELECT 1 AS a");
        db.close(c);
        return df;
    };`, probes: []string{`viaHandle()`, `viaConnection()`}},
		"fn:dataframe.toTable": {uses: []string{"db"}, setup: `let viaHandle = func(): int {
        let c = db.open("sqlite", ":memory:");
        int n = dataframe.toTable(dataframe.fromDict({"a": [1, 2]}), c, "t");
        db.close(c);
        return n;
    };
    let viaConnection = func(): int {
        let c = db.connect("sqlite", ":memory:");
        int n = dataframe.toTable(dataframe.fromDict({"a": [1]}), c, "t");
        db.close(c);
        return n;
    };`, probes: []string{`viaHandle()`, `viaConnection()`}},
		"fn:dataframe.readCsv": {uses: []string{"io", "path"}, setup: `let run = func(): dataframe.DataFrame {
        string dir = io.tempDir();
        string p = path.join(dir, "in.csv");
        io.writeText(p, "a\n1\n");
        let df = dataframe.readCsv(p);
        io.remove(dir);
        return df;
    };`, probes: []string{`run()`}},
		"fn:dataframe.writeCsv": {uses: []string{"io", "path"}, setup: `let run = func(): void {
        string dir = io.tempDir();
        dataframe.writeCsv(dataframe.fromDict({"a": [1]}), path.join(dir, "out.csv"));
        io.remove(dir);
    };`, probes: []string{`run()`}},

		"fn:encoding.base32Decode":    {probes: []string{`encoding.base32Decode("NBUQ")`}},
		"fn:encoding.base32Encode":    {probes: []string{`encoding.base32Encode("hi")`, `encoding.base32Encode(bytes.fromString("hi"))`}, uses: []string{"bytes"}},
		"fn:encoding.base58Decode":    {probes: []string{`encoding.base58Decode("8wr")`}},
		"fn:encoding.decodeText":      {probes: []string{`encoding.decodeText(bytes.fromHex("e9"), "latin1")`, `encoding.decodeText(bytes.fromHex("61"), "utf-8", {"errors": "strict"})`}, uses: []string{"bytes"}},
		"fn:encoding.encodeText":      {probes: []string{`encoding.encodeText("hi", "latin1")`, `encoding.encodeText("hi", "utf-16le", {"errors": "strict"})`}},
		"fn:encoding.base58Encode":    {probes: []string{`encoding.base58Encode("hi")`, `encoding.base58Encode(bytes.fromString("hi"))`}, uses: []string{"bytes"}},
		"fn:encoding.base64Decode":    {probes: []string{`encoding.base64Decode("aGk=")`}},
		"fn:encoding.base64Encode":    {probes: []string{`encoding.base64Encode("hi")`, `encoding.base64Encode(bytes.fromString("hi"))`}, uses: []string{"bytes"}},
		"fn:encoding.base64UrlDecode": {probes: []string{`encoding.base64UrlDecode("aGk")`, `encoding.base64UrlDecode("aGk=")`}},
		"fn:encoding.base64UrlEncode": {probes: []string{`encoding.base64UrlEncode("hi")`, `encoding.base64UrlEncode(bytes.fromString("hi"))`}, uses: []string{"bytes"}},
		"fn:encoding.htmlEscape":      {probes: []string{`encoding.htmlEscape("<a>")`}},
		"fn:encoding.htmlUnescape":    {probes: []string{`encoding.htmlUnescape("&lt;a&gt;")`}},
		"fn:encoding.sanitizeHtml":    {probes: []string{`encoding.sanitizeHtml("<b>x</b><script>y</script>")`}},
		"fn:encoding.urlDecode":       {probes: []string{`encoding.urlDecode("a%20b")`}},
		"fn:encoding.urlEncode":       {probes: []string{`encoding.urlEncode("a b")`}},

		"fn:geo.bearing":           {probes: []string{`geo.bearing(51.5f, 0.0f, 48.8f, 2.3f)`}},
		"fn:geo.destination":       {probes: []string{`geo.destination(51.5f, 0.0f, 90.0f, 10.0f)`, `geo.destination(51.5f, 0.0f, 90.0f, 10.0f, "mi")`}},
		"fn:geo.haversineDistance": {probes: []string{`geo.haversineDistance(51.5f, 0.0f, 48.8f, 2.3f)`, `geo.haversineDistance(51.5f, 0.0f, 48.8f, 2.3f, "mi")`}},
		"fn:geo.midpoint":          {probes: []string{`geo.midpoint(51.5f, 0.0f, 48.8f, 2.3f)`}},

		"fn:hnsw.new":    {probes: []string{`hnsw.new("cosine", 8, 16)`}},
		"fn:hnsw.add":    {setup: `let h = hnsw.new("cosine", 8, 16);`, uses: []string{"binary"}, probes: []string{`hnsw.add(h, "a", [1.0f, 0.0f])`, `hnsw.add(h, "b", binary.pack("<ff", 0.0f, 1.0f))`}},
		"fn:hnsw.clear":  {setup: `let h = hnsw.new("cosine", 8, 16);`, probes: []string{`hnsw.clear(h)`}},
		"fn:hnsw.count":  {setup: `let h = hnsw.new("cosine", 8, 16);` + "\n    hnsw.add(h, \"a\", [1.0f, 0.0f]);", probes: []string{`hnsw.count(h)`}},
		"fn:hnsw.delete": {setup: `let h = hnsw.new("cosine", 8, 16);` + "\n    hnsw.add(h, \"a\", [1.0f, 0.0f]);", probes: []string{`hnsw.delete(h, "a")`, `hnsw.delete(h, "zz")`}},
		"fn:hnsw.get":    {setup: `let h = hnsw.new("cosine", 8, 16);` + "\n    hnsw.add(h, \"a\", [1.0f, 0.0f]);", probes: []string{`hnsw.get(h, "a")`, `hnsw.get(h, "zz")`}},
		"fn:hnsw.search": {setup: `let h = hnsw.new("cosine", 8, 16);` + "\n    hnsw.add(h, \"a\", [1.0f, 0.0f]);", uses: []string{"binary"}, probes: []string{`hnsw.search(h, [1.0f, 0.0f], 1)`, `hnsw.search(h, binary.pack("<ff", 1.0f, 0.0f), 1)`}},

		// maps: DictInterface is a source interface; a class cannot be declared inside a probe function.
		"method:maps.DictInterface.__contains": {reviewed: "default method declared func __contains(any key): bool in stdlib/maps.gb"},
		"method:maps.DictInterface.__index":    {reviewed: "abstract method declared func __index(any key): any in stdlib/maps.gb", dynamic: "the implementing class decides what each key maps to"},
		"method:maps.DictInterface.contains":   {reviewed: "default method declared func contains(any key): bool in stdlib/maps.gb"},
		"method:maps.DictInterface.get":        {reviewed: "default method declared func get(any key, any fallback): any in stdlib/maps.gb", dynamic: "returns the implementer's value for the key or the caller's fallback"},
		"method:maps.DictInterface.isEmpty":    {reviewed: "default method declared func isEmpty(): bool in stdlib/maps.gb"},
		"method:maps.DictInterface.keys":       {reviewed: "abstract method declared func keys(): list<any> in stdlib/maps.gb; the implementer chooses the key type"},
		"method:maps.DictInterface.length":     {reviewed: "default method declared func length(): int in stdlib/maps.gb"},
		"method:maps.DictInterface.values":     {reviewed: "default method declared func values(): list<any> in stdlib/maps.gb; the implementer chooses the value type"},

		"fn:math.abs":        {probes: []string{`math.abs(-2)`, `math.abs(-2.5)`, `math.abs(-2.5f)`}},
		"fn:math.acos":       {probes: []string{`math.acos(1)`, `math.acos(0.5f)`}},
		"fn:math.asin":       {probes: []string{`math.asin(1)`}},
		"fn:math.atan":       {probes: []string{`math.atan(1)`}},
		"fn:math.atan2":      {probes: []string{`math.atan2(1, 2)`}},
		"fn:math.beta":       {probes: []string{`math.beta(2.0f, 3.0f)`}},
		"fn:math.cbrt":       {probes: []string{`math.cbrt(27)`}},
		"fn:math.ceil":       {probes: []string{`math.ceil(1.2)`, `math.ceil(1.2f)`, `math.ceil(3)`}},
		"fn:math.clamp":      {probes: []string{`math.clamp(5, 1, 3)`, `math.clamp(2.5, 1, 3)`, `math.clamp("m", "a", "k")`}},
		"fn:math.comb":       {probes: []string{`math.comb(5, 2)`}},
		"fn:math.cos":        {probes: []string{`math.cos(0)`}},
		"fn:math.e":          {probes: []string{`math.e()`}},
		"fn:math.epsilon":    {probes: []string{`math.epsilon()`}},
		"fn:math.erf":        {probes: []string{`math.erf(0.5f)`}},
		"fn:math.erfc":       {probes: []string{`math.erfc(0.5f)`}},
		"fn:math.erfinv":     {probes: []string{`math.erfinv(0.5f)`}},
		"fn:math.exp":        {probes: []string{`math.exp(1)`}},
		"fn:math.factorial":  {probes: []string{`math.factorial(5)`}},
		"fn:math.floor":      {probes: []string{`math.floor(1.7)`, `math.floor(1.7f)`, `math.floor(3)`}},
		"fn:math.gamma":      {probes: []string{`math.gamma(5.0f)`}},
		"fn:math.gcd":        {probes: []string{`math.gcd(12, 18)`}},
		"fn:math.hypot":      {probes: []string{`math.hypot(3, 4)`}},
		"fn:math.inf":        {probes: []string{`math.inf()`}},
		"fn:math.isInf":      {probes: []string{`math.isInf(math.inf())`, `math.isInf(1)`}},
		"fn:math.isNaN":      {probes: []string{`math.isNaN(math.nan())`, `math.isNaN(1)`}},
		"fn:math.isPrime":    {probes: []string{`math.isPrime(7)`}},
		"fn:math.j0":         {probes: []string{`math.j0(1.0f)`}},
		"fn:math.j1":         {probes: []string{`math.j1(1.0f)`}},
		"fn:math.jn":         {probes: []string{`math.jn(2, 1.0f)`}},
		"fn:math.lbeta":      {probes: []string{`math.lbeta(2.0f, 3.0f)`}},
		"fn:math.lcm":        {probes: []string{`math.lcm(4, 6)`}},
		"fn:math.lcomb":      {probes: []string{`math.lcomb(5, 2)`}},
		"fn:math.lerp":       {probes: []string{`math.lerp(0, 10, 0.5)`, `math.lerp(0.0f, 10.0f, 0.5f)`}},
		"fn:math.lgamma":     {probes: []string{`math.lgamma(5.0f)`}},
		"fn:math.ln10":       {probes: []string{`math.ln10()`}},
		"fn:math.ln2":        {probes: []string{`math.ln2()`}},
		"fn:math.log":        {probes: []string{`math.log(10)`}},
		"fn:math.log10":      {probes: []string{`math.log10(100)`}},
		"fn:math.log2":       {probes: []string{`math.log2(8)`}},
		"fn:math.log2Pi":     {probes: []string{`math.log2Pi()`}},
		"fn:math.max":        {probes: []string{`math.max(1, 2)`, `math.max(1.5, 2)`, `math.max(1.5f, 2.5f)`, `math.max("a", "b")`, `math.max(1, 5, 3)`}},
		"fn:math.maxFloat":   {probes: []string{`math.maxFloat()`}},
		"fn:math.maxInt":     {probes: []string{`math.maxInt()`}},
		"fn:math.mean":       {probes: []string{`math.mean([1, 2])`, `math.mean({1, 2})`}},
		"fn:math.median":     {probes: []string{`math.median([1, 2, 3])`}},
		"fn:math.min":        {probes: []string{`math.min(1, 2)`, `math.min(1.5, 2)`, `math.min(1.5f, 2.5f)`, `math.min("a", "b")`, `math.min(1, 5, 3)`}},
		"fn:math.minFloat":   {probes: []string{`math.minFloat()`}},
		"fn:math.minInt":     {probes: []string{`math.minInt()`}},
		"fn:math.mode":       {probes: []string{`math.mode([1, 2, 2])`}},
		"fn:math.nan":        {probes: []string{`math.nan()`}},
		"fn:math.percentile": {probes: []string{`math.percentile([1, 2, 3], 50)`}},
		"fn:math.perm":       {probes: []string{`math.perm(5, 2)`}},
		"fn:math.phi":        {probes: []string{`math.phi()`}},
		"fn:math.pi":         {probes: []string{`math.pi()`}},
		"fn:math.pow":        {probes: []string{`math.pow(2, 3)`, `math.pow(2.0f, 0.5f)`}},
		"fn:math.quantile":   {probes: []string{`math.quantile([1, 2, 3], 0.5)`}},
		"fn:math.remap":      {probes: []string{`math.remap(5, 0, 10, 0, 100)`, `math.remap(5.0f, 0.0f, 10.0f, 0.0f, 100.0f)`}},
		"fn:math.round":      {probes: []string{`math.round(1.5)`, `math.round(1.5f)`, `math.round(2)`}},
		"fn:math.sign":       {probes: []string{`math.sign(-2)`, `math.sign(0.5f)`}},
		"fn:math.sin":        {probes: []string{`math.sin(0)`}},
		"fn:math.sqrt":       {probes: []string{`math.sqrt(4)`}},
		"fn:math.sqrt2":      {probes: []string{`math.sqrt2()`}},
		"fn:math.sqrt2Pi":    {probes: []string{`math.sqrt2Pi()`}},
		"fn:math.sum":        {probes: []string{`math.sum([1, 2])`, `math.sum([1.5, 2])`, `math.sum([1.5f])`, `math.sum({1, 2})`, `math.sum([])`}},
		"fn:math.tan":        {probes: []string{`math.tan(0)`}},
		"fn:math.tau":        {probes: []string{`math.tau()`}},
		"fn:math.trunc":      {probes: []string{`math.trunc(1.7)`, `math.trunc(-1.7f)`, `math.trunc(3)`}},
		"fn:math.y0":         {probes: []string{`math.y0(1.0f)`}},
		"fn:math.y1":         {probes: []string{`math.y1(1.0f)`}},
		"fn:math.yn":         {probes: []string{`math.yn(2, 1.0f)`}},

		"fn:msgpack.decode":    {probes: []string{`msgpack.decode(msgpack.encode({"a": 1}))`, `msgpack.decode(msgpack.encode(null))`}, dynamic: "decodes whatever value the bytes encode"},
		"fn:msgpack.encode":    {probes: []string{`msgpack.encode([1, "a"])`}},
		"fn:msgpack.tryDecode": {probes: []string{`msgpack.tryDecode(msgpack.encode([1]))`, `msgpack.tryDecode(bytes.fromList([193]))`}, uses: []string{"bytes"}, dynamic: "decodes whatever value the bytes encode"},
		"fn:msgpack.validate":  {probes: []string{`msgpack.validate(msgpack.encode(1))`}},

		"fn:ndarray.arange":   {probes: []string{`ndarray.arange(0, 4)`, `ndarray.arange(0, 4, 2)`}},
		"fn:ndarray.array":    {probes: []string{`ndarray.array([[1, 2], [3, 4]])`}},
		"fn:ndarray.det":      {probes: []string{`ndarray.det(ndarray.array([[1.0f, 2.0f], [3.0f, 4.0f]]))`, `ndarray.det(ndarray.array([[1, 2], [3, 4]]))`}},
		"fn:ndarray.eye":      {probes: []string{`ndarray.eye(2)`}},
		"fn:ndarray.full":     {probes: []string{`ndarray.full([2], 7)`, `ndarray.full([2], 1.5f)`, `ndarray.full([2], 1.5)`}},
		"fn:ndarray.inv":      {probes: []string{`ndarray.inv(ndarray.array([[1.0f, 2.0f], [3.0f, 4.0f]]))`}},
		"fn:ndarray.linspace": {probes: []string{`ndarray.linspace(0.0f, 1.0f, 3)`}},
		"fn:ndarray.ones":     {probes: []string{`ndarray.ones([2, 2])`}},
		"fn:ndarray.randn":    {probes: []string{`ndarray.randn([2], {"seed": 1})`}},
		"fn:ndarray.random":   {probes: []string{`ndarray.random([2], {"seed": 1})`}},
		"fn:ndarray.solve":    {probes: []string{`ndarray.solve(ndarray.array([[2.0f, 0.0f], [0.0f, 2.0f]]), ndarray.array([2.0f, 4.0f]))`}},
		"fn:ndarray.zeros":    {probes: []string{`ndarray.zeros([2])`}},

		"fn:physics.G":                {probes: []string{`physics.G()`}},
		"fn:physics.avogadro":         {probes: []string{`physics.avogadro()`}},
		"fn:physics.boltzmann":        {probes: []string{`physics.boltzmann()`}},
		"fn:physics.c":                {probes: []string{`physics.c()`}},
		"fn:physics.convert":          {probes: []string{`physics.convert(1.0f, "km", "m")`}},
		"fn:physics.electronMass":     {probes: []string{`physics.electronMass()`}},
		"fn:physics.elementaryCharge": {probes: []string{`physics.elementaryCharge()`}},
		"fn:physics.gasConstant":      {probes: []string{`physics.gasConstant()`}},
		"fn:physics.gravity":          {probes: []string{`physics.gravity()`}},
		"fn:physics.hbar":             {probes: []string{`physics.hbar()`}},
		"fn:physics.planck":           {probes: []string{`physics.planck()`}},
		"fn:physics.protonMass":       {probes: []string{`physics.protonMass()`}},
		"fn:physics.stefanBoltzmann":  {probes: []string{`physics.stefanBoltzmann()`}},

		"fn:random.bool":     {setup: `let rng = random.Generator(7);`, probes: []string{`random.bool()`, `random.bool(rng)`}},
		"fn:random.choice":   {setup: `let rng = random.Generator(7);`, probes: []string{`random.choice([1, 2])`, `random.choice(rng, ["a", "b"])`}, dynamic: "returns one element of the caller's list"},
		"fn:random.float":    {setup: `let rng = random.Generator(7);`, probes: []string{`random.float()`, `random.float(rng)`}},
		"fn:random.intRange": {setup: `let rng = random.Generator(7);`, probes: []string{`random.intRange(1, 6)`, `random.intRange(rng, 1, 6)`}},
		"fn:random.next":     {setup: `let rng = random.Generator(7);`, probes: []string{`random.next()`, `random.next(rng)`}},
		"fn:random.seed":     {probes: []string{`random.seed(42)`}},
		"fn:random.shuffle":  {setup: `let rng = random.Generator(7);`, probes: []string{`random.shuffle([1, 2])`, `random.shuffle(rng, [1, 2])`}},

		"fn:secureRandom.auditLog":         {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);` + "\n    secureRandom.randomInt(s, 1, 6);", probes: []string{`secureRandom.auditLog(s)`}},
		"fn:secureRandom.auditLogJson":     {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);`, probes: []string{`secureRandom.auditLogJson(s)`}},
		"fn:secureRandom.bool":             {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);`, probes: []string{`secureRandom.bool()`, `secureRandom.bool(s)`}},
		"fn:secureRandom.bytes":            {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);`, probes: []string{`secureRandom.bytes(s, 4)`}},
		"fn:secureRandom.choice":           {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);`, probes: []string{`secureRandom.choice([1, 2])`, `secureRandom.choice(s, ["a", "b"])`}, dynamic: "returns one element of the caller's list"},
		"fn:secureRandom.commitment":       {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);`, probes: []string{`secureRandom.commitment(s)`}},
		"fn:secureRandom.float":            {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);`, probes: []string{`secureRandom.float(s)`}},
		"fn:secureRandom.fromSeed":         {probes: []string{`secureRandom.fromSeed(` + auditSeedHex + `)`, `secureRandom.fromSeed(` + auditSeedHex + `, "client")`}},
		"fn:secureRandom.openSession":      {probes: []string{`secureRandom.openSession()`, `secureRandom.openSession({"clientSeed": "c"})`}},
		"fn:secureRandom.randomBytes":      {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);`, probes: []string{`secureRandom.randomBytes(4)`, `secureRandom.randomBytes(s, 4)`}},
		"fn:secureRandom.randomInt":        {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);`, probes: []string{`secureRandom.randomInt(1, 6)`, `secureRandom.randomInt(s, 1, 6)`}},
		"fn:secureRandom.randomInts":       {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);`, probes: []string{`secureRandom.randomInts(s, 3, 1, 6)`}},
		"fn:secureRandom.replay":           {probes: []string{`secureRandom.replay(` + auditSeedHex + `, "", 0, "randomInt", [1, 6])`, `secureRandom.replay(` + auditSeedHex + `, "", 0, "bytes", [4])`}, dynamic: "reproduces the named draw method, whose result type varies by method"},
		"fn:secureRandom.reveal":           {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);`, probes: []string{`secureRandom.reveal(s)`}},
		"fn:secureRandom.shuffle":          {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);`, probes: []string{`secureRandom.shuffle(s, [1, 2, 3])`}},
		"fn:secureRandom.uintRange":        {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);`, probes: []string{`secureRandom.uintRange(s, 1, 7)`}},
		"fn:secureRandom.verifyCommitment": {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);`, probes: []string{`secureRandom.verifyCommitment(secureRandom.commitment(s), ` + auditSeedHex + `)`}},
		"fn:secureRandom.weightedChoice":   {setup: `let s = secureRandom.fromSeed(` + auditSeedHex + `);`, probes: []string{`secureRandom.weightedChoice(s, ["a", "b"], [1.0f, 2.0f])`}, dynamic: "returns one element of the caller's list"},

		"fn:stats.beta":                         {probes: []string{`stats.beta(2.0f, 3.0f)`}},
		"fn:stats.binomial":                     {probes: []string{`stats.binomial(10, 0.5f)`}},
		"fn:stats.chiSquared":                   {probes: []string{`stats.chiSquared(3.0f)`}},
		"fn:stats.exponential":                  {probes: []string{`stats.exponential(1.5f)`}},
		"fn:stats.f":                            {probes: []string{`stats.f(3.0f, 4.0f)`}},
		"fn:stats.gamma":                        {probes: []string{`stats.gamma(2.0f, 1.0f)`}},
		"fn:stats.lognormal":                    {probes: []string{`stats.lognormal(0.0f, 1.0f)`}},
		"fn:stats.normal":                       {probes: []string{`stats.normal(0.0f, 1.0f)`}},
		"fn:stats.poisson":                      {probes: []string{`stats.poisson(2.0f)`}},
		"fn:stats.studentT":                     {probes: []string{`stats.studentT(5.0f)`}},
		"fn:stats.uniform":                      {probes: []string{`stats.uniform(0.0f, 1.0f)`}},
		"fn:stats.weibull":                      {probes: []string{`stats.weibull(1.5f, 1.0f)`}},
		"fn:stats.chiSquareIndependence":        {probes: []string{`stats.chiSquareIndependence([[10.0f, 20.0f], [30.0f, 40.0f]])`}},
		"fn:stats.chiSquareTest":                {probes: []string{`stats.chiSquareTest([10.0f, 20.0f])`, `stats.chiSquareTest([10.0f, 20.0f], [15.0f, 15.0f])`}},
		"fn:stats.confidenceIntervalDiffMeans":  {probes: []string{`stats.confidenceIntervalDiffMeans([1.0f, 2.0f, 3.0f], [2.0f, 3.0f, 5.0f])`, `stats.confidenceIntervalDiffMeans([1.0f, 2.0f, 3.0f], [2.0f, 3.0f, 5.0f], 0.9f, {"equalVar": false})`}},
		"fn:stats.confidenceIntervalMean":       {probes: []string{`stats.confidenceIntervalMean([1.0f, 2.0f, 3.0f])`, `stats.confidenceIntervalMean([1.0f, 2.0f, 3.0f], 0.9f)`}},
		"fn:stats.confidenceIntervalProportion": {probes: []string{`stats.confidenceIntervalProportion(40, 100)`, `stats.confidenceIntervalProportion(40, 100, 0.9f)`}},
		"fn:stats.corrcoef":                     {probes: []string{`stats.corrcoef([1.0f, 2.0f, 3.0f], [2.0f, 4.0f, 7.0f])`}},
		"fn:stats.covariance":                   {probes: []string{`stats.covariance([1.0f, 2.0f, 3.0f], [2.0f, 4.0f, 7.0f])`}},
		"fn:stats.describe":                     {probes: []string{`stats.describe([1, 2, 3, 4])`}},
		"fn:stats.geometricMean":                {probes: []string{`stats.geometricMean([1, 2, 4])`}},
		"fn:stats.harmonicMean":                 {probes: []string{`stats.harmonicMean([1, 2, 4])`}},
		"fn:stats.iqr":                          {probes: []string{`stats.iqr([1, 2, 3, 4])`}},
		"fn:stats.ksTest":                       {probes: []string{`stats.ksTest([1.0f, 2.0f, 3.0f], [2.0f, 4.0f, 7.0f])`}},
		"fn:stats.kurtosis":                     {probes: []string{`stats.kurtosis([1.0f, 2.0f, 3.0f, 9.0f])`}},
		"fn:stats.linregress":                   {probes: []string{`stats.linregress([1.0f, 2.0f, 3.0f], [2.0f, 4.0f, 7.0f])`}},
		"fn:stats.mad":                          {probes: []string{`stats.mad([1, 2, 3, 9])`}},
		"fn:stats.mannWhitneyU":                 {probes: []string{`stats.mannWhitneyU([1.0f, 2.0f, 3.0f], [4.0f, 5.0f, 7.0f])`}},
		"fn:stats.polyfit":                      {probes: []string{`stats.polyfit([1.0f, 2.0f, 3.0f], [2.0f, 4.0f, 6.0f], 1)`}},
		"fn:stats.polyval":                      {probes: []string{`stats.polyval([2.0f, 1.0f], 3.0f)`}},
		"fn:stats.range":                        {probes: []string{`stats.range([1, 5, 3])`, `stats.range({1.5f, 2.5f})`}},
		"fn:stats.skewness":                     {probes: []string{`stats.skewness([1.0f, 2.0f, 3.0f, 9.0f])`}},
		"fn:stats.stdev":                        {probes: []string{`stats.stdev([1, 2, 3])`, `stats.stdev([1, 2, 3], {"population": true})`}},
		"fn:stats.tTestIndependent":             {probes: []string{`stats.tTestIndependent([1.0f, 2.0f, 3.0f], [2.0f, 4.0f, 7.0f])`, `stats.tTestIndependent([1.0f, 2.0f, 3.0f], [2.0f, 4.0f, 7.0f], {"equalVar": false})`}},
		"fn:stats.tTestOneSample":               {probes: []string{`stats.tTestOneSample([1.0f, 2.0f, 3.0f], 2.5f)`}},
		"fn:stats.tTestPaired":                  {probes: []string{`stats.tTestPaired([1.0f, 2.0f, 3.0f], [2.0f, 4.0f, 7.0f])`}},
		"fn:stats.variance":                     {probes: []string{`stats.variance([1, 2, 3])`, `stats.variance([1, 2, 3], {"population": true})`}},
		"fn:stats.weightedMean":                 {probes: []string{`stats.weightedMean([1, 2, 3], [1, 1, 2])`}},
		"fn:stats.zscores":                      {probes: []string{`stats.zscores([1, 2, 3])`}},
		"method:stats.Distribution.cdf":         {setup: `stats.Distribution d = stats.normal(0.0f, 1.0f);`, probes: []string{`d.cdf(0.5f)`}},
		"method:stats.Distribution.mean":        {setup: `stats.Distribution d = stats.normal(0.0f, 1.0f);`, probes: []string{`d.mean()`}},
		"method:stats.Distribution.pdf":         {setup: `stats.Distribution d = stats.normal(0.0f, 1.0f);`, probes: []string{`d.pdf(0.5f)`, `stats.poisson(2.0f).pdf(1.0f)`}},
		"method:stats.Distribution.ppf":         {setup: `stats.Distribution d = stats.normal(0.0f, 1.0f);`, probes: []string{`d.ppf(0.5f)`}},
		"method:stats.Distribution.sample":      {setup: `stats.Distribution d = stats.normal(0.0f, 1.0f);`, uses: []string{"ndarray"}, probes: []string{`d.sample(3, {"seed": 1})`, `stats.poisson(2.0f).sample(2, {"seed": 1})`}},
		"method:stats.Distribution.std":         {setup: `stats.Distribution d = stats.normal(0.0f, 1.0f);`, probes: []string{`d.std()`}},
		"method:stats.Distribution.variance":    {setup: `stats.Distribution d = stats.normal(0.0f, 1.0f);`, probes: []string{`d.variance()`}},

		// strbuilder: each probe disposes the handle it opens.
		"fn:strbuilder.new": {setup: `let run = func(?string initial): strbuilder.StringBuilder {
        let sb = initial == null ? strbuilder.new() : strbuilder.new(initial as string);
        strbuilder.dispose(sb);
        return sb;
    };`, probes: []string{`run(null)`, `run("x")`}},
		"fn:strbuilder.append": {setup: `let run = func(): strbuilder.StringBuilder {
        let sb = strbuilder.new("x");
        let out = strbuilder.append(sb, "a");
        strbuilder.dispose(sb);
        return out;
    };`, probes: []string{`run()`}},
		"fn:strbuilder.appendLine": {setup: `let run = func(): strbuilder.StringBuilder {
        let sb = strbuilder.new("x");
        let out = strbuilder.appendLine(sb, "a");
        strbuilder.dispose(sb);
        return out;
    };`, probes: []string{`run()`}},
		"fn:strbuilder.build": {setup: `let run = func(): string {
        let sb = strbuilder.new("x");
        let out = strbuilder.build(sb);
        strbuilder.dispose(sb);
        return out;
    };`, probes: []string{`run()`}},
		"fn:strbuilder.clear": {setup: `let run = func(): strbuilder.StringBuilder {
        let sb = strbuilder.new("x");
        let out = strbuilder.clear(sb);
        strbuilder.dispose(sb);
        return out;
    };`, probes: []string{`run()`}},
		"fn:strbuilder.length": {setup: `let run = func(): int {
        let sb = strbuilder.new("x");
        let out = strbuilder.length(sb);
        strbuilder.dispose(sb);
        return out;
    };`, probes: []string{`run()`}},
		"fn:strbuilder.dispose":                {setup: `let sb = strbuilder.new("x");`, probes: []string{`strbuilder.dispose(sb)`, `strbuilder.dispose(sb)`}},
		"method:strings.StringBuilder.dispose": {setup: `strings.StringBuilder sb = strings.StringBuilder("x");`, probes: []string{`sb.dispose()`}},

		"fn:string.compare":        {probes: []string{`string.compare("a", "b")`}},
		"fn:string.equalsFold":     {probes: []string{`string.equalsFold("A", "a")`}},
		"fn:string.fromCodePoint":  {probes: []string{`string.fromCodePoint(65)`}},
		"fn:string.fromCodePoints": {probes: []string{`string.fromCodePoints([65, 66])`}},
		"fn:unicode.isNormalized":  {probes: []string{`unicode.isNormalized("a", "NFC")`}},
		"fn:unicode.normalize":     {probes: []string{`unicode.normalize("a", "NFD")`}},

		"fn:uuid.fromBytes":     {probes: []string{`uuid.fromBytes(uuid.toBytes(uuid.nil()))`}},
		"fn:uuid.isValid":       {probes: []string{`uuid.isValid("x")`}},
		"fn:uuid.namespaceDNS":  {probes: []string{`uuid.namespaceDNS()`}},
		"fn:uuid.namespaceOID":  {probes: []string{`uuid.namespaceOID()`}},
		"fn:uuid.namespaceURL":  {probes: []string{`uuid.namespaceURL()`}},
		"fn:uuid.namespaceX500": {probes: []string{`uuid.namespaceX500()`}},
		"fn:uuid.nil":           {probes: []string{`uuid.nil()`}},
		"fn:uuid.parse":         {probes: []string{`uuid.parse("6BA7B810-9DAD-11D1-80B4-00C04FD430C8")`}},
		"fn:uuid.toBytes":       {probes: []string{`uuid.toBytes(uuid.nil())`}},
		"fn:uuid.ulid":          {probes: []string{`uuid.ulid()`}},
		"fn:uuid.v1":            {probes: []string{`uuid.v1()`}},
		"fn:uuid.v3":            {probes: []string{`uuid.v3(uuid.namespaceDNS(), "example.com")`}},
		"fn:uuid.v4":            {probes: []string{`uuid.v4()`}},
		"fn:uuid.v5":            {probes: []string{`uuid.v5(uuid.namespaceDNS(), "example.com")`}},
		"fn:uuid.v7":            {probes: []string{`uuid.v7()`}},

		"fn:vecmath.normalize":      {uses: []string{"binary"}, probes: []string{`vecmath.normalize(binary.pack("<ff", 3.0f, 4.0f))`, `vecmath.normalize([3.0f, 4.0f])`, `vecmath.normalize([[3.0f, 4.0f], [1.0f, 0.0f]])`}},
		"fn:vecmath.score":          {uses: []string{"binary"}, probes: []string{`vecmath.score("dot", binary.pack("<ff", 1.0f, 2.0f), [1, 2])`, `vecmath.score("cosine", [1.0f, 0.0f], [1.0f, 1.0f])`}},
		"fn:vecmath.semanticSearch": {probes: []string{`vecmath.semanticSearch([[1.0f, 0.0f]], [[1.0f, 0.0f], [0.0f, 1.0f]], 1)`, `vecmath.semanticSearch([[1.0f, 0.0f]], [[1.0f, 0.0f]], 1, "dot")`}},
		"fn:vecmath.topK":           {uses: []string{"binary"}, probes: []string{`vecmath.topK([binary.pack("<ff", 1.0f, 0.0f)], binary.pack("<ff", 1.0f, 0.0f), 1, "euclidean")`, `vecmath.topK([[1.0f, 0.0f], [0.0f, 1.0f]], [1.0f, 0.0f], 1, "cosine")`}},
	})
}
