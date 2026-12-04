package main

import (
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"

	"github.com/james-gibson/isotope"
)

// TestMLDSASignerSignsBundlesAndCertificates is the post-quantum custody path:
// the same -signer seam, an ML-DSA-65 key, and proofs that carry their
// algorithm.
func TestMLDSASignerSignsBundlesAndCertificates(t *testing.T) {
	issuer, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatalf("generate issuer: %v", err)
	}
	cluster, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatalf("generate cluster: %v", err)
	}

	s, err := resolveSigner("file:"+writeKey(t, issuer.Bytes()), isotope.AlgorithmMLDSA65)
	if err != nil {
		t.Fatalf("resolveSigner: %v", err)
	}
	if s.Algorithm() != isotope.AlgorithmMLDSA65 {
		t.Fatalf("signer algorithm = %q", s.Algorithm())
	}

	body := []byte("ENC[AES256_GCM,data:seed,iv:00]")
	sig, err := s.SignBundle(isotope.PublicSeedCluster, body, time.Now())
	if err != nil {
		t.Fatalf("SignBundle: %v", err)
	}
	root := isotope.RootKey{Algorithm: isotope.AlgorithmMLDSA65, MLDSA65: issuer.PublicKey()}
	if verifyErr := sig.VerifyWith(root, body); verifyErr != nil {
		t.Fatalf("bundle does not verify: %v", err)
	}

	cert, err := s.SignCertificate(isotope.Certificate{
		Cluster:   "quantum-1",
		PublicKey: base64.StdEncoding.EncodeToString(cluster.PublicKey().Bytes()),
		Issuer:    isotope.PublicSeedCluster,
		Scope:     []string{isotope.ScopeAttest},
	})
	if err != nil {
		t.Fatalf("SignCertificate: %v", err)
	}
	if cert.EffectiveAlgorithm() != isotope.AlgorithmMLDSA65 {
		t.Fatalf("certificate algorithm = %q", cert.EffectiveAlgorithm())
	}
	subject, err := cert.VerifyCertificateKey(map[string]isotope.RootKey{
		isotope.PublicSeedCluster: root,
	}, time.Now())
	if err != nil {
		t.Fatalf("certificate does not verify: %v", err)
	}
	receipt, err := isotope.SignReceiptMLDSA65(cluster, cert, "http://127.0.0.1:63000/mcp", time.Now())
	if err != nil {
		t.Fatalf("SignReceiptMLDSA65: %v", err)
	}
	keyring := isotope.Keyring{MLDSARoots: map[string]*mldsa.PublicKey{isotope.PublicSeedCluster: issuer.PublicKey()}}
	if err := receipt.VerifyWith(keyring, "http://127.0.0.1:63000/mcp", time.Now(), 0); err != nil {
		t.Fatalf("receipt does not verify: %v", err)
	}
	if subject.AlgorithmName() != isotope.AlgorithmMLDSA65 {
		t.Fatalf("subject algorithm = %q", subject.AlgorithmName())
	}
}

// TestMLDSAAgentReportsItsAlgorithm makes the unlock agent algorithm-aware
// without letting the socket sign arbitrary bytes.
func TestMLDSAAgentReportsItsAlgorithm(t *testing.T) {
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	socket := startAgent(t, localSigner{key: key, alg: isotope.AlgorithmMLDSA65})

	client := &agentSigner{socket: socket, alg: isotope.AlgorithmMLDSA65}
	got, ok := client.Public().(*mldsa.PublicKey)
	if !ok || !got.Equal(key.Public()) {
		t.Fatal("the agent did not report the unlocked ML-DSA key")
	}
	if client.Algorithm() != isotope.AlgorithmMLDSA65 {
		t.Fatalf("agent algorithm = %q", client.Algorithm())
	}

	body := []byte("bundle")
	sig, err := client.SignBundle(isotope.PublicSeedCluster, body, time.Now())
	if err != nil {
		t.Fatalf("SignBundle: %v", err)
	}
	root := isotope.RootKey{Algorithm: isotope.AlgorithmMLDSA65, MLDSA65: key.PublicKey()}
	if verifyErr := sig.VerifyWith(root, body); verifyErr != nil {
		t.Fatalf("agent bundle does not verify: %v", err)
	}
}

// TestQuantumAndClassicalSignersDoNotMix: a caller cannot label an Ed25519
// signature as ML-DSA and have it verified.
func TestQuantumAndClassicalSignersDoNotMix(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	s, err := resolveSigner("file:"+writeKey(t, priv), isotope.AlgorithmEd25519)
	if err != nil {
		t.Fatalf("resolveSigner: %v", err)
	}
	sig, err := s.SignBundle(isotope.PublicSeedCluster, []byte("bundle"), time.Now())
	if err != nil {
		t.Fatalf("SignBundle: %v", err)
	}
	classical := isotope.RootKey{Algorithm: isotope.AlgorithmEd25519, Ed25519: pub}
	if verifyErr := sig.VerifyWith(classical, []byte("bundle")); verifyErr != nil {
		t.Fatalf("classical bundle does not verify: %v", err)
	}
	mldsaRoot, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatalf("generate ml-dsa key: %v", err)
	}
	if err := sig.VerifyWith(isotope.RootKey{Algorithm: isotope.AlgorithmMLDSA65, MLDSA65: mldsaRoot.PublicKey()}, []byte("bundle")); err == nil {
		t.Fatal("an Ed25519 signature verified as ML-DSA")
	}
}
