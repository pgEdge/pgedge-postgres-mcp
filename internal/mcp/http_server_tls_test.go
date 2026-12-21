/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

package mcp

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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeSelfSignedCert writes a self-signed P-384 certificate and key for
// localhost into dir and returns their paths.
func writeSelfSignedCert(t *testing.T, dir string) (certFile, keyFile string) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}

	certFile = filepath.Join(dir, "server.crt")
	keyFile = filepath.Join(dir, "server.key")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(certFile, certPEM, 0o600); err != nil {
		t.Fatalf("write certificate: %v", err)
	}
	if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	return certFile, keyFile
}

func TestLoadTLSConfig_RequiresTLS13(t *testing.T) {
	certFile, keyFile := writeSelfSignedCert(t, t.TempDir())
	server := NewServer(&mockToolProvider{})

	tlsConfig, err := server.loadTLSConfig(&HTTPConfig{
		CertFile: certFile,
		KeyFile:  keyFile,
	})
	if err != nil {
		t.Fatalf("loadTLSConfig: %v", err)
	}
	if tlsConfig.MinVersion != tls.VersionTLS13 {
		t.Fatalf("expected MinVersion TLS 1.3 (%#x), got %#x",
			tls.VersionTLS13, tlsConfig.MinVersion)
	}

	// Trust the self-signed certificate so the client verifies the server.
	certPEM, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatalf("read certificate: %v", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(certPEM) {
		t.Fatal("failed to add certificate to pool")
	}

	// Handshake over an in-memory connection: a client limited to TLS 1.2
	// must be refused, and a TLS 1.3 client accepted.
	tests := []struct {
		name       string
		maxVersion uint16
		wantErr    bool
	}{
		{"TLS 1.2 client refused", tls.VersionTLS12, true},
		{"TLS 1.3 client accepted", tls.VersionTLS13, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clientConn, serverConn := net.Pipe()
			defer clientConn.Close()
			defer serverConn.Close()

			srv := tls.Server(serverConn, tlsConfig)
			done := make(chan struct{})
			go func() {
				defer close(done)
				_ = srv.Handshake()
				_ = serverConn.Close()
			}()

			client := tls.Client(clientConn, &tls.Config{
				RootCAs:    roots,
				ServerName: "localhost",
				MinVersion: tls.VersionTLS12,
				MaxVersion: tt.maxVersion,
			})
			err := client.Handshake()
			state := client.ConnectionState()
			// Close the pipe rather than the TLS connection: net.Pipe is
			// unbuffered, so a close_notify would block until timeout.
			_ = clientConn.Close()
			<-done

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected handshake to fail")
				}
				if !strings.Contains(err.Error(), "protocol version") {
					t.Fatalf("expected a protocol version error, got: %v", err)
				}
			}
			if !tt.wantErr {
				if err != nil {
					t.Fatalf("handshake failed: %v", err)
				}
				if v := state.Version; v != tls.VersionTLS13 {
					t.Fatalf("expected TLS 1.3, negotiated %#x", v)
				}
			}
		})
	}
}
