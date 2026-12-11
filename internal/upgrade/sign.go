package upgrade

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
)

// Signer produces and identifies ECDSA P-256 signatures over a manifest body.
//
// Signature layout (chosen for the Win32/CNG BCrypt client): SHA-256 of the
// raw UTF-8 body bytes, then ECDSA P-256 over the digest, serialized as
// r || s where each scalar is left-padded to 32 bytes with FillBytes, then
// hex-encoded. BCryptVerifySignature treats ECDSA P-256 signatures as r||s of
// the curve's field size, so no DER/ASN.1 round-trip is needed client-side.
type Signer struct {
	key   *ecdsa.PrivateKey
	keyID string
}

// NewSigner loads a PEM-encoded P-256 private key (PKCS#8 "PRIVATE KEY" or
// SEC1 "EC PRIVATE KEY") and associates it with keyID.
func NewSigner(pemBytes []byte, keyID string) (*Signer, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("sign: no PEM block found")
	}
	var key *ecdsa.PrivateKey
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		ec, ok := k.(*ecdsa.PrivateKey)
		if !ok {
			return nil, errors.New("sign: key is not an EC private key")
		}
		key = ec
	} else if k, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
		key = k
	} else {
		return nil, errors.New("sign: unsupported key format (want PKCS#8 or SEC1 EC)")
	}
	if key.Curve != elliptic.P256() {
		return nil, errors.New("sign: key must be a P-256 curve")
	}
	return &Signer{key: key, keyID: keyID}, nil
}

// GenerateKey returns a fresh P-256 keypair (used by the /tools generator only,
// never in the serving path).
func GenerateKey() (*ecdsa.PrivateKey, error) {
	return ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
}

// KeyID returns the identifier advertised in the X-Upgrade-Key-Id header so
// clients can select the matching pinned public key.
func (s *Signer) KeyID() string { return s.keyID }

// SignHex signs data and returns the 128-char hex r||s signature.
func (s *Signer) SignHex(data []byte) (string, error) {
	digest := sha256.Sum256(data)
	r, ss, err := ecdsa.Sign(rand.Reader, s.key, digest[:])
	if err != nil {
		return "", err
	}
	rb := r.FillBytes(make([]byte, 32))
	sb := ss.FillBytes(make([]byte, 32))
	return hex.EncodeToString(append(rb, sb...)), nil
}

// PublicHex returns the hex X and Y coordinates of the public key, for
// embedding in the DuilibCommon client as the pinned key.
func (s *Signer) PublicHex() (xHex, yHex string) {
	return PublicHex(&s.key.PublicKey)
}

func PublicHex(pub *ecdsa.PublicKey) (xHex, yHex string) {
	x := pub.X.FillBytes(make([]byte, 32))
	y := pub.Y.FillBytes(make([]byte, 32))
	return hex.EncodeToString(x), hex.EncodeToString(y)
}
