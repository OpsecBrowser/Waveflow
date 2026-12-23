package main

// Encrypted phone sync. The PC app window talks to the server over loopback
// only. Phones connect over HTTPS on a separate port, using a certificate
// that this program makes for itself. The phone pins that certificate, and it
// proves it has the right one with the pairing code shown on the PC.

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base32"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	pairKey string // 12 characters, shown on the PC as XXXX-XXXX-XXXX
	certFP  []byte // sha256 of the certificate
	tlsCert tls.Certificate
	keyMu   sync.RWMutex
)

func secretPath(name string) string { return filepath.Join(filepath.Dir(exePath), name) }

// setupSecurity loads or creates the pairing code and the HTTPS certificate.
// adoptKeys copies the pairing code and key from an older install next to this
// one (for example ..\WaveFlow v7), so the phone stays paired after an update.
func adoptKeys() {
	if _, err := os.Stat(secretPath("planner-pairing.txt")); err == nil {
		return
	}
	dir := filepath.Dir(exePath)
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(dir), "*", "planner-pairing.txt"))
	best, bestT := "", time.Time{}
	for _, m := range matches {
		d := filepath.Dir(m)
		if d == dir {
			continue
		}
		if _, err := os.Stat(filepath.Join(d, "planner-cert.pem")); err != nil {
			continue
		}
		if fi, err := os.Stat(m); err == nil && fi.ModTime().After(bestT) {
			best, bestT = d, fi.ModTime()
		}
	}
	if best == "" {
		return
	}
	for _, f := range []string{"planner-cert.pem", "planner-key.pem", "planner-pairing.txt"} {
		if b, err := os.ReadFile(filepath.Join(best, f)); err == nil {
			os.WriteFile(secretPath(f), b, 0600)
		}
	}
}

func setupSecurity() error {
	adoptKeys()
	kp := secretPath("planner-pairing.txt")
	if b, err := os.ReadFile(kp); err == nil && len(strings.TrimSpace(string(b))) == 12 {
		pairKey = strings.TrimSpace(string(b))
	} else {
		if err := resetPairing(); err != nil {
			return err
		}
	}
	cp, kf := secretPath("planner-cert.pem"), secretPath("planner-key.pem")
	c, err := tls.LoadX509KeyPair(cp, kf)
	if err != nil {
		if c, err = makeCert(cp, kf); err != nil {
			return err
		}
	}
	tlsCert = c
	sum := sha256.Sum256(c.Certificate[0])
	certFP = sum[:]
	return nil
}

func makeCert(cp, kf string) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	sn, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	tpl := &x509.Certificate{
		SerialNumber:          sn,
		Subject:               pkix.Name{CommonName: "WaveFlow"},
		NotBefore:             time.Now().Add(-24 * time.Hour),
		NotAfter:              time.Now().AddDate(20, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost", "upload-planner"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})
	if err := os.WriteFile(cp, certPEM, 0644); err != nil {
		return tls.Certificate{}, err
	}
	if err := os.WriteFile(kf, keyPEM, 0600); err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(certPEM, keyPEM)
}

// pairProof lets a phone check, before it sends the pairing code, that the
// certificate it sees belongs to the PC that shows that code.
// resetPairing makes a new pairing code. Every phone that used the old one is
// logged out and has to pair again.
func resetPairing() error {
	buf := make([]byte, 10)
	if _, err := rand.Read(buf); err != nil {
		return err
	}
	k := strings.ReplaceAll(base32.StdEncoding.EncodeToString(buf)[:12], "O", "8")
	k = strings.ReplaceAll(k, "I", "9")
	if err := os.WriteFile(secretPath("planner-pairing.txt"), []byte(k), 0600); err != nil {
		return err
	}
	keyMu.Lock()
	pairKey = k
	keyMu.Unlock()
	return nil
}

func curKey() string { keyMu.RLock(); defer keyMu.RUnlock(); return pairKey }

func pairProof() string {
	m := hmac.New(sha256.New, []byte(curKey()))
	m.Write(certFP)
	return hex.EncodeToString(m.Sum(nil))
}

func pairCode() string { k := curKey(); return k[:4] + "-" + k[4:8] + "-" + k[8:] }

// authed: loopback is the PC itself; anything else must carry the pairing code.
func authed(r *http.Request) bool {
	if isLocal(r) && r.TLS == nil {
		return true
	}
	k := r.Header.Get("X-Planner-Key")
	if k == "" {
		if c, err := r.Cookie("pk"); err == nil {
			k = c.Value
		}
	}
	k = strings.ToUpper(strings.ReplaceAll(k, "-", ""))
	pk := curKey()
	return len(k) == len(pk) && subtle.ConstantTimeCompare([]byte(k), []byte(pk)) == 1
}

func requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.TLS != nil {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		if r.URL.Path == "/api/pair" || r.URL.Path == "/api/version" {
			next.ServeHTTP(w, r)
			return
		}
		if !authed(r) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte("This phone isn't paired yet. Open the WaveFlow app and enter the pairing code shown on your PC."))
			return
		}
		if r.TLS != nil {
			phoneSeen.Store(time.Now().UnixMilli())
		}
		next.ServeHTTP(w, r)
	})
}

var phoneSeen atomic.Int64

// tailscaleIPs finds the PC's Tailscale addresses (100.64.0.0/10).
func tailscaleIPs() []string {
	_, cgnat, _ := net.ParseCIDR("100.64.0.0/10")
	var ips []string
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && cgnat.Contains(n.IP) {
				ips = append(ips, n.IP.String())
			}
		}
	}
	return ips
}
