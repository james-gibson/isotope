package isotope

import (
	"crypto"
	"crypto/ed25519"
	"crypto/mldsa"
	"encoding/base64"
	"fmt"
	"strings"
)

// Algorithm names for the key that signs a proof. The zero value is Ed25519 so
// evidence minted before post-quantum support keeps verifying unchanged.
//
// Ed25519 is a classical signature: a cryptographically relevant quantum
// computer running Shor's algorithm can recover the private key from the public
// key. ML-DSA (FIPS 204, formerly Dilithium) is the NIST post-quantum signature
// standard and is not broken by Shor. Both are offered here; neither replaces
// the other automatically. An operator that needs quantum safety pins ML-DSA
// roots (and only ML-DSA roots) and treats Ed25519 roots as legacy.
const (
	// AlgorithmEd25519 is the classical signature algorithm used since v0.1.
	AlgorithmEd25519 = "ed25519"
	// AlgorithmMLDSA65 is ML-DSA-65 (FIPS 204), the recommended post-quantum
	// signature parameter set for this protocol. It produces 3309-byte
	// signatures and 1952-byte public keys.
	AlgorithmMLDSA65 = "ml-dsa-65"
)

// Bool-free helper: EffectiveAlgorithm reports the algorithm, treating the empty
// string as Ed25519 (the pre-quantum default).
func effectiveAlgorithm(alg string) string {
	if alg == "" {
		return AlgorithmEd25519
	}
	return alg
}

// SupportedAlgorithm reports whether alg names a signature algorithm this
// package can verify.
func SupportedAlgorithm(alg string) bool {
	switch effectiveAlgorithm(alg) {
	case AlgorithmEd25519, AlgorithmMLDSA65:
		return true
	default:
		return false
	}
}

// RootKey is a pinned trust root: one public key and the algorithm needed to
// verify with it. Exactly one of the key fields is set.
//
// It exists because a trust set now holds more than one kind of key. A verifier
// must not guess an algorithm from bytes alone: the algorithm travels with the
// pin, and a certificate signed with a different algorithm is refused rather
// than misread.
type RootKey struct {
	Algorithm string
	Ed25519   ed25519.PublicKey
	MLDSA65   *mldsa.PublicKey
}

// AlgorithmName reports the key's algorithm, defaulting to Ed25519.
func (k RootKey) AlgorithmName() string { return effectiveAlgorithm(k.Algorithm) }

// Bytes returns the encoded public key in the form a configuration pins
// (base64 of the FIPS 204 encoding for ML-DSA, the raw 32 bytes for Ed25519).
func (k RootKey) Bytes() ([]byte, error) {
	switch k.AlgorithmName() {
	case AlgorithmEd25519:
		if len(k.Ed25519) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("ed25519 root has length %d, want %d", len(k.Ed25519), ed25519.PublicKeySize)
		}
		return append([]byte(nil), k.Ed25519...), nil
	case AlgorithmMLDSA65:
		if k.MLDSA65 == nil {
			return nil, fmt.Errorf("ml-dsa-65 root has no key")
		}
		return k.MLDSA65.Bytes(), nil
	default:
		return nil, fmt.Errorf("unsupported root algorithm %q", k.Algorithm)
	}
}

// Verify checks sig over message with the root key.
func (k RootKey) Verify(message, sig []byte) error {
	switch k.AlgorithmName() {
	case AlgorithmEd25519:
		if len(k.Ed25519) != ed25519.PublicKeySize {
			return fmt.Errorf("ed25519 root has length %d, want %d", len(k.Ed25519), ed25519.PublicKeySize)
		}
		if !ed25519.Verify(k.Ed25519, message, sig) {
			return fmt.Errorf("signature is not by the ed25519 root")
		}
		return nil
	case AlgorithmMLDSA65:
		if k.MLDSA65 == nil {
			return fmt.Errorf("ml-dsa-65 root has no key")
		}
		if err := mldsa.Verify(k.MLDSA65, message, sig, nil); err != nil {
			return fmt.Errorf("signature is not by the ml-dsa-65 root: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("unsupported root algorithm %q", k.Algorithm)
	}
}

// ParseRootKey decodes one configured public key. The algorithm is inferred from
// the decoded length: 32 bytes is Ed25519, 1952 bytes is ML-DSA-65. There is no
// ambiguity between the two supported sets.
func ParseRootKey(encoded string) (RootKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return RootKey{}, fmt.Errorf("public key is not base64: %w", err)
	}
	switch len(raw) {
	case ed25519.PublicKeySize:
		return RootKey{Algorithm: AlgorithmEd25519, Ed25519: ed25519.PublicKey(raw)}, nil
	case mldsa.MLDSA65().PublicKeySize():
		pub, err := mldsa.NewPublicKey(mldsa.MLDSA65(), raw)
		if err != nil {
			return RootKey{}, fmt.Errorf("public key is not a usable ML-DSA-65 key: %w", err)
		}
		return RootKey{Algorithm: AlgorithmMLDSA65, MLDSA65: pub}, nil
	default:
		return RootKey{}, fmt.Errorf("public key is %d bytes, want %d (ed25519) or %d (ml-dsa-65)",
			len(raw), ed25519.PublicKeySize, mldsa.MLDSA65().PublicKeySize())
	}
}

// ParseRootKeys turns a name→base64 configuration into algorithm-tagged roots.
// This is the quantum-aware form of ParseRoots; it accepts both Ed25519 and
// ML-DSA-65 keys.
func ParseRootKeys(configured map[string]string) (map[string]RootKey, error) {
	roots := make(map[string]RootKey, len(configured))
	for name, encoded := range configured {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, fmt.Errorf("root with an empty name")
		}
		key, err := ParseRootKey(encoded)
		if err != nil {
			return nil, fmt.Errorf("root %q: %w", name, err)
		}
		roots[name] = key
	}
	return roots, nil
}

// EncodePublicKey returns the base64 encoding a configuration pins for pub, and
// the algorithm it belongs to. It is the inverse of ParseRootKey.
func EncodePublicKey(pub crypto.PublicKey) (encoded, algorithm string, err error) {
	switch key := pub.(type) {
	case ed25519.PublicKey:
		if len(key) != ed25519.PublicKeySize {
			return "", "", fmt.Errorf("ed25519 public key has length %d, want %d", len(key), ed25519.PublicKeySize)
		}
		return base64.StdEncoding.EncodeToString(key), AlgorithmEd25519, nil
	case *mldsa.PublicKey:
		if key == nil {
			return "", "", fmt.Errorf("ml-dsa-65 public key is nil")
		}
		return base64.StdEncoding.EncodeToString(key.Bytes()), AlgorithmMLDSA65, nil
	default:
		return "", "", fmt.Errorf("unsupported public key type %T", pub)
	}
}

// signerAlgorithm reports the algorithm of a crypto.Signer's public key. It lets
// certificate and bundle signing stay generic over the custody device.
func signerAlgorithm(signer crypto.Signer) (string, error) {
	if signer == nil {
		return "", fmt.Errorf("no signer")
	}
	switch signer.Public().(type) {
	case ed25519.PublicKey:
		return AlgorithmEd25519, nil
	case *mldsa.PublicKey:
		return AlgorithmMLDSA65, nil
	default:
		return "", fmt.Errorf("unsupported signer public key type %T", signer.Public())
	}
}

// mldsaSignatureSize is the signature size for the one ML-DSA parameter set this
// package accepts. Deriving it from the parameter set keeps certificate and
// bundle checks consistent if the set ever changes.
var mldsaSignatureSize = mldsa.MLDSA65().SignatureSize()
