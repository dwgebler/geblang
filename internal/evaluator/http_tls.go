package evaluator

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/crypto/acme/autocert"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

var (
	clientTLSKeys = []string{"minVersion", "verify", "caCerts", "caCertsOnly", "clientCert", "clientKey", "serverName"}
	serverTLSKeys = []string{"cert", "key", "selfSigned", "autoCert", "autoCertCacheDir", "autoCertEmail", "minVersion", "clientCa", "clientAuth"}
)

func pemBytesFromValue(v runtime.Value, label string) ([]byte, error) {
	switch x := v.(type) {
	case runtime.String:
		return []byte(x.Value), nil
	case runtime.Bytes:
		return x.Value, nil
	default:
		return nil, native.OptionValueError("%s must be a PEM string or bytes", label)
	}
}

// buildHTTPClientTLSConfig parses a client `tls` options block. Returns nil
// when nothing about TLS was customised (the default secure transport stands).
func buildHTTPClientTLSConfig(tlsVal runtime.Value, label string) (*tls.Config, error) {
	opts, ok := tlsVal.(runtime.Dict)
	if !ok {
		return nil, native.OptionValueError("%s tls must be a dict", label)
	}
	if err := native.CheckOptionKeys(opts, label+" tls", clientTLSKeys); err != nil {
		return nil, err
	}
	return clientTLSConfig(opts, label)
}

func clientTLSConfig(opts runtime.Dict, label string) (*tls.Config, error) {
	cfg := &tls.Config{} //nolint:gosec // verify:false is an explicit opt-in below
	changed := false
	if version, ok, err := tlsMinVersionOption(opts, label); err != nil {
		return nil, err
	} else if ok {
		cfg.MinVersion = version
		changed = true
	}
	verify, hasVerify, err := optionBool(opts, "verify", label+" tls.verify")
	if err != nil {
		return nil, err
	}
	caCertsOnly, _, err := optionBool(opts, "caCertsOnly", label+" tls.caCertsOnly")
	if err != nil {
		return nil, err
	}
	if _, hasCA := dictField(opts, "caCerts"); caCertsOnly && !hasCA {
		return nil, native.OptionValueError("%s tls.caCertsOnly needs tls.caCerts", label)
	}
	if name, ok := dictField(opts, "serverName"); ok {
		s, ok := name.(runtime.String)
		if !ok {
			return nil, native.OptionValueError("%s tls.serverName must be string", label)
		}
		cfg.ServerName = s.Value
		changed = true
	}
	if hasVerify && !verify {
		cfg.InsecureSkipVerify = true
		changed = true
	}
	if caVal, ok := dictField(opts, "caCerts"); ok {
		caPEM, err := pemBytesFromValue(caVal, label+" tls.caCerts")
		if err != nil {
			return nil, err
		}
		var pool *x509.CertPool
		if caCertsOnly {
			pool = x509.NewCertPool()
		} else if sys, err := x509.SystemCertPool(); err == nil && sys != nil {
			pool = sys
		} else {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(caPEM) {
			return nil, native.OptionValueError("%s tls.caCerts: no valid certificate found", label)
		}
		cfg.RootCAs = pool
		changed = true
	}
	cert, err := tlsKeyPairFromOpts(opts, "clientCert", "clientKey", label)
	if err != nil {
		return nil, err
	}
	if cert != nil {
		cfg.Certificates = []tls.Certificate{*cert}
		changed = true
	}
	if !changed {
		return nil, nil
	}
	return cfg, nil
}

// buildHTTPServerTLSConfig parses a server opts dict's `tls` block. Returns
// (nil, nil, nil) for plain HTTP. certPEM is the served certificate, exposed
// to callers via http.serverCert so a client can trust it precisely.
func buildHTTPServerTLSConfig(optsVal runtime.Value, addr, label string) (*tls.Config, []byte, error) {
	opts, ok := optsVal.(runtime.Dict)
	if !ok {
		return nil, nil, nil
	}
	tlsVal, ok := dictField(opts, "tls")
	if !ok {
		return nil, nil, nil
	}
	tlsOpts, ok := tlsVal.(runtime.Dict)
	if !ok {
		return nil, nil, native.OptionValueError("%s tls must be a dict", label)
	}
	if err := native.CheckOptionKeys(tlsOpts, label+" tls", serverTLSKeys); err != nil {
		return nil, nil, err
	}
	_, hasCert := dictField(tlsOpts, "cert")
	_, hasKey := dictField(tlsOpts, "key")
	selfVal, hasSelf := dictField(tlsOpts, "selfSigned")
	autoCertVal, hasAutoCert := dictField(tlsOpts, "autoCert")
	if (hasCert || hasKey) && hasSelf {
		return nil, nil, native.OptionValueError("%s tls: use either cert/key or selfSigned, not both", label)
	}
	if hasAutoCert && (hasCert || hasKey || hasSelf) {
		return nil, nil, native.OptionValueError("%s tls: use either autoCert or cert/key/selfSigned, not both", label)
	}
	if hasAutoCert {
		mgr, err := autocertManager(tlsOpts, autoCertVal, label)
		if err != nil {
			return nil, nil, err
		}
		cfg := mgr.TLSConfig()
		if err := applyServerTLSOptions(cfg, tlsOpts, label); err != nil {
			return nil, nil, err
		}
		return cfg, nil, nil
	}
	var cfg *tls.Config
	var certPEM []byte
	switch {
	case hasCert || hasKey:
		cert, err := tlsKeyPairFromOpts(tlsOpts, "cert", "key", label)
		if err != nil {
			return nil, nil, err
		}
		certPEM, _ = pemBytesFromValue(mustField(tlsOpts, "cert"), label)
		cfg = &tls.Config{Certificates: []tls.Certificate{*cert}}
	case hasSelf:
		hosts, err := selfSignedHosts(selfVal, addr, label)
		if err != nil {
			return nil, nil, err
		}
		cert, pem, err := generateSelfSignedTLSCert(hosts)
		if err != nil {
			return nil, nil, fmt.Errorf("%s tls.selfSigned: %v", label, err)
		}
		cfg, certPEM = &tls.Config{Certificates: []tls.Certificate{cert}}, pem
	default:
		return nil, nil, native.OptionValueError("%s tls: provide cert/key or selfSigned: true", label)
	}
	if err := applyServerTLSOptions(cfg, tlsOpts, label); err != nil {
		return nil, nil, err
	}
	return cfg, certPEM, nil
}

func applyServerTLSOptions(cfg *tls.Config, tlsOpts runtime.Dict, label string) error {
	if version, ok, err := tlsMinVersionOption(tlsOpts, label); err != nil {
		return err
	} else if ok {
		cfg.MinVersion = version
	}
	return applyServerClientAuth(cfg, tlsOpts, label)
}

// tlsMinVersionOption reads tls.minVersion, "1.2" or "1.3".
func tlsMinVersionOption(opts runtime.Dict, label string) (uint16, bool, error) {
	value, ok := dictField(opts, "minVersion")
	if !ok {
		return 0, false, nil
	}
	if text, isString := value.(runtime.String); isString {
		switch text.Value {
		case "1.2":
			return tls.VersionTLS12, true, nil
		case "1.3":
			return tls.VersionTLS13, true, nil
		}
	}
	return 0, false, runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("%s tls.minVersion must be \"1.2\" or \"1.3\"", label)}
}

// withRequestTLS returns a copy of client using the tls block of a per-call options dict.
func withRequestTLS(client *http.Client, opts runtime.Dict, label string) (*http.Client, error) {
	tlsVal, ok := dictField(opts, "tls")
	if !ok {
		return client, nil
	}
	cfg, err := buildHTTPClientTLSConfig(tlsVal, label)
	if err != nil || cfg == nil {
		return client, err
	}
	base := http.DefaultTransport.(*http.Transport)
	if own, ok := client.Transport.(*http.Transport); ok {
		base = own
	}
	transport := base.Clone()
	// Serves one call, so a kept-alive connection could never be reused.
	transport.DisableKeepAlives = true
	transport.TLSClientConfig = cfg
	configured := *client
	configured.Transport = transport
	return &configured, nil
}

// autocertManager builds an ACME (Let's Encrypt) certificate manager from
// the tls block. autoCert is a host string or list of hosts (the allowlist);
// autoCertCacheDir persists issued certs (defaults to the per-user cache dir, required without one);
// autoCertEmail sets the ACME account contact. Certificates are obtained via
// TLS-ALPN-01 on the served listener.
func autocertManager(tlsOpts runtime.Dict, autoCertVal runtime.Value, label string) (*autocert.Manager, error) {
	var hosts []string
	switch v := autoCertVal.(type) {
	case runtime.String:
		hosts = []string{v.Value}
	case *runtime.List:
		for i, el := range v.Elements {
			s, ok := el.(runtime.String)
			if !ok {
				return nil, native.OptionValueError("%s tls.autoCert[%d] must be a string host", label, i)
			}
			hosts = append(hosts, s.Value)
		}
	default:
		return nil, native.OptionValueError("%s tls.autoCert must be a host string or list of hosts", label)
	}
	if len(hosts) == 0 {
		return nil, native.OptionValueError("%s tls.autoCert needs at least one host", label)
	}
	if err := native.RequireRestrictGroup(native.GroupFS, "tls.autoCert"); err != nil {
		return nil, err
	}
	m := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(hosts...),
	}
	dir, _, err := optionString(tlsOpts, "autoCertCacheDir", label+" tls.autoCertCacheDir")
	if err != nil {
		return nil, err
	}
	email, _, err := optionString(tlsOpts, "autoCertEmail", label+" tls.autoCertEmail")
	if err != nil {
		return nil, err
	}
	if dir != "" {
		m.Cache = autocert.DirCache(dir)
	} else {
		// A shared temp dir would let another local user plant or read the ACME account key.
		base, err := os.UserCacheDir()
		if err != nil || base == "" {
			return nil, fmt.Errorf("%s tls.autoCert: no per-user cache directory is available; set tls.autoCertCacheDir to a private directory", label)
		}
		m.Cache = autocert.DirCache(filepath.Join(base, "geblang-autocert"))
	}
	m.Email = email
	return m, nil
}

// applyServerClientAuth wires mutual-TLS client-certificate verification
// from the tls block: clientCa is the CA pool presented certs are checked
// against; clientAuth selects "require" (present-and-verify) or "optional"
// (verify only if offered). Absent clientCa leaves client auth off.
func applyServerClientAuth(cfg *tls.Config, tlsOpts runtime.Dict, label string) error {
	caVal, hasCa := dictField(tlsOpts, "clientCa")
	modeVal, hasMode := dictField(tlsOpts, "clientAuth")
	if !hasCa && !hasMode {
		return nil
	}
	if !hasCa {
		return native.OptionValueError("%s tls.clientAuth requires tls.clientCa", label)
	}
	caPEM, err := pemBytesFromValue(caVal, label+" tls.clientCa")
	if err != nil {
		return err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return native.OptionValueError("%s tls.clientCa: no valid certificate found", label)
	}
	cfg.ClientCAs = pool
	mode := "require"
	if hasMode {
		s, ok := modeVal.(runtime.String)
		if !ok {
			return native.OptionValueError("%s tls.clientAuth must be a string", label)
		}
		mode = s.Value
	}
	switch mode {
	case "require":
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	case "optional":
		cfg.ClientAuth = tls.VerifyClientCertIfGiven
	default:
		return native.OptionValueError("%s tls.clientAuth must be \"require\" or \"optional\"", label)
	}
	return nil
}

// clientCertDict renders a verified peer certificate as a Geblang dict for
// Request.clientCert(). Time fields are RFC 3339 UTC strings.
func clientCertDict(cert *x509.Certificate) runtime.Dict {
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "subject", runtime.String{Value: cert.Subject.String()})
	putDict(entries, "issuer", runtime.String{Value: cert.Issuer.String()})
	putDict(entries, "serialNumber", runtime.String{Value: cert.SerialNumber.String()})
	putDict(entries, "notBefore", runtime.String{Value: cert.NotBefore.UTC().Format(time.RFC3339)})
	putDict(entries, "notAfter", runtime.String{Value: cert.NotAfter.UTC().Format(time.RFC3339)})
	dns := make([]runtime.Value, len(cert.DNSNames))
	for i, n := range cert.DNSNames {
		dns[i] = runtime.String{Value: n}
	}
	putDict(entries, "dnsNames", &runtime.List{Elements: dns})
	return runtime.DictFromEntries(entries, nil)
}

func mustField(opts runtime.Dict, key string) runtime.Value {
	v, _ := dictField(opts, key)
	return v
}

// tlsKeyPairFromOpts loads a cert/key PEM pair under the given option names.
// Both must be present together; returns nil when neither is set.
func tlsKeyPairFromOpts(opts runtime.Dict, certKey, keyKey, label string) (*tls.Certificate, error) {
	certVal, hasCert := dictField(opts, certKey)
	keyVal, hasKey := dictField(opts, keyKey)
	if hasCert != hasKey {
		return nil, native.OptionValueError("%s tls: %s and %s must be provided together", label, certKey, keyKey)
	}
	if !hasCert {
		return nil, nil
	}
	certPEM, err := pemBytesFromValue(certVal, label+" tls."+certKey)
	if err != nil {
		return nil, err
	}
	keyPEM, err := pemBytesFromValue(keyVal, label+" tls."+keyKey)
	if err != nil {
		return nil, err
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, native.OptionValueError("%s tls.%s/%s: %v", label, certKey, keyKey, err)
	}
	return &pair, nil
}

func selfSignedHosts(selfVal runtime.Value, addr, label string) ([]string, error) {
	base := []string{"localhost", "127.0.0.1", "::1"}
	switch v := selfVal.(type) {
	case runtime.Bool:
		if !v.Value {
			return nil, native.OptionValueError("%s tls.selfSigned must be true or a list of hosts", label)
		}
		if host, _, err := net.SplitHostPort(addr); err == nil && host != "" && host != "0.0.0.0" && host != "::" {
			base = append(base, host)
		}
		return base, nil
	case *runtime.List:
		hosts := make([]string, 0, len(v.Elements))
		for i, elem := range v.Elements {
			s, ok := elem.(runtime.String)
			if !ok {
				return nil, native.OptionValueError("%s tls.selfSigned[%d] must be a string host", label, i)
			}
			hosts = append(hosts, s.Value)
		}
		if len(hosts) == 0 {
			return base, nil
		}
		return hosts, nil
	default:
		return nil, native.OptionValueError("%s tls.selfSigned must be true or a list of hosts", label)
	}
}

func generateSelfSignedTLSCert(hosts []string) (tls.Certificate, []byte, error) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	cn := "localhost"
	if len(hosts) > 0 {
		cn = hosts[0]
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: cn, Organization: []string{"Geblang self-signed"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(1, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	return pair, certPEM, nil
}
