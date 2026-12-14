package eidrp

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func selfSigned(t *testing.T, cn string) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

func TestLoadClientCertificate(t *testing.T) {
	certPEM, keyPEM := selfSigned(t, "rp.example")
	dir := t.TempDir()
	certFile, keyFile := filepath.Join(dir, "rp.crt"), filepath.Join(dir, "rp.key")
	if err := os.WriteFile(certFile, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	envOf := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	if c, err := loadClientCertificate(envOf(nil)); c != nil || err != nil {
		t.Fatalf("nothing configured: %v %v", c, err)
	}
	if c, err := loadClientCertificate(envOf(map[string]string{"EID_MTLS_CERT_FILE": certFile, "EID_MTLS_KEY_FILE": keyFile})); c == nil || err != nil {
		t.Fatalf("files: %v", err)
	}
	inline := map[string]string{
		"EID_MTLS_CERT_PEM": strings.ReplaceAll(string(certPEM), "\n", `\n`),
		"EID_MTLS_KEY_PEM":  strings.ReplaceAll(string(keyPEM), "\n", `\n`),
	}
	if c, err := loadClientCertificate(envOf(inline)); c == nil || err != nil {
		t.Fatalf("inline with escaped newlines: %v", err)
	}
	if _, err := loadClientCertificate(envOf(map[string]string{"EID_MTLS_CERT_FILE": certFile})); err == nil {
		t.Fatal("a certificate without its key was accepted")
	}
	_, otherKey := selfSigned(t, "other")
	if _, err := loadClientCertificate(envOf(map[string]string{"EID_MTLS_CERT_PEM": string(certPEM), "EID_MTLS_KEY_PEM": string(otherKey)})); err == nil {
		t.Fatal("a key that is not the certificate's was accepted")
	}
	if _, err := loadClientCertificate(envOf(map[string]string{"EID_MTLS_CERT_FILE": filepath.Join(dir, "missing"), "EID_MTLS_KEY_FILE": keyFile})); err == nil {
		t.Fatal("a missing file was accepted")
	}
}

// The RP-API client presents the certificate to a server that demands one.
func TestClientPresentsCertificate(t *testing.T) {
	certPEM, keyPEM := selfSigned(t, "rp.example")
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.TLS.PeerCertificates) == 0 {
			http.Error(w, "mTLS required", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(r.TLS.PeerCertificates[0].Subject.CommonName))
	}))
	server.TLS = &tls.Config{ClientAuth: tls.RequestClientCert}
	server.StartTLS()
	defer server.Close()
	trust := server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs

	for name, cert := range map[string]*tls.Certificate{"with": &pair, "without": nil} {
		c := newHTTPClient(5*time.Second, cert)
		if tr, ok := c.Transport.(*http.Transport); ok {
			tr.TLSClientConfig.RootCAs = trust
		} else {
			c.Transport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: trust}}
		}
		resp, err := c.Get(server.URL)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		_ = resp.Body.Close()
		if want := map[string]int{"with": 200, "without": 401}[name]; resp.StatusCode != want {
			t.Fatalf("%s a certificate: status %d, want %d", name, resp.StatusCode, want)
		}
	}
}
