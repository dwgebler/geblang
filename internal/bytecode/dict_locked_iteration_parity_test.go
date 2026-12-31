package bytecode_test

import "testing"

func TestParityDictIterationWhileTasksAndServersRun(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import http;

func build(int n): dict<string, int> {
    dict<string, int> d = {};
    for (let int i = n - 1; i >= 0; i = i - 1) {
        d["k${i}"] = i;
    }
    return d;
}

func render(dict<string, int> d): string {
    list<string> parts = [];
    for (k, v in d) {
        parts.push("${k}=${v}");
    }
    return parts.join(",");
}

async func inTask(int n): string {
    let d = build(n);
    let copied = d.copy();
    copied["extra"] = 1;
    return render(d) + " | " + render(copied) + " | " + "${d.keys()}";
}

let tasks = [inTask(3), inTask(16), inTask(25)];
for (t in tasks) {
    io.println(await t);
}
let server = http.listen("127.0.0.1:0", func(dict<string, any> req): any {
    list<string> names = [];
    for (k, v in req) {
        names.push(k as string);
    }
    names.sort();
    return render(build(20)) + " " + names.join(",");
});
let resp = http.get("http://" + http.serverAddr(server) + "/x");
http.close(server);
io.println(resp.text());
`)
	want := `k2=2,k1=1,k0=0 | k2=2,k1=1,k0=0,extra=1 | ["k2", "k1", "k0"]
k15=15,k14=14,k13=13,k12=12,k11=11,k10=10,k9=9,k8=8,k7=7,k6=6,k5=5,k4=4,k3=3,k2=2,k1=1,k0=0 | k15=15,k14=14,k13=13,k12=12,k11=11,k10=10,k9=9,k8=8,k7=7,k6=6,k5=5,k4=4,k3=3,k2=2,k1=1,k0=0,extra=1 | ["k15", "k14", "k13", "k12", "k11", "k10", "k9", "k8", "k7", "k6", "k5", "k4", "k3", "k2", "k1", "k0"]
k24=24,k23=23,k22=22,k21=21,k20=20,k19=19,k18=18,k17=17,k16=16,k15=15,k14=14,k13=13,k12=12,k11=11,k10=10,k9=9,k8=8,k7=7,k6=6,k5=5,k4=4,k3=3,k2=2,k1=1,k0=0 | k24=24,k23=23,k22=22,k21=21,k20=20,k19=19,k18=18,k17=17,k16=16,k15=15,k14=14,k13=13,k12=12,k11=11,k10=10,k9=9,k8=8,k7=7,k6=6,k5=5,k4=4,k3=3,k2=2,k1=1,k0=0,extra=1 | ["k24", "k23", "k22", "k21", "k20", "k19", "k18", "k17", "k16", "k15", "k14", "k13", "k12", "k11", "k10", "k9", "k8", "k7", "k6", "k5", "k4", "k3", "k2", "k1", "k0"]
k19=19,k18=18,k17=17,k16=16,k15=15,k14=14,k13=13,k12=12,k11=11,k10=10,k9=9,k8=8,k7=7,k6=6,k5=5,k4=4,k3=3,k2=2,k1=1,k0=0 body,clientIp,headers,host,method,path,query,rawPath,remoteAddr,scheme,viaTrustedProxy
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
