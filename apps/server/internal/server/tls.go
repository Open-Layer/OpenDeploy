package server

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/config"
)

const (
	tlsDirName   = "tls"
	certFileName = "cert.pem"
	keyFileName  = "key.pem"
	// certLifetime is how long a certificate of the panel is valid.
	certLifetime = 825 * 24 * time.Hour
	// renewBefore is how long before its end the panel replaces it.
	renewBefore = 30 * 24 * time.Hour
)

// certificatePaths returns the files of the certificate that the server
// uses, or two empty strings when it serves plain HTTP.
func certificatePaths(cfg config.Config) (cert, key string) {
	switch cfg.TLS {
	case config.TLSCustom:
		return cfg.TLSCert, cfg.TLSKey
	case config.TLSAuto:
		dir := filepath.Join(cfg.DataDir, tlsDirName)
		return filepath.Join(dir, certFileName), filepath.Join(dir, keyFileName)
	}
	return "", ""
}

// Files are the ones of the certificate, by their name in a copy of the panel.
func Files(cfg config.Config) map[string]string {
	cert, key := certificatePaths(cfg)
	if cert == "" {
		return nil
	}
	return map[string]string{tlsDirName + "/" + certFileName: cert, tlsDirName + "/" + keyFileName: key}
}

// loadCertificate returns the certificate of the server. With the automatic
// mode it creates one when there is none, when it is about to end or when it
// does not cover the configured names.
func loadCertificate(cfg config.Config, now time.Time) (cert tls.Certificate, created bool, err error) {
	certPath, keyPath := certificatePaths(cfg)
	if cfg.TLS == config.TLSCustom {
		cert, err = tls.LoadX509KeyPair(certPath, keyPath)
		if err != nil {
			return cert, false, fmt.Errorf("load the certificate: %w", err)
		}
		return cert, false, nil
	}

	names, addresses := subjects(cfg.TLSHosts)
	if cert, err = tls.LoadX509KeyPair(certPath, keyPath); err == nil {
		if leaf, err := leafOf(cert); err == nil && usable(leaf, names, addresses, now) {
			return cert, false, nil
		}
	}
	if err := createCertificate(certPath, keyPath, names, addresses, now); err != nil {
		return cert, false, fmt.Errorf("create the certificate: %w", err)
	}
	cert, err = tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return cert, false, fmt.Errorf("load the new certificate: %w", err)
	}
	return cert, true, nil
}

// Shown returns the certificate that the panel shows, and one of the names that
// it has, or nothing when the panel speaks HTTP. With it, the proxy of the panel
// knows who it speaks with.
func Shown(cfg config.Config) (der []byte, name string, err error) {
	if cfg.TLS == config.TLSOff {
		return nil, "", nil
	}
	cert, _, err := loadCertificate(cfg, time.Now())
	if err != nil {
		return nil, "", fmt.Errorf("server: %w", err)
	}
	leaf, err := leafOf(cert)
	if err != nil {
		return nil, "", fmt.Errorf("server: %w", err)
	}
	switch {
	case len(leaf.DNSNames) > 0:
		name = strings.Replace(leaf.DNSNames[0], "*.", "panel.", 1)
	case len(leaf.IPAddresses) > 0:
		name = leaf.IPAddresses[0].String()
	default:
		return nil, "", errors.New("server: the certificate of the panel has no names")
	}
	return leaf.Raw, name, nil
}

func leafOf(cert tls.Certificate) (*x509.Certificate, error) {
	if cert.Leaf != nil {
		return cert.Leaf, nil
	}
	if len(cert.Certificate) == 0 {
		return nil, errors.New("the certificate is empty")
	}
	return x509.ParseCertificate(cert.Certificate[0])
}

// subjects returns the names and the addresses of a certificate of the
// panel: the local ones and the configured ones.
//
// The name of the host is not one of them. In a container it is a random
// identifier that changes with every upgrade, and a certificate that changes
// makes browsers ask their users to trust the panel again.
func subjects(hosts []string) (names []string, addresses []net.IP) {
	names = []string{"localhost"}
	addresses = []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}
	for _, host := range hosts {
		if ip := net.ParseIP(host); ip != nil {
			if !slices.ContainsFunc(addresses, ip.Equal) {
				addresses = append(addresses, ip)
			}
			continue
		}
		if !slices.Contains(names, host) {
			names = append(names, host)
		}
	}
	return names, addresses
}

func usable(leaf *x509.Certificate, names []string, addresses []net.IP, now time.Time) bool {
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter.Add(-renewBefore)) {
		return false
	}
	for _, name := range names {
		if !slices.Contains(leaf.DNSNames, name) {
			return false
		}
	}
	for _, address := range addresses {
		if !slices.ContainsFunc(leaf.IPAddresses, address.Equal) {
			return false
		}
	}
	return true
}

func createCertificate(certPath, keyPath string, names []string, addresses []net.IP, now time.Time) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return err
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "OpenDeploy", Organization: []string{"OpenDeploy self-signed"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(certLifetime),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              names,
		IPAddresses:           addresses,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(certPath), 0o700); err != nil {
		return err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	if err := writeFile(keyPath, keyPEM, 0o600); err != nil {
		return err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return writeFile(certPath, certPEM, 0o644)
}

// writeFile replaces a file in one step, so a reader never finds half of it.
func writeFile(path string, content []byte, mode os.FileMode) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temporary.Name()) }()
	if err := temporary.Chmod(mode); err != nil {
		_ = temporary.Close()
		return err
	}
	if _, err := temporary.Write(content); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}

// pinned returns a TLS configuration that only accepts the certificate of a
// file, whatever name the connection uses. The health check uses it to talk
// to the panel of the same container.
func pinned(certPath string) (*tls.Config, error) {
	content, err := os.ReadFile(certPath)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(content)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, fmt.Errorf("%s has no certificate", certPath)
	}
	expected := block.Bytes
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		// The usual verification checks the name and the authority. Here the
		// only valid certificate is the one of the file, so the check below
		// replaces it and is stricter.
		InsecureSkipVerify: true, //nolint:gosec // replaced by VerifyConnection
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 || !bytes.Equal(state.PeerCertificates[0].Raw, expected) {
				return errors.New("the server did not present the certificate of the panel")
			}
			return nil
		},
	}, nil
}
