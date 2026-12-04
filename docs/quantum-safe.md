# Quantum-safe signatures in the lab

Status: **added, additive, opt-in.** Ed25519 still works everywhere it did. This
document records what changed, what is now quantum-safe, what is **not**, and how
to move a root from one to the other.

## Why

Ed25519 is a classical signature scheme. Its security rests on the discrete
logarithm problem over Curve25519. A cryptographically relevant quantum computer
running Shor's algorithm solves that problem, which means:

- a recorded Ed25519 public key reveals the private key to such an adversary, and
- a recorded receipt or certificate can be forged after the fact.

"Record now, decrypt later" makes this a present problem for long-lived trust
material even before the hardware exists. ML-DSA (FIPS 204, formerly Dilithium)
is the NIST post-quantum signature standard. Go 1.27 ships it as `crypto/mldsa`.

## What changed

The isotope protocol gained a third evidence scheme, `ml-dsa-65`, alongside
`hmac-sha256` and `ed25519`:

| scheme | third-party evidence | quantum-safe |
| --- | --- | --- |
| `hmac-sha256` | no (verification implies minting) | no (Grover halves the margin) |
| `ed25519` | yes | **no** |
| `ml-dsa-65` | yes | **yes** |

New API in `github.com/james-gibson/isotope`:

| operation | Ed25519 (existing) | ML-DSA-65 (new) |
| --- | --- | --- |
| sign a certificate | `SignCertificate` / `SignCertificateWith` | `SignCertificateMLDSA65` |
| sign a receipt | `SignReceiptEd25519` | `SignReceiptMLDSA65` |
| verify a certificate | `VerifyCertificate` | `VerifyCertificateKey` |
| verify a receipt | `Attestation.VerifyWith` | same (dispatches on `scheme`) |
| pin a root | `ParseRoots` (Ed25519-only) | `ParseRootKeys` (both) |
| sign a seed bundle | `SignSeedBundle` | same (detects the signer) |
| verify a seed bundle | `BundleSignature.Verify` | `BundleSignature.VerifyWith` |

The algorithm travels with the proof:

- `Certificate.algorithm` — empty means Ed25519; `ml-dsa-65` appends the
  algorithm to the signed bytes. It describes the **issuer** signature, not the
  subject key.
- `Attestation.scheme` — `ml-dsa-65` selects the ML-DSA verifier.
- `BundleSignature.algorithm` — same rule as the certificate.

The subject key's algorithm is inferred from its decoded length: 32 bytes is
Ed25519, 1952 bytes is ML-DSA-65. The two cannot be confused.

## The pin is the policy

A verifier accepts exactly the roots it pins:

| pinned roots | accepted receipts | quantum-safe? |
| --- | --- | --- |
| Ed25519 only | Ed25519 | no |
| ML-DSA-65 only | ML-DSA-65 | **yes** |
| both | both | no — Ed25519 is still accepted |

Pinning both is a **migration state**, not a destination. The last step of a
migration is removing the Ed25519 pin; that is the step that makes the verifier
quantum-safe.

There is no automatic upgrade. A protocol that silently switched schemes would
invalidate every recorded receipt and every offline seed at once.

## Using it

Provision a post-quantum seed root:

```sh
seed42 init -alg ml-dsa-65          # public 1952B, private 32B FIPS 204 seed
seed42 certify -cluster base-1 -alg ml-dsa-65
seed42 certify -cluster base-1 -cluster-alg ml-dsa-65   # PQ cluster key, ed25519 issuer
seed42 sign -alg ml-dsa-65 -in seed.json.enc
seed42 verify -in seed.json.enc -pub @pq-seed-42.pub
```

Pin it in a seed or alarm config:

```json
{
  "roots": {
    "pq-seed-42": "base64(1952-byte ML-DSA-65 public key)"
  }
}
```

The same `roots` map carries Ed25519 and ML-DSA-65 keys; no second config format
is needed.

## Lab inventory

The audit that produced this document found Ed25519 in the following places.

| tool | where | status after the migration |
| --- | --- | --- |
| **isotope** | certificate, attestation, seed bundle, `cmd/seed42` | **v0.7.0** — ML-DSA-65 implemented and tested; Ed25519 preserved |
| **adhd** | certificate receipts (`LEZZ_CLUSTER_CERT`/`KEY`) | **v0.11.0** — the certificate's subject key selects Ed25519 or ML-DSA-65 |
| **smoke-alarm** | pinned roots and receipt verification | **v0.14.0** — parses both root types and verifies both schemes |
| **lezz** | cluster certificate/key provisioning; debug leases | **v0.16.0** — provisions and signs ML-DSA cluster certificates. Debug leases remain `ssh-keygen` Ed25519 |
| **zaphod** | burned Ed25519 SSH identity, age/X25519 note encryption | **not migrated** — a burned SSH fixture; SSH has no ML-DSA signature key type |
| **skillz** | OWASP compliance guidance mentions Ed25519 | documented override: prefer ML-DSA-65/hybrid for new signing roots |
| **kb** | seed-propagation notes | updated with the quantum-safety caveat |

The trust path is fully migrated. The only remaining Ed25519 is where the
underlying primitive cannot sign with ML-DSA: `ssh-keygen` SSHSIG (zaphod, lezz
debug leases) and age/X25519 recipients.

### Caveats that are not bugs

- **OpenSSH does not sign with ML-DSA.** `ssh-keygen -t ed25519` stays Ed25519.
  A quantum-safe signature over a lease or an artifact needs a separate signer
  (isotope's ML-DSA path or a dedicated tool), not a new `ssh-keygen` flag.
- **age recipients are X25519.** age has no standard ML-KEM recipient, so
  encrypting a seed to an age key is classical confidentiality. The *signature*
  over the ciphertext can still be ML-DSA; confidentiality and authenticity are
  separate properties.
- **HMAC is not third-party evidence.** A shared secret cannot prove membership
  to someone who does not hold it. ML-DSA changes that; it does not make HMAC
  quantum-safe.

## Test evidence

`go test ./...` in isotope covers:

- an ML-DSA root certifies an ML-DSA cluster and its receipt verifies;
- an Ed25519 receipt is refused by an ML-DSA-only keyring;
- an ML-DSA receipt is refused by an Ed25519-only pin;
- stripping `algorithm` from an ML-DSA certificate does not downgrade it;
- Ed25519 certificates, receipts and seed bundles still verify byte-for-byte;
- `cmd/seed42` signs bundles, certificates and agent requests with ML-DSA.

Run the focused set with:

```sh
go test -run 'MLDSA|Quantum|SeedBundle|Downgrade' ./...
```
