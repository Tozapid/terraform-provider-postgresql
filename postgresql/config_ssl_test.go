package postgresql

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	testPEMCA   = "-----BEGIN CERTIFICATE-----\nca\n-----END CERTIFICATE-----\n"
	testPEMCert = "-----BEGIN CERTIFICATE-----\ncert\n-----END CERTIFICATE-----\n"
	testPEMKey  = "-----BEGIN PRIVATE KEY-----\nkey\n-----END PRIVATE KEY-----\n"
)

func writeTestFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInlineSSLFiles(t *testing.T) {
	caPath := writeTestFile(t, "ca.pem", testPEMCA)
	certPath := writeTestFile(t, "cert.pem", testPEMCert)
	keyPath := writeTestFile(t, "key.pem", testPEMKey)

	cases := []struct {
		name                 string
		config               Config
		inline               bool
		rootCert, cert, key  string
		expectErrorSubstring string
	}{
		{
			name:     "paths only: left as paths",
			config:   Config{SSLRootCertPath: caPath, SSLClientCert: &ClientCertificateConfig{CertificatePath: certPath, KeyPath: keyPath}},
			rootCert: caPath, cert: certPath, key: keyPath,
		},
		{
			name:     "root certificate data, no client certificate",
			config:   Config{SSLRootCertPath: testPEMCA},
			inline:   true,
			rootCert: testPEMCA,
		},
		{
			name:     "root certificate data, client certificate files: the files are read",
			config:   Config{SSLRootCertPath: testPEMCA, SSLClientCert: &ClientCertificateConfig{CertificatePath: certPath, KeyPath: keyPath}},
			inline:   true,
			rootCert: testPEMCA, cert: testPEMCert, key: testPEMKey,
		},
		{
			name:     "inline client certificate, root certificate file: the file is read",
			config:   Config{SSLRootCertPath: caPath, SSLClientCert: &ClientCertificateConfig{CertificatePath: testPEMCert, KeyPath: testPEMKey, SSLInline: true}},
			inline:   true,
			rootCert: testPEMCA, cert: testPEMCert, key: testPEMKey,
		},
		{
			name:     "inline client certificate, no root certificate",
			config:   Config{SSLClientCert: &ClientCertificateConfig{CertificatePath: testPEMCert, KeyPath: testPEMKey, SSLInline: true}},
			inline:   true,
			rootCert: "", cert: testPEMCert, key: testPEMKey,
		},
		{
			name:                 "missing file",
			config:               Config{SSLRootCertPath: testPEMCA, SSLClientCert: &ClientCertificateConfig{CertificatePath: "/nonexistent/cert.pem", KeyPath: keyPath}},
			expectErrorSubstring: "could not read clientcert.cert",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config := c.config
			err := inlineSSLFiles(&config)
			if c.expectErrorSubstring != "" {
				if err == nil || !strings.Contains(err.Error(), c.expectErrorSubstring) {
					t.Fatalf("error %v, expected %q", err, c.expectErrorSubstring)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if config.SSLInline != c.inline {
				t.Errorf("SSLInline = %v, expected %v", config.SSLInline, c.inline)
			}
			if config.SSLRootCertPath != c.rootCert {
				t.Errorf("sslrootcert = %q, expected %q", config.SSLRootCertPath, c.rootCert)
			}
			if config.SSLClientCert != nil {
				if config.SSLClientCert.CertificatePath != c.cert || config.SSLClientCert.KeyPath != c.key {
					t.Errorf("client certificate = %q / %q, expected %q / %q",
						config.SSLClientCert.CertificatePath, config.SSLClientCert.KeyPath, c.cert, c.key)
				}
			}

			params := config.connParams()
			hasInline := slices.Contains(params, "sslinline=true")
			if hasInline != c.inline {
				t.Errorf("connection parameters %v: sslinline=true present %v, expected %v", params, hasInline, c.inline)
			}
		})
	}
}
