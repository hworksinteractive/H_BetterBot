package localcloud

import (
	"cmp"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

// The CA in these files is the one in the robot's trust store while the cloud is off: a new name here would mean a new
// CA, and the robot wouldn't trust it.
const (
	caCertFile     = "ca.pem"
	caKeyFile      = "ca.key"
	clientCertFile = "client.pem"
	clientKeyFile  = "client.key"
)

// certs is the local CA, the stand-in credential the robot shows us, and a server certificate for each host name
// the robot asks for (its cloud address carries a per-robot prefix, so it is taken from the handshake).
type certs struct {
	dir   string
	ca    *x509.Certificate
	caKey *rsa.PrivateKey

	mu      sync.Mutex
	hostKey *rsa.PrivateKey // one key for every host name: making an RSA key takes seconds on the robot
	byHost  map[string]*tls.Certificate
}

func loadCerts(dir string) (*certs, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	c := &certs{dir: dir, byHost: map[string]*tls.Certificate{}}
	fresh := !c.loadCA()
	if fresh {
		if err := c.makeCA(); err != nil {
			return nil, fmt.Errorf("local cloud CA: %w", err)
		}
	}
	if err := c.ensureClient(fresh); err != nil {
		return nil, fmt.Errorf("local cloud credential: %w", err)
	}
	return c, nil
}

func (c *certs) path(name string) string { return filepath.Join(c.dir, name) }

// loadCA takes the CA on disk while it is still valid.
func (c *certs) loadCA() bool {
	pair, err := tls.LoadX509KeyPair(c.path(caCertFile), c.path(caKeyFile))
	if err != nil {
		return false
	}
	cert, err := x509.ParseCertificate(pair.Certificate[0])
	key, isRSA := pair.PrivateKey.(*rsa.PrivateKey)
	if err != nil || !isRSA || !cert.IsCA || time.Now().After(cert.NotAfter) {
		return false
	}
	c.ca, c.caKey = cert, key
	return true
}

func (c *certs) makeCA() error {
	key, err := newKey()
	if err != nil {
		return err
	}
	tmpl := certTemplate("H Better Bot local cloud", 20, x509.KeyUsageCertSign|x509.KeyUsageDigitalSignature)
	tmpl.IsCA, tmpl.BasicConstraintsValid = true, true
	der, err := sign(tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	if err := writePEM(c.path(caKeyFile), "RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key), 0o600); err != nil {
		return err
	}
	if err := writePEM(c.path(caCertFile), "CERTIFICATE", der, 0o644); err != nil {
		return err
	}
	c.caKey = key
	c.ca, err = x509.ParseCertificate(der)
	return err
}

// ensureClient writes the credential the robot shows us in place of SwitchBot's, and a new one with a new CA.
func (c *certs) ensureClient(always bool) error {
	_, certErr := os.Stat(c.path(clientCertFile))
	_, keyErr := os.Stat(c.path(clientKeyFile))
	if !always && certErr == nil && keyErr == nil {
		return nil
	}
	key, err := newKey()
	if err != nil {
		return err
	}
	tmpl := certTemplate("H Better Bot local device", 20, x509.KeyUsageDigitalSignature|x509.KeyUsageKeyEncipherment, x509.ExtKeyUsageClientAuth)
	der, err := sign(tmpl, c.ca, &key.PublicKey, c.caKey)
	if err != nil {
		return err
	}
	if err := writePEM(c.path(clientKeyFile), "RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key), 0o600); err != nil {
		return err
	}
	return writePEM(c.path(clientCertFile), "CERTIFICATE", der, 0o644)
}

// forHost gives the certificate for the host name the robot asked for, with the CA behind it.
func (c *certs) forHost(host string) (*tls.Certificate, error) {
	host = cmp.Or(host, "localhost") // a client that sent no name
	c.mu.Lock()
	defer c.mu.Unlock()
	if cert, ok := c.byHost[host]; ok {
		return cert, nil
	}
	if c.hostKey == nil {
		key, err := newKey()
		if err != nil {
			return nil, err
		}
		c.hostKey = key
	}
	tmpl := certTemplate(host, 10, x509.KeyUsageDigitalSignature|x509.KeyUsageKeyEncipherment, x509.ExtKeyUsageServerAuth)
	tmpl.DNSNames = []string{host}
	tmpl.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1)}
	der, err := sign(tmpl, c.ca, &c.hostKey.PublicKey, c.caKey)
	if err != nil {
		return nil, err
	}
	cert := &tls.Certificate{Certificate: [][]byte{der, c.ca.Raw}, PrivateKey: c.hostKey}
	c.byHost[host] = cert
	return cert, nil
}

func newKey() (*rsa.PrivateKey, error) { return rsa.GenerateKey(rand.Reader, 2048) }

// certTemplate is a certificate named name, valid for years, before sign fills in the rest.
func certTemplate(name string, years int, usage x509.KeyUsage, ext ...x509.ExtKeyUsage) *x509.Certificate {
	return &x509.Certificate{
		Subject:     pkix.Name{CommonName: name},
		NotAfter:    time.Now().AddDate(years, 0, 0),
		KeyUsage:    usage,
		ExtKeyUsage: ext,
	}
}

// sign fills in a random serial and a start an hour back (the robot's clock may lag), then signs tmpl with parent.
func sign(tmpl, parent *x509.Certificate, pub *rsa.PublicKey, by *rsa.PrivateKey) ([]byte, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, err
	}
	tmpl.SerialNumber = serial
	tmpl.NotBefore = time.Now().Add(-time.Hour)
	return x509.CreateCertificate(rand.Reader, tmpl, parent, pub, by)
}

func writePEM(path, kind string, der []byte, perm os.FileMode) error {
	return safefile.Write(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), perm)
}
