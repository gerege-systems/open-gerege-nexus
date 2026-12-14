package eidrp

import (
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// eID Mongolia may require a relying party to present a client certificate on
// every RP-API call, in addition to the Bearer secret (`require_mtls`; the
// answer without one is 401 "mTLS client сертификат заавал"). The certificate
// is issued by the eID Mongolia Organization Issuing CA from a CSR the
// deployment sends; its private key never leaves the host.
//
//	EID_MTLS_CERT_FILE / EID_MTLS_CERT_PEM  the issued certificate, chain after it
//	EID_MTLS_KEY_FILE  / EID_MTLS_KEY_PEM   its private key
//
// Neither set: no client certificate, as before. Only one set, or a pair that
// does not load, is a misconfiguration and is logged once at start-up; the
// calls then go out without a certificate and eID answers 401, which is the
// visible failure.

var (
	clientCertOnce sync.Once
	clientCert     *tls.Certificate
)

// ClientCertificate loads the relying party's mTLS certificate from the
// environment, once. nil when none is configured or it failed to load.
func ClientCertificate() *tls.Certificate {
	clientCertOnce.Do(func() {
		cert, err := loadClientCertificate(os.Getenv)
		if err != nil {
			slog.Error("eid: the mTLS client certificate is not usable; RP-API calls go without one", "error", err)
			return
		}
		clientCert = cert
		if cert != nil && cert.Leaf != nil {
			slog.Info("eid: RP-API calls present an mTLS client certificate",
				"subject", cert.Leaf.Subject.String(), "not_after", cert.Leaf.NotAfter.Format(time.RFC3339))
		}
	})
	return clientCert
}

func loadClientCertificate(env func(string) string) (*tls.Certificate, error) {
	certPEM, err := pemSetting(env, "EID_MTLS_CERT_PEM", "EID_MTLS_CERT_FILE")
	if err != nil {
		return nil, err
	}
	keyPEM, err := pemSetting(env, "EID_MTLS_KEY_PEM", "EID_MTLS_KEY_FILE")
	if err != nil {
		return nil, err
	}
	switch {
	case len(certPEM) == 0 && len(keyPEM) == 0:
		return nil, nil
	case len(certPEM) == 0 || len(keyPEM) == 0:
		return nil, errors.New("set both the certificate (EID_MTLS_CERT_*) and its key (EID_MTLS_KEY_*)")
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("the certificate and key do not load as a pair: %w", err)
	}
	return &cert, nil
}

func pemSetting(env func(string) string, inline, file string) ([]byte, error) {
	if v := strings.TrimSpace(env(inline)); v != "" {
		// An env file cannot hold newlines; a literal \n stands for one.
		return []byte(strings.ReplaceAll(v, `\n`, "\n")), nil
	}
	path := strings.TrimSpace(env(file))
	if path == "" {
		return nil, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return b, nil
}

// HTTPClient is the client for calls to eID's RP-API: the timeout given, and
// the relying party's client certificate when one is configured.
func HTTPClient(timeout time.Duration) *http.Client {
	return newHTTPClient(timeout, ClientCertificate())
}

func newHTTPClient(timeout time.Duration, cert *tls.Certificate) *http.Client {
	if cert == nil {
		return &http.Client{Timeout: timeout}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{*cert},
	}
	return &http.Client{Timeout: timeout, Transport: transport}
}
