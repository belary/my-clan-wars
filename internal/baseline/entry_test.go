package baseline

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Trust one ephemeral loopback certificate in this client only.
func entryCertificate(t *testing.T, dir string) *x509.CertPool {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	must(t, err)
	secret, err := x509.MarshalECPrivateKey(key)
	must(t, err)
	public := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	must(t, os.WriteFile(filepath.Join(dir, "tls", "entry.crt"), public, 0600))
	must(t, os.WriteFile(filepath.Join(dir, "tls", "entry.key"), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: secret}), 0600))
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(public) {
		t.Fatal("invalid test certificate")
	}
	return roots
}

func checkEntry(t *testing.T, dir string, backend api, path string) {
	t.Helper()
	exe := os.Getenv("SLG_TEST_NGINX")
	if exe == "" {
		t.Skip("set SLG_TEST_NGINX for TLS ingress test")
	}
	work := t.TempDir()
	for _, name := range []string{"logs", "temp", "tls"} {
		must(t, os.Mkdir(filepath.Join(work, name), 0700))
	}
	addr := freeAddress(t)
	config := readReleaseFile(t, dir, "nginx.conf")
	config = strings.Replace(config, "127.0.0.1:18081", strings.TrimPrefix(backend.url, "http://"), 1)
	config = strings.Replace(config, "127.0.0.1:18443", addr, 1)
	must(t, os.WriteFile(filepath.Join(work, "nginx.conf"), []byte(config), 0600))
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs: entryCertificate(t, work), MinVersion: tls.VersionTLS12,
	}}}
	t.Cleanup(client.CloseIdleConnections)
	cmd := exec.CommandContext(t.Context(), exe, "-p", filepath.ToSlash(work)+"/", "-c", "nginx.conf", "-g", "daemon off; master_process off;")
	cmd.Dir = work
	cmd.Stderr = os.Stderr
	startChild(t, cmd)
	entry := api{"https://" + addr, backend.token, client}
	for deadline := time.Now().Add(6 * time.Second); ; {
		res, err := client.Get(entry.url + path)
		if err == nil {
			res.Body.Close()
			if res.TLS == nil || res.StatusCode != 401 {
				t.Fatal("unprotected API", res.StatusCode)
			}
			t.Logf("verified %s and unauthenticated 401", tls.VersionName(res.TLS.Version))
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	entry.check(t, path, "", 200, nil)
	// A rejected candidate must never replace or reload the live file.
	candidate := filepath.Join(work, "candidate.conf")
	validate := func(content string) error {
		must(t, os.WriteFile(candidate, []byte(content), 0600))
		check := exec.CommandContext(t.Context(), exe, "-p", filepath.ToSlash(work)+"/", "-c", "candidate.conf", "-t")
		check.Dir = work
		return check.Run()
	}
	must(t, validate(config))
	if err := validate(config + "\ninvalid_d6_directive;\n"); err == nil {
		t.Fatal("invalid config accepted")
	}
	if readReleaseFile(t, work, "nginx.conf") != config {
		t.Fatal("live config changed")
	}
	entry.check(t, path, "", 200, nil)
	entry.as("forged").check(t, path, "", 401, nil)
	for _, internal := range []string{"/healthCheck", "/play/"} {
		res, err := client.Get(entry.url + internal)
		must(t, err)
		res.Body.Close()
		if res.StatusCode != 404 {
			t.Fatal(internal, res.StatusCode)
		}
	}
}
