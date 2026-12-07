package agenthost

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	startCertLife = 30 * 24 * time.Hour
	httpOne       = "http/1.1"
)

var errStartPin = errors.New("agent-host didn't show the key this container's start secret gives")

type startIdentity struct {
	keyHash []byte
	tls     *tls.Config
}

func startIdentityOf(secret string) (*startIdentity, error) {
	key, err := session.StartHostKey(secret)
	if err != nil {
		return nil, err
	}
	seed, err := session.StartTLSSeed(secret)
	if err != nil {
		return nil, err
	}
	private := ed25519.NewKeyFromSeed(seed)
	clear(seed)
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "software-factory agent-host"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(startCertLife),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, private.Public(), private)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(key))
	return &startIdentity{
		keyHash: sum[:],
		tls: &tls.Config{
			MinVersion:   tls.VersionTLS13,
			NextProtos:   []string{httpOne},
			Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: private}},
		},
	}, nil
}

func pinnedTLS(secret string) (*tls.Config, string, error) {
	key, err := session.StartHostKey(secret)
	if err != nil {
		return nil, "", err
	}
	seed, err := session.StartTLSSeed(secret)
	if err != nil {
		return nil, "", err
	}
	private := ed25519.NewKeyFromSeed(seed)
	clear(seed)
	want, ok := private.Public().(ed25519.PublicKey)
	clear(private)
	if !ok {
		return nil, "", errStartPin
	}
	want = bytes.Clone(want)
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		NextProtos:         []string{httpOne},
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) != 1 {
				return errStartPin
			}
			got, ok := cs.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
			if !ok || !bytes.Equal(got, want) {
				return errStartPin
			}
			return nil
		},
	}, key, nil
}
