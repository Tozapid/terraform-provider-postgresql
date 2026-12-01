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
	// The CA files go to the cache directory: a test one.
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	caPath := writeTestFile(t, "ca.pem", testPEMCA)
	certPath := writeTestFile(t, "cert.pem", testPEMCert)
	keyPath := writeTestFile(t, "key.pem", testPEMKey)

	cases := []struct {
		name   string
		config Config
		inline bool
		// rootCertFile: sslrootcert must be a file (not caPath) holding testPEMCA.
		rootCertFile        bool
		rootCert, cert, key string
	}{
		{
			name:     "paths only: left as paths",
			config:   Config{SSLRootCertPath: caPath, SSLClientCert: &ClientCertificateConfig{CertificatePath: certPath, KeyPath: keyPath}},
			rootCert: caPath, cert: certPath, key: keyPath,
		},
		{
			name:         "root certificate data, no client certificate: written to a file",
			config:       Config{SSLRootCertPath: testPEMCA},
			rootCertFile: true,
		},
		{
			name:         "root certificate data, client certificate files: written to a file",
			config:       Config{SSLRootCertPath: testPEMCA, SSLClientCert: &ClientCertificateConfig{CertificatePath: certPath, KeyPath: keyPath}},
			rootCertFile: true, cert: certPath, key: keyPath,
		},
		{
			name:     "inline client certificate, root certificate file: the file is read",
			config:   Config{SSLRootCertPath: caPath, SSLClientCert: &ClientCertificateConfig{CertificatePath: testPEMCert, KeyPath: testPEMKey, SSLInline: true}},
			inline:   true,
			rootCert: testPEMCA, cert: testPEMCert, key: testPEMKey,
		},
		{
			name:     "inline client certificate, root certificate data",
			config:   Config{SSLRootCertPath: testPEMCA, SSLClientCert: &ClientCertificateConfig{CertificatePath: testPEMCert, KeyPath: testPEMKey, SSLInline: true}},
			inline:   true,
			rootCert: testPEMCA, cert: testPEMCert, key: testPEMKey,
		},
		{
			name:   "inline client certificate, no root certificate",
			config: Config{SSLClientCert: &ClientCertificateConfig{CertificatePath: testPEMCert, KeyPath: testPEMKey, SSLInline: true}},
			inline: true,
			cert:   testPEMCert, key: testPEMKey,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config := c.config
			if err := inlineSSLFiles(&config); err != nil {
				t.Fatal(err)
			}
			if config.SSLInline != c.inline {
				t.Errorf("SSLInline = %v, expected %v", config.SSLInline, c.inline)
			}
			if c.rootCertFile {
				if isPEM(config.SSLRootCertPath) || config.SSLRootCertPath == caPath {
					t.Fatalf("sslrootcert = %q, expected a new file", config.SSLRootCertPath)
				}
				data, err := os.ReadFile(config.SSLRootCertPath)
				if err != nil || string(data) != testPEMCA {
					t.Errorf("sslrootcert file %s holds %q (%v)", config.SSLRootCertPath, data, err)
				}
				info, err := os.Stat(config.SSLRootCertPath)
				if err != nil || info.Mode().Perm()&0o077 != 0 {
					t.Errorf("sslrootcert file %s is readable by others (%v, %v)", config.SSLRootCertPath, info.Mode(), err)
				}
			} else if config.SSLRootCertPath != c.rootCert {
				t.Errorf("sslrootcert = %q, expected %q", config.SSLRootCertPath, c.rootCert)
			}
			if config.SSLClientCert != nil {
				if config.SSLClientCert.CertificatePath != c.cert || config.SSLClientCert.KeyPath != c.key {
					t.Errorf("client certificate = %q / %q, expected %q / %q",
						config.SSLClientCert.CertificatePath, config.SSLClientCert.KeyPath, c.cert, c.key)
				}
			}

			params := config.connParams()
			if hasInline := slices.Contains(params, "sslinline=true"); hasInline != c.inline {
				t.Errorf("connection parameters %v: sslinline=true present %v, expected %v", params, hasInline, c.inline)
			}
		})
	}
}

func TestWriteCAFile(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	first, err := writeCAFile(testPEMCA)
	if err != nil {
		t.Fatal(err)
	}
	again, err := writeCAFile(testPEMCA)
	if err != nil || again != first {
		t.Fatalf("the same data gave %q, then %q (%v)", first, again, err)
	}
	other, err := writeCAFile(testPEMCert)
	if err != nil || other == first {
		t.Fatalf("other data gave the same file %q (%v)", other, err)
	}

	// A file at its path with other data is replaced.
	if err := os.WriteFile(first, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := writeCAFile(testPEMCA); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(first); string(data) != testPEMCA {
		t.Errorf("the tampered file was kept: %q", data)
	}
	if entries, _ := os.ReadDir(filepath.Dir(first)); len(entries) != 2 || strings.HasSuffix(entries[0].Name(), ".tmp") {
		t.Errorf("unexpected files in the cache directory: %v", entries)
	}
}
