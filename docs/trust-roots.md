# Trust roots, cluster certificates, and derived subkeys

**Status:** decided, implemented in isotope. Extends
[isotope#23](../README.md#trust-verification) (attested evidence) rather than
replacing it.

## The shape

Trust is a set of **trusted sets**, and a set can name an upstream root instead
of enumerating its members. Two kinds of evidence, one ladder:

```
                    seed-42  (public root, key published)
                       │  signs
        ┌──────────────┼───────────────┐
   cluster: base    cluster: lab     cluster: ci        ← public clusters
        │ signs receipts over cluster|endpoint|time
   adhd, tuner, …                                        ← members

   cluster: home  (private root, self-signed, pinned locally)
     │ derives a subkey labelled for a child
   cluster: home-kb                                      ← derived, symmetric
```

- **Seed-signed certificates** answer "may this cluster speak for a root?" The
  verifier pins the root's public key and never talks to it.
- **Derived subkeys** answer "may this child speak for a cluster?" — symmetric,
  no PKI, and the child cannot mint as its parent.

`VerifyRegistration` accepts either. The ladder is unchanged: attested + registry
naming this host:port + mDNS naming the cluster is 6, attested + registry is 4,
everything else is 2. What changed is only what counts as *attested*.

## Roots

| root | identity | private key | trusted where |
| --- | --- | --- | --- |
| public base | `seed-42` | the lab operator's; never in a repo | the trust sets that *pin its key* |
| a private cluster | its cluster id | that cluster's operator | only the hosts that pin it |

**Nothing is embedded.** `seed-42` is a name, not a key in the binary. A cluster
launched offline must have exactly the same trust as one launched online, and an
embedded root would make "trusted by seed-42" a property of the build rather than
of what the operator pinned. So the public key travels with the seed — in
`seed.json`, or in the alarm config a cluster generates — and verification never
reaches the network for it.

The consequence is deliberate: a trust set that does not carry seed-42's key
accepts no public cluster, and one that carries it accepts them all. "Private
clusters trust public clusters" is therefore a statement about what a private
seed pins, not a default the library supplies.

### Where a root lives: seed.json

A cluster is a workspace of workspaces serviced by clusters, and `seed.json` is
where a workspace says which roots it accepts. The pin travels with the project
and with the cluster it generates, so:

- a laptop with no network trusts its own cluster and any public cluster whose
  root is in its seed, and refuses everything else — the same set it would trust
  online;
- a public surface trusts only what its own seed pins, so adopting `seed-42`
  somewhere does not make a stranger's private cluster admissible there;
- re-pinning a root is a `seed.json` change, reviewable in the same diff as the
  rest of the project's placement.

Nothing about the network, the registry, or discovery participates in choosing a
root.

**The edge is asymmetric on purpose.** A private cluster trusts a public one; the
public one does not thereby trust the private one. Publishing a key is not a
claim about who may publish back into it, and the lab's public surfaces must not
acquire a path to a stranger's cluster just because that stranger adopted
`seed-42`.

## Certificates

```json
{
  "cluster": "base-1234",
  "public_key": "base64(ed25519 or ml-dsa-65)",
  "issuer": "seed-42",
  "scope": ["attest", "registry"],
  "not_after": 1798761600,
  "algorithm": "ml-dsa-65",
  "signature": "base64(issuer signs: v1 || cluster || public_key || issuer || scope || not_after [|| ml-dsa-65])"
}
```

- `public_key` is the **subject** key and may be Ed25519 (32 bytes) or ML-DSA-65
  (1952 bytes); the decoded length decides which.
- `algorithm` is how the **issuer** signed. Empty (the default) means Ed25519;
  `ml-dsa-65` appends the algorithm to the signed bytes. It never describes the
  subject key.
- `issuer` is a root name. `issuer == cluster` is a **self-signed private root**:
  valid only where that key is pinned, which is exactly the private case.
- `scope` bounds what the cluster may attest for. Empty means `attest` only, so a
  certificate minted for a directory role cannot be replayed as an attestation
  grant.
- `not_after` is the only expiry. It is checked at verification, never trusted
  from the attestation.
- **Rotation needs both signatures.** A certificate that supersedes a key must be
  signed by the old key and the new one (same rule as
  `lezz.go/docs/attestation.md`), otherwise whoever holds the new key can claim
  to be whoever held the old one.

The chain is one hop: **root → cluster → receipt**. A cluster cannot certify
another cluster, because "can certify others" (rung 6) still has no operation
behind it — issuing rung 6 does not grant a minting capability. When it does,
depth becomes a decision, not an accident, and it belongs in this document first.

## Receipts

An attestation now carries its scheme:

| scheme | MAC | verified with | third parties can verify | quantum-safe |
| --- | --- | --- | --- | --- |
| `hmac-sha256` (default, `scheme` omitted) | HMAC over cluster \| endpoint \| issued_at | the cluster's secret, or a derived subkey | no — verification implies minting | no |
| `ed25519` | signature by the cluster's key, plus the cluster's certificate | the root the certificate chains to | yes | no |
| `ml-dsa-65` | FIPS 204 signature by the cluster's key, plus the cluster's certificate | the ML-DSA root the certificate chains to | yes | **yes** |

All three bind cluster, endpoint and issue time, so none can be replayed for
another endpoint, and all are bounded by the verifier's skew window. The scheme
is part of the signed bytes, so an ML-DSA signature cannot be replayed as an
Ed25519 receipt.

The HMAC scheme stays for two reasons: every released producer uses it
(adhd v0.10.0, smoke-alarm v0.13.0), and it is the right shape for a **derived
subkey**, where the whole point is that the parent can compute the child's key.

## Quantum safety

`ed25519` is a classical signature. A cryptographically relevant quantum computer
running Shor's algorithm can recover an Ed25519 private key from its public key,
so a recorded receipt or certificate is forgeable after the fact. `hmac-sha256`
is symmetric and is weakened by Grover's algorithm (halved security), not broken,
but verification still implies the ability to mint, so it is not third-party
evidence.

`ml-dsa-65` (FIPS 204, formerly Dilithium) is the post-quantum signature scheme
here. It is available in Go's standard library (`crypto/mldsa`) from Go 1.27. The
protocol offers it as an additive scheme; it does not silently upgrade anything.

**The pin is the policy.** A verifier accepts exactly the roots it pins:

- Pin only ML-DSA-65 roots → only ML-DSA-65 receipts are accepted. This is the
  quantum-safe configuration.
- Pin only Ed25519 roots → only Ed25519 receipts are accepted (legacy).
- Pin both → hybrid acceptance. Ed25519 receipts still verify, so the verifier is
  **not** quantum-safe even though a PQ path exists. Treat this as a migration
  state, not a destination.

A key's algorithm is inferred from its decoded length (32 bytes = Ed25519, 1952
bytes = ML-DSA-65), so the same `roots` map carries both and the operator does
not need a second configuration format.

Migrating a root: issue the new ML-DSA-65 root, pin it everywhere the old root is
pinned, switch producers to `SignReceiptMLDSA65`/`-alg ml-dsa-65`, then remove
the Ed25519 pin. Removing the Ed25519 pin is the step that actually makes the
verifier quantum-safe. See [quantum-safe.md](quantum-safe.md).

## Derived subkeys

```
derived = HKDF-SHA256(secret = parent secret, info = "isotope-subkey-v1:" + child)
```

- A parent hands a child its derived key, never its own: the child registers
  receipts as `cluster: <child>` and cannot mint as the parent.
- The verifier is configured with `Secrets[child] = derived`, so revoking a child
  is dropping one entry, not rotating the parent.
- Derivation is deterministic, so a parent that has lost the child's key can
  recompute it from its own secret and the child's name. There is no other state.

This is the right tool inside one administrative domain and the wrong tool
across one: a third party cannot check a derived receipt without being given the
derived key, so it does not replace a certificate, it scopes one.

## A person is a root too

A GitHub account publishes its SSH keys as `ssh-ed25519` lines at
`https://github.com/<user>.keys`, and an ed25519 SSH key is an ed25519 key. So a
person's published key pins as a root directly (`ParseSSHEd25519`,
`ParseKeyList`), with no certificate authority, no seed and no conversion step.

That makes the shortest honest test of this whole document a note and a key:

```sh
# once, on the machine that holds the private key
ssh-keygen -Y sign -n lezz-note notes/today.md      # writes notes/today.md.sig

# anywhere, offline, with only the published key
curl -s https://github.com/james-gibson.keys > allowed_signers.body
printf '%s %s\n' "github:james-gibson" "$(grep -m1 '^ssh-ed25519 ' allowed_signers.body | cut -d' ' -f1,2)" > allowed_signers
ssh-keygen -Y verify -f allowed_signers -I github:james-gibson -n lezz-note -s notes/today.md.sig < notes/today.md
```

`Good "lezz-note" signature for github:james-gibson` is the whole trust model in
one line: a root the operator pinned, an artifact it signed, and a decision made
without the network. The same key can issue a cluster certificate
(`SignCertificate(cert, personKey)`), so "my notes" and "my cluster" chain to one
identity — which is what makes a personal root useful rather than decorative.

`safe`: publishing a key is not a claim about what it may do. Pinning it is.

### The burned vector

For a result anyone can reproduce without asking for a key, `testdata/burned/`
commits a **deliberately burned** keypair owned by Zaphod Beeblebrox: private half
included, comment says `DO NOT USE`, and nothing it signs is worth anything. A
burned key is one everybody has, which makes him the least trustworthy owner
available — and verification does not care who signed, only what the signature
proves. The committed `note.md` + `note.md.sig` verify with the committed public
half, offline:

```sh
cd testdata/burned
ssh-keygen -Y verify -f allowed_signers -I zaphod-beeblebrox -n lezz-note -s note.md.sig < note.md
```

`go test` asserts that vector, that the private half really is the published key's
pair, and that the same key roots a cluster whose member's receipt verifies. A test
that needs a signature that *should* be refused generates a fresh key instead — the
burned one is for the positive path, so its fingerprint is asserted rather than
regenerated.

## Seed bundles: the root signs what travels

A seed is a declaration of what a workspace pins — roots, certificates, and the
material a cluster needs to come up. It has to work **online and offline**, and on
a host that may not be able to decrypt it: the same bytes have to be verifiable
before anything is decrypted, and without the network.

So the root signs the bytes as distributed, not the plaintext inside:

```sh
sops -e seed.json > seed.json.enc        # confidentiality (age/SOPS, recipients decide)
seed42 sign -in seed.json.enc            # authenticity (the pinned root)
seed42 verify -in seed.json.enc -pub @seed-42.pub
```

`SignSeedBundle` produces a detached `BundleSignature` — issuer, timestamp, the
SHA-256 of the body, and an Ed25519 or ML-DSA-65 signature over
`isotope-seed-bundle-v1 || issuer || created_at || digest [|| ml-dsa-65]`. The
algorithm travels in the signature (`algorithm`, empty means Ed25519), and an
ML-DSA bundle verifies only against an ML-DSA root. Three properties follow, and
each is tested:

- **A verifier needs only the pinned public key.** No registry, no age identity,
  no decryption. That is what makes an offline cluster's trust equal to an online
  one's: the bundle is evidence whether or not anyone can read inside it.
- **The ciphertext is the artifact.** One changed byte fails verification before
  an age key is involved, so SOPS' own MAC and the root's signature cover the same
  bytes from two directions.
- **The domains do not mix.** A seed-bundle signature cannot verify as a
  certificate (or a receipt), so a root's signature over a seed cannot be
  replayed as a grant.

## Custody: the device is the authority, the issuer key signs

The root key does not have to be the key that signs. The shape the lab uses:

```
YubiKey (authority)          seed issuer key                 what verifiers pin
  PIV slot, touch ───touch──▶ age/SOPS file ──decrypt──▶ ed25519     ──▶ "seed-42"
                                                          or ml-dsa-65 ──▶ "pq-seed-42"
                                                          │
                                              signs bundles and cluster certs
```

- The **issuer key** is an ordinary Ed25519 or ML-DSA-65 key whose public half is
  pinned as `seed-42` (or another name). For ML-DSA, pass `-alg ml-dsa-65` or set
  `SEED42_KEY_ALG`; the key's algorithm is never guessed. Nothing else changes
  for a verifier.
- Its private half is stored only encrypted — a SOPS file whose age recipient is
  the YubiKey's PIV slot, with `--touch-policy always`. Reading it requires the
  device and a physical touch; there is no unencrypted copy.
- The **touch is the authorisation**: it is what turns custody into the ability
  to sign. Once decrypted, the key is in memory and the YubiKey can be unplugged.

```sh
# once: an age identity on a PIV slot that demands a touch for every unwrap
age-plugin-yubikey --generate --slot 9a --touch-policy always --pin-policy once
export SOPS_AGE_KEY_CMD=age-plugin-yubikey

# the issuer key, encrypted at rest (a dotenv or a raw base64 value)
sops -e seed-issuer.key > seed-issuer.enc.yaml

# unlock once: the touch happens here, not per signature
seed42 agent -in sops:seed-issuer.enc.yaml -idle 15m

# from another shell, with the YubiKey unplugged
seed42 public -signer agent:/tmp/seed42-501.sock      # what to pin
seed42 sign   -signer agent:/tmp/seed42-501.sock -in seed.json.enc
seed42 certify -signer agent:/tmp/seed42-501.sock -cluster base-1
```

`seed42 agent` holds the unlocked key in memory only, listens on a `0600` unix
socket, and exposes exactly two operations — sign a certificate, sign a bundle.
It never offers raw signing, because a root that signs arbitrary bytes can be
turned into anything by whoever can reach the socket. It closes after `-idle`
without a request, and removing the socket does not take the key with it.

**What this does and does not prove.** The device is the authority *operationally*:
no touch, no issuer key, no signature. A verifier cannot see that, because it pins
the issuer key and the signature is ordinary ed25519. Making the device the
verifier-visible authority means the YubiKey signing a delegation over the issuer's
public key, which turns the chain into root → issuer → cluster; `docs/trust-roots.md`
keeps the chain one hop on purpose, so that is a decision, not a detail.

Without a YubiKey — or on a host that has to sign unattended — the same issuer key
can be unlocked by `-signer file:PATH` or `-signer env`, both of which are strictly
weaker: the key is on the host, and only the file mode protects it.

## What a verifier holds

```go
iso.TrustConfig{
    // Every root it accepts, named. Nothing is added for it: no entry, no trust.
    // The decoded length selects the algorithm (32B Ed25519, 1952B ML-DSA-65).
    Roots: map[string]string{
        "seed-42":    "base64(ed25519 public key)",     // classical public clusters
        "pq-seed-42": "base64(ml-dsa-65 public key)",  // quantum-safe public clusters
        "home":       "base64(ed25519 public key)",     // this private root
    },
    // Symmetric clusters, including derived children.
    Secrets: map[string]string{"home-kb": derived},
}
```

The asymmetry is a configuration property, not a rule in the code: a public
cluster's alarm pins `seed-42` (and gets it by default), and a private cluster's
alarm pins `seed-42` **and** its own root. Nothing stops an operator from pinning
a stranger's root — that operator has said, out loud, that they trust it. What
the code refuses is inferring that from proximity, discovery, or the registry.

## Non-goals, for now

- **No transitive trust.** A certificate chains to a pinned root, one hop. "A
  trusts B, B trusts C, therefore A trusts C" is how a lab loses control of its
  own surface.
- **No discovery of roots, and no embedded ones.** A root's key arrives with the
  seed: pinned in `seed.json` or in the configuration a cluster generated. Reading
  it from mDNS or the registry would rebuild isotope#23 one level up; baking it
  into the binary would make offline and online clusters trust different things.
- **No rung movement from scheme.** A certificate does not make a registration
  6 by itself; the registry and mDNS evidence still have to agree, because those
  are what say "this endpoint, here, now".
- **No automatic quantum migration.** Adding ML-DSA-65 does not stop Ed25519
  verification, and pinning both roots does not make a verifier quantum-safe.
  The operator chooses by choosing pins; a protocol that silently upgraded would
  break every existing receipt and every offline seed at once.
- **No key material in the repo, and no public key in the library either.**
  `cmd/seed42` prints a keypair for the operator to provision; the public half
  goes into the seeds and cluster configs that should accept it, the private half
  never leaves the operator's store.
