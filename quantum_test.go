package isotope

import (
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"
)

func mldsaKeypair(t *testing.T) (*mldsa.PublicKey, *mldsa.PrivateKey) {
	t.Helper()
	priv, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatalf("generate ml-dsa-65 key: %v", err)
	}
	pub := priv.PublicKey()
	return pub, priv
}

func mlDSAReceipt(t *testing.T, cluster string) (Attestation, RootKey, *mldsa.PrivateKey) {
	t.Helper()
	rootPub, rootPriv := mldsaKeypair(t)
	clusterPub, clusterPriv := mldsaKeypair(t)
	pubBytes := clusterPub.Bytes()
	cert, err := SignCertificateMLDSA65(Certificate{
		Cluster:   cluster,
		PublicKey: base64.StdEncoding.EncodeToString(pubBytes),
		Issuer:    "seed-42",
	}, rootPriv)
	if err != nil {
		t.Fatalf("sign ml-dsa-65 certificate: %v", err)
	}
	now := time.Unix(1_800_000_000, 0)
	receipt, err := SignReceiptMLDSA65(clusterPriv, cert, "http://127.0.0.1:62000/mcp", now)
	if err != nil {
		t.Fatalf("sign ml-dsa-65 receipt: %v", err)
	}
	return receipt, RootKey{Algorithm: AlgorithmMLDSA65, MLDSA65: rootPub}, clusterPriv
}

// TestMLDSARootVerifiesQuantumReceipt is the post-quantum path end to end: an
// ML-DSA root certifies an ML-DSA cluster, and the receipt is checked without an
// Ed25519 key anywhere.
func TestMLDSARootVerifiesQuantumReceipt(t *testing.T) {
	receipt, root, _ := mlDSAReceipt(t, "quantum-home")
	now := time.Unix(1_800_000_000, 0)
	keyring := Keyring{MLDSARoots: map[string]*mldsa.PublicKey{PublicSeedCluster: root.MLDSA65}}
	if err := receipt.VerifyWith(keyring, "http://127.0.0.1:62000/mcp", now, 0); err != nil {
		t.Fatalf("ML-DSA receipt rejected by an ML-DSA keyring: %v", err)
	}
}

// TestQuantumKeyringRejectsEd25519Receipt: pinning only ML-DSA roots must mean an
// Ed25519 receipt is not evidence. This is the property an operator relies on
// when they require quantum safety.
func TestQuantumKeyringRejectsEd25519Receipt(t *testing.T) {
	clusterPub, clusterPriv := keypair(t)
	rootPub, rootPriv := keypair(t)
	cert, err := SignCertificate(Certificate{
		Cluster: "classical-home", PublicKey: b64(clusterPub), Issuer: PublicSeedCluster,
	}, rootPriv)
	if err != nil {
		t.Fatalf("sign certificate: %v", err)
	}
	now := time.Unix(1_800_000_000, 0)
	receipt := SignReceiptEd25519(clusterPriv, cert, "http://127.0.0.1:62001/mcp", now)

	// The Ed25519 root is not pinned, and there is no ML-DSA root under that
	// name. A verifier that requires quantum evidence must not fall back.
	quantumOnly := Keyring{MLDSARoots: map[string]*mldsa.PublicKey{}}
	if err := receipt.VerifyWith(quantumOnly, "http://127.0.0.1:62001/mcp", now, 0); err == nil {
		t.Fatal("an Ed25519 receipt was accepted by an ML-DSA-only keyring")
	}

	// Pinning the Ed25519 key is what makes it evidence again.
	classical := Keyring{Roots: map[string]ed25519.PublicKey{PublicSeedCluster: rootPub}}
	if err := receipt.VerifyWith(classical, "http://127.0.0.1:62001/mcp", now, 0); err != nil {
		t.Fatalf("pinned Ed25519 root rejected its own receipt: %v", err)
	}
}

// TestMLDSAReceiptDoesNotVerifyWithEd25519Pin is the other direction: an ML-DSA
// signature is never checked with an Ed25519 key, even under the same root name.
func TestMLDSAReceiptDoesNotVerifyWithEd25519Pin(t *testing.T) {
	receipt, _, _ := mlDSAReceipt(t, "quantum-home")
	classicalPub, _ := keypair(t)
	now := time.Unix(1_800_000_000, 0)
	keyring := Keyring{Roots: map[string]ed25519.PublicKey{PublicSeedCluster: classicalPub}}
	if err := receipt.VerifyWith(keyring, "http://127.0.0.1:62000/mcp", now, 0); err == nil {
		t.Fatal("an ML-DSA receipt was accepted with an Ed25519 pin")
	}
}

// TestMLDSACertificateCannotBeDowngraded: stripping the algorithm from an ML-DSA
// certificate must not make it verify as Ed25519.
func TestMLDSACertificateCannotBeDowngraded(t *testing.T) {
	_, rootPriv := mldsaKeypair(t)
	clusterPub, _ := mldsaKeypair(t)
	cert, err := SignCertificateMLDSA65(Certificate{
		Cluster: "quantum-home", PublicKey: base64.StdEncoding.EncodeToString(clusterPub.Bytes()),
		Issuer: PublicSeedCluster,
	}, rootPriv)
	if err != nil {
		t.Fatalf("sign certificate: %v", err)
	}
	cert.Algorithm = ""
	roots := map[string]ed25519.PublicKey{PublicSeedCluster: mustDecode(t, b64(make([]byte, ed25519.PublicKeySize)))}
	if _, err := cert.VerifyCertificate(roots, time.Unix(1_800_000_000, 0)); err == nil {
		t.Fatal("a downgraded ML-DSA certificate was checked as Ed25519")
	}
}

// TestMixedCertificateChains covers the migration shapes: the issuer and the
// cluster key may use different algorithms, and each proof is checked with the
// key that actually made it.
func TestMixedCertificateChains(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	endpoint := "http://127.0.0.1:62010/mcp"

	t.Run("ML-DSA root certifies an ed25519 cluster", func(t *testing.T) {
		rootPub, rootPriv := mldsaKeypair(t)
		clusterPub, clusterPriv := keypair(t)
		cert, err := SignCertificateMLDSA65(Certificate{
			Cluster: "mixed-a", PublicKey: b64(clusterPub), Issuer: PublicSeedCluster,
		}, rootPriv)
		if err != nil {
			t.Fatalf("sign certificate: %v", err)
		}
		receipt := SignReceiptEd25519(clusterPriv, cert, endpoint, now)
		keyring := Keyring{MLDSARoots: map[string]*mldsa.PublicKey{PublicSeedCluster: rootPub}}
		if err := receipt.VerifyWith(keyring, endpoint, now, 0); err != nil {
			t.Fatalf("ML-DSA-rooted ed25519 receipt rejected: %v", err)
		}
	})

	t.Run("ed25519 root certifies an ML-DSA cluster", func(t *testing.T) {
		rootPub, rootPriv := keypair(t)
		clusterPub, clusterPriv := mldsaKeypair(t)
		cert, err := SignCertificate(Certificate{
			Cluster: "mixed-b", PublicKey: base64.StdEncoding.EncodeToString(clusterPub.Bytes()), Issuer: PublicSeedCluster,
		}, rootPriv)
		if err != nil {
			t.Fatalf("sign certificate: %v", err)
		}
		receipt, err := SignReceiptMLDSA65(clusterPriv, cert, endpoint, now)
		if err != nil {
			t.Fatalf("sign receipt: %v", err)
		}
		keyring := Keyring{Roots: map[string]ed25519.PublicKey{PublicSeedCluster: rootPub}}
		if err := receipt.VerifyWith(keyring, endpoint, now, 0); err != nil {
			t.Fatalf("ed25519-rooted ML-DSA receipt rejected: %v", err)
		}
	})
}

// TestParseRootKeyInfersAlgorithm: a pin is a key, and the algorithm comes from
// the key rather than from a caller's guess.
func TestParseRootKeyInfersAlgorithm(t *testing.T) {
	edPub, _ := keypair(t)
	edKey, err := ParseRootKey(b64(edPub))
	if err != nil {
		t.Fatalf("parse ed25519 root: %v", err)
	}
	if edKey.AlgorithmName() != AlgorithmEd25519 {
		t.Fatalf("ed25519 root parsed as %s", edKey.AlgorithmName())
	}

	pqPub, _ := mldsaKeypair(t)
	pqKey, err := ParseRootKey(base64.StdEncoding.EncodeToString(pqPub.Bytes()))
	if err != nil {
		t.Fatalf("parse ml-dsa-65 root: %v", err)
	}
	if pqKey.AlgorithmName() != AlgorithmMLDSA65 {
		t.Fatalf("ml-dsa-65 root parsed as %s", pqKey.AlgorithmName())
	}
}

// TestMLDSASeedBundle is the offline seed signature: no network, no registry,
// just the pinned root and the bytes that travel.
func TestMLDSASeedBundle(t *testing.T) {
	pub, priv := mldsaKeypair(t)
	body := []byte("sops-ciphertext")
	now := time.Unix(1_800_000_000, 0)
	sig, err := SignSeedBundle(priv, PublicSeedCluster, body, now)
	if err != nil {
		t.Fatalf("sign bundle: %v", err)
	}
	if sig.Algorithm != AlgorithmMLDSA65 {
		t.Fatalf("bundle signature algorithm is %q, want %q", sig.Algorithm, AlgorithmMLDSA65)
	}
	root := RootKey{Algorithm: AlgorithmMLDSA65, MLDSA65: pub}
	if err := sig.VerifyWith(root, body); err != nil {
		t.Fatalf("verify bundle: %v", err)
	}
	if err := sig.Verify(ed25519.PublicKey(make([]byte, ed25519.PublicKeySize)), body); err == nil {
		t.Fatal("an ML-DSA bundle verified with the Ed25519-only API")
	}
	if err := sig.VerifyWith(RootKey{Algorithm: AlgorithmEd25519, Ed25519: make(ed25519.PublicKey, ed25519.PublicKeySize)}, body); err == nil {
		t.Fatal("an ML-DSA bundle verified against an Ed25519 root")
	}
	if err := sig.VerifyWith(root, []byte("tampered")); err == nil {
		t.Fatal("a bundle verified after its body changed")
	}
}

// TestEd25519SeedBundleStillVerifies guards backward compatibility: the bytes an
// existing .sig covers did not change.
func TestEd25519SeedBundleStillVerifies(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	body := []byte("old-bundle")
	sig, err := SignSeedBundle(priv, PublicSeedCluster, body, time.Unix(1_800_000_000, 0))
	if err != nil {
		t.Fatalf("sign bundle: %v", err)
	}
	if sig.Algorithm != "" {
		t.Fatalf("ed25519 bundle carries algorithm %q, want empty for compatibility", sig.Algorithm)
	}
	if err := sig.Verify(pub, body); err != nil {
		t.Fatalf("verify bundle: %v", err)
	}
}
