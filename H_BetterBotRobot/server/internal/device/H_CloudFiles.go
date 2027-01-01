package device

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

// localFiles is the stand-in's CA and credential, read before a switch changes anything.
type localFiles struct{ ca, cert, key []byte }

func (l localCloud) read() (localFiles, error) {
	ca, caErr := os.ReadFile(l.CA)
	cert, certErr := os.ReadFile(l.Cert)
	key, keyErr := os.ReadFile(l.Key)
	if err := errors.Join(caErr, certErr, keyErr); err != nil {
		return localFiles{}, fmt.Errorf("the local cloud's files: %w", err)
	}
	return localFiles{ca, cert, key}, nil
}

// cloudEndpoint reads the robot's own cloud address from cert_info. It goes into the hosts file, so only a plain
// host name is taken.
func cloudEndpoint(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("the robot's cloud address: %w", err)
	}
	var bound struct {
		Body struct {
			Broker struct {
				Address string `json:"address"`
			} `json:"mqtt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &bound); err != nil {
		return "", fmt.Errorf("the robot's cloud address: %w", err)
	}
	host := bound.Body.Broker.Address
	if host == "" || len(host) > 253 || strings.Trim(host, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-") != "" {
		return "", fmt.Errorf("the robot's cloud address %q is not a host name", host)
	}
	return host, nil
}

// wire points the robot at the stand-in, one step after the other, and stops at the first that fails.
func wire(endpoint string, l localFiles) error {
	for _, st := range []struct {
		name string
		do   func() error
	}{
		{"ca backup", func() error { return backupOnce(cloudFiles.CA, l.ca) }},
		{"ca", func() error { return writeAsRoot(cloudFiles.CA, l.ca) }},
		{"park", func() error { return park(l) }},
		{"stand-in credential", func() error { return writeStandIns(l) }},
		{"hosts", func() error { return setHostsLine(endpoint) }},
		{"resolv backup", func() error { return backupOnce(cloudFiles.Resolv, resolvedStub) }},
		{"resolv", func() error { return writeAsRoot(cloudFiles.Resolv, resolvedStub) }},
		{"flush", func() error { return runCmd("sudo", "resolvectl", "flush-caches") }},
	} {
		if err := st.do(); err != nil {
			return fmt.Errorf("%s: %w", st.name, err)
		}
		cloudStep(st.name)
	}
	return nil
}

// unwire puts back whatever wire changed, from any point it got to; every step runs.
func unwire(l localFiles) error {
	var errs []error
	for _, st := range []struct {
		name string
		do   func() error
	}{
		{"ca back", func() error { return restoreBackup(cloudFiles.CA) }},
		{"credential back", func() error { return unpark(l) }},
		{"hosts back", func() error { return setHostsLine("") }},
		{"resolv back", func() error { return restoreBackup(cloudFiles.Resolv) }},
		{"flush back", func() error { return runCmd("sudo", "resolvectl", "flush-caches") }},
	} {
		if err := st.do(); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", st.name, err))
		}
		cloudStep(st.name)
	}
	return errors.Join(errs...)
}

// backupOnce keeps the robot's own file before its first change. A backup is never replaced, and a file that is
// already ours is no original to keep.
func backupOnce(path string, ours []byte) error {
	if exists(path+backupSuffix) || !exists(path) || sameBytes(path, ours) {
		return nil
	}
	if data, err := os.ReadFile(path); err == nil && ourCert(data) != nil {
		return nil
	}
	return runCmd("sudo", "cp", "-a", path, path+backupSuffix)
}

// restoreBackup moves the robot's own file back over ours in one step (a symlink comes back as the symlink).
func restoreBackup(path string) error {
	if !exists(path + backupSuffix) {
		return nil
	}
	return runCmd("sudo", "mv", "-f", path+backupSuffix, path)
}

// park moves SwitchBot's credential aside. A file that is already parked, or is our stand-in, stays where it is.
func park(l localFiles) error {
	ours := standIns(l)
	for _, path := range []string{cloudFiles.Cert, cloudFiles.Key} {
		if exists(path) && !exists(path+parkedSuffix) && !ours[path] {
			if err := os.Rename(path, path+parkedSuffix); err != nil {
				return err
			}
		}
	}
	return nil
}

// writeStandIns writes the key before its certificate: cut off between the two, the key still belongs to the
// certificate beside it (the new one or the stand-in from before), so both read as ours.
func writeStandIns(l localFiles) error {
	if err := safefile.Write(cloudFiles.Key, l.key, 0o600); err != nil {
		return err
	}
	cloudStep("stand-in key")
	return safefile.Write(cloudFiles.Cert, l.cert, 0o644)
}

// unpark puts SwitchBot's credential back over the stand-in. A stand-in with no original under it is removed, and
// only when it is ours.
func unpark(l localFiles) error {
	ours := standIns(l)
	var errs []error
	for _, path := range []string{cloudFiles.Cert, cloudFiles.Key} {
		switch {
		case exists(path + parkedSuffix):
			errs = append(errs, os.Rename(path+parkedSuffix, path))
		case ours[path]:
			errs = append(errs, safefile.Remove(path))
		}
	}
	return errors.Join(errs...)
}

// The local cloud's certificate names. Our files are known by them, not only by their bytes: the local cloud makes
// a new CA and credential when its own files are lost, and the stand-in written before must still read as ours,
// never as SwitchBot's.
var standInNames = map[string]bool{"H Better Bot local cloud": true, "H Better Bot local device": true}

// ourCert returns the certificate when data is a single one made by the local cloud.
func ourCert(data []byte) *x509.Certificate {
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) > 0 {
		return nil
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil || !standInNames[cert.Subject.CommonName] {
		return nil
	}
	return cert
}

// standIns tells which credential files are our stand-in. It runs before anything moves, since a key is known by
// the certificate beside it: ours when it belongs to the stand-in certificate there or to the current one.
func standIns(l localFiles) map[string]bool {
	certData, certErr := os.ReadFile(cloudFiles.Cert)
	keyData, keyErr := os.ReadFile(cloudFiles.Key)
	var certs []*x509.Certificate
	for _, data := range [][]byte{l.cert, certData} {
		if c := ourCert(data); c != nil {
			certs = append(certs, c)
		}
	}
	keyIsOurs := false
	if block, _ := pem.Decode(keyData); keyErr == nil && block != nil && block.Type == "RSA PRIVATE KEY" {
		if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
			for _, c := range certs {
				keyIsOurs = keyIsOurs || key.PublicKey.Equal(c.PublicKey)
			}
		}
	}
	return map[string]bool{
		cloudFiles.Cert: certErr == nil && (sameBytes(cloudFiles.Cert, l.cert) || ourCert(certData) != nil),
		cloudFiles.Key:  keyErr == nil && (sameBytes(cloudFiles.Key, l.key) || keyIsOurs),
	}
}

// setHostsLine sets the marked line that points the cloud address at this robot; an empty endpoint removes it. No
// other line is touched.
func setHostsLine(endpoint string) error {
	data, err := os.ReadFile(cloudFiles.Hosts)
	if err != nil {
		return err
	}
	var out strings.Builder
	for _, ln := range strings.SplitAfter(string(data), "\n") {
		if !strings.Contains(ln, hostsMarker) {
			out.WriteString(ln)
		}
	}
	if endpoint != "" {
		if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
			out.WriteString("\n")
		}
		out.WriteString("127.0.0.1 " + endpoint + " " + hostsMarker + "\n")
	}
	if out.String() == string(data) {
		return nil
	}
	return writeAsRoot(cloudFiles.Hosts, []byte(out.String()))
}

func sameBytes(path string, want []byte) bool {
	got, err := os.ReadFile(path)
	return err == nil && len(want) > 0 && bytes.Equal(got, want)
}
