package isotope

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// SeedBundleDomain separates a seed-bundle signature from every other use of a
// root key. A signature is not a message: without a domain, bytes signed here
// could be replayed as a certificate or a receipt.
const SeedBundleDomain = "isotope-seed-bundle-v1"

// BundleSignature is a detached signature over the exact bytes that travel.
//
// A seed is a declaration of what a workspace pins — roots, certificates, and
// the material a cluster needs to come up. It has to work online and offline,
// and on a host that cannot decrypt it: so the signature covers the bytes as
// distributed (which may be a SOPS/age ciphertext), not the plaintext inside.
// Anyone holding the root's public key can then prove the bundle is the one the
// root signed, without the network and without the age identity.
type BundleSignature struct {
	// Issuer is the root that signed, by the name its verifiers pin.
	Issuer string `json:"issuer"`
	// CreatedAt is when the signature was made, in Unix seconds. It is evidence
	// of when, not of freshness: expiry belongs to the certificates inside.
	CreatedAt int64 `json:"created_at"`
	// Digest is "sha256:<hex>" of the signed bytes. It is signed too, so a
	// mismatched body is named as such rather than as a bad signature.
	Digest string `json:"digest"`
	// Algorithm is how the root signed: "ed25519" (or empty, the pre-quantum
	// default) or "ml-dsa-65". It travels with the signature so a verifier
	// never guesses.
	Algorithm string `json:"algorithm,omitempty"`
	// Signature is base64(std) of the signature over the bundle message.
	Signature string `json:"signature"`
}

// EffectiveAlgorithm reports the signature algorithm, treating the empty string
// as Ed25519.
func (s BundleSignature) EffectiveAlgorithm() string { return effectiveAlgorithm(s.Algorithm) }

// SignSeedBundle signs body with the root key.
//
// signer is a crypto.Signer rather than an ed25519.PrivateKey because the root
// key should not have to exist on the host: a PKCS#11 slot, a YubiKey PIV
// Ed25519 key or a TPM can sign the same bytes, and a verifier cannot tell the
// difference.
func SignSeedBundle(signer crypto.Signer, issuer string, body []byte, now time.Time) (BundleSignature, error) {
	issuer = strings.TrimSpace(issuer)
	if issuer == "" {
		return BundleSignature{}, errors.New("seed bundle needs an issuer")
	}
	if signer == nil {
		return BundleSignature{}, errors.New("seed bundle needs a signer")
	}
	if len(body) == 0 {
		return BundleSignature{}, errors.New("seed bundle is empty")
	}
	alg, err := signerAlgorithm(signer)
	if err != nil {
		return BundleSignature{}, err
	}
	created := now.Unix()
	sig, err := signer.Sign(rand.Reader, bundleMessageFor(alg, issuer, created, body), crypto.Hash(0))
	if err != nil {
		return BundleSignature{}, fmt.Errorf("sign seed bundle: %w", err)
	}
	want := ed25519.SignatureSize
	if alg == AlgorithmMLDSA65 {
		want = mldsaSignatureSize
	}
	if len(sig) != want {
		return BundleSignature{}, fmt.Errorf("signer returned a %d-byte signature, want %d for %s", len(sig), want, alg)
	}
	out := BundleSignature{
		Issuer:    issuer,
		CreatedAt: created,
		Digest:    bundleDigest(body),
		Signature: base64.StdEncoding.EncodeToString(sig),
	}
	if alg != AlgorithmEd25519 {
		out.Algorithm = alg
	}
	return out, nil
}

// Verify checks the signature over body against a pinned Ed25519 root key. It is
// the pre-quantum form; use VerifyWith for ML-DSA-65 or an algorithm-tagged root.
func (s BundleSignature) Verify(pub ed25519.PublicKey, body []byte) error {
	if s.EffectiveAlgorithm() != AlgorithmEd25519 {
		return fmt.Errorf("%w: signature is %s; use VerifyWith with a %s root", ErrAttestation, s.EffectiveAlgorithm(), s.EffectiveAlgorithm())
	}
	return s.VerifyWith(RootKey{Algorithm: AlgorithmEd25519, Ed25519: pub}, body)
}

// VerifyWith checks the signature over body against a pinned root, Ed25519 or
// ML-DSA-65. It needs no network, no registry and no decryption: the bytes are
// what they are.
func (s BundleSignature) VerifyWith(root RootKey, body []byte) error {
	if s.Issuer == "" {
		return fmt.Errorf("%w: seed bundle names no issuer", ErrAttestation)
	}
	if len(body) == 0 {
		return fmt.Errorf("%w: seed bundle is empty", ErrAttestation)
	}
	if want := bundleDigest(body); s.Digest != want {
		return fmt.Errorf("%w: seed bundle digest is %s, signature covers %s", ErrAttestation, want, s.Digest)
	}
	if root.AlgorithmName() != s.EffectiveAlgorithm() {
		return fmt.Errorf("%w: signature is %s but the pinned root is %s", ErrAttestation, s.EffectiveAlgorithm(), root.AlgorithmName())
	}
	sig, err := base64.StdEncoding.DecodeString(s.Signature)
	if err != nil {
		return fmt.Errorf("%w: seed bundle signature is not base64: %w", ErrAttestation, err)
	}
	if err := root.Verify(bundleMessageFor(s.EffectiveAlgorithm(), s.Issuer, s.CreatedAt, body), sig); err != nil {
		return fmt.Errorf("%w: seed bundle is not signed by the pinned root: %w", ErrAttestation, err)
	}
	return nil
}

// bundleMessageFor is the signed byte string for alg. ML-DSA appends its
// algorithm so the two schemes cannot be confused.
func bundleMessageFor(alg, issuer string, createdAt int64, body []byte) []byte {
	sum := sha256.Sum256(body)
	fields := []string{
		SeedBundleDomain,
		issuer,
		fmt.Sprintf("%d", createdAt),
		hex.EncodeToString(sum[:]),
	}
	if effectiveAlgorithm(alg) == AlgorithmMLDSA65 {
		fields = append(fields, AlgorithmMLDSA65)
	}
	return []byte(strings.Join(fields, "\n"))
}

func bundleDigest(body []byte) string {
	sum := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(sum[:])
}
