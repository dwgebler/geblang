package bytecode_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"strconv"
	"testing"
	"time"
)

type testPKI struct {
	caPEM      string
	serverCert tls.Certificate
	clientPEM  string
	clientKey  string
	caPool     *x509.CertPool
}

// newTestPKI issues a localhost-only server cert (no IP SAN) and a client cert from one CA.
func newTestPKI(t *testing.T) testPKI {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("ca: %v", err)
	}
	caCert, _ := x509.ParseCertificate(caDER)
	issue := func(serial int64, cn string, dns []string, usage x509.ExtKeyUsage) ([]byte, *ecdsa.PrivateKey) {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(serial),
			Subject:      pkix.Name{CommonName: cn},
			DNSNames:     dns,
			NotBefore:    time.Now().Add(-time.Hour),
			NotAfter:     time.Now().Add(time.Hour),
			KeyUsage:     x509.KeyUsageDigitalSignature,
			ExtKeyUsage:  []x509.ExtKeyUsage{usage},
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
		if err != nil {
			t.Fatalf("issue %s: %v", cn, err)
		}
		return der, key
	}
	pemOf := func(kind string, der []byte) string {
		return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}))
	}
	keyPEM := func(k *ecdsa.PrivateKey) string {
		der, _ := x509.MarshalECPrivateKey(k)
		return pemOf("EC PRIVATE KEY", der)
	}
	srvDER, srvKey := issue(2, "localhost", []string{"localhost"}, x509.ExtKeyUsageServerAuth)
	serverCert, err := tls.X509KeyPair([]byte(pemOf("CERTIFICATE", srvDER)), []byte(keyPEM(srvKey)))
	if err != nil {
		t.Fatalf("server pair: %v", err)
	}
	cliDER, cliKey := issue(3, "client", nil, x509.ExtKeyUsageClientAuth)
	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	return testPKI{
		caPEM:      pemOf("CERTIFICATE", caDER),
		serverCert: serverCert,
		clientPEM:  pemOf("CERTIFICATE", cliDER),
		clientKey:  keyPEM(cliKey),
		caPool:     pool,
	}
}

// tlsListen serves each accepted TLS connection with serve; requireClient demands a CA-signed client cert.
func tlsListen(t *testing.T, pki testPKI, requireClient bool, serve func(net.Conn)) string {
	t.Helper()
	cfg := &tls.Config{Certificates: []tls.Certificate{pki.serverCert}}
	if requireClient {
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
		cfg.ClientCAs = pki.caPool
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(conn)
		}
	}()
	return ln.Addr().String()
}

// plainGreeter is a non-TLS server that writes greeting and closes, so a TLS client sees a bad record header.
func plainGreeter(t *testing.T, greeting string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte(greeting))
			conn.Close()
		}
	}()
	return ln.Addr().String()
}

func geblangString(s string) string {
	return strconv.Quote(s)
}

func TestParityRedisTLS(t *testing.T) {
	pki := newTestPKI(t)
	addr := tlsListen(t, pki, false, serveFakeRedis)
	mtlsAddr := tlsListen(t, pki, true, serveFakeRedis)
	plainAddr := plainGreeter(t, "+PONG\r\n")
	ca := geblangString(pki.caPEM)
	src := `import io;
import redis;
let ca = ` + ca + `;
let trusted = redis.connect("` + addr + `", {"tls": {"caCerts": ca, "serverName": "localhost"}});
io.println(trusted.ping());
let sub = trusted.subscribe("news");
io.println(sub.next(2000)["message"]);
sub.close();
trusted.close();
let insecure = redis.connect("` + addr + `", {"tls": {"verify": false}});
io.println(insecure.ping());
insecure.close();
let mutual = redis.connect("` + mtlsAddr + `", {"tls": {"caCerts": ca, "serverName": "localhost", "clientCert": ` + geblangString(pki.clientPEM) + `, "clientKey": ` + geblangString(pki.clientKey) + `}});
io.println(mutual.ping());
mutual.close();
try {
    redis.connect("` + addr + `", {"tls": true});
} catch (TlsError e) {
    io.println("untrusted: TlsError");
}
try {
    redis.connect("` + addr + `", {"tls": {"caCerts": ca}});
} catch (TlsError e) {
    io.println("wrong name: TlsError");
}
try {
    redis.connect("` + plainAddr + `", {"tls": {"verify": false}});
} catch (TlsError e) {
    io.println("plain server: TlsError");
}
let plainToTls = redis.connect("` + addr + `");
try {
    plainToTls.ping();
} catch (Error e) {
    io.println("plain client rejected");
}
try {
    redis.connect("` + addr + `", {"tls": "yes"});
} catch (Error e) {
    io.println(e.message.contains("tls must be bool or dict"));
}
`
	ev, vm := parityOutputsStdlib(t, src)
	if ev != vm {
		t.Fatalf("output mismatch:\n  evaluator: %q\n  vm:        %q", ev, vm)
	}
	want := "true\nhello news\ntrue\ntrue\nuntrusted: TlsError\nwrong name: TlsError\nplain server: TlsError\nplain client rejected\ntrue\n"
	if ev != want {
		t.Fatalf("got %q\nwant %q", ev, want)
	}
}
