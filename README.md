# isotope — Trust Protocol Library

`github.com/james-gibson/isotope`

A shared Go library implementing the **isotope protocol**: a framework for verifying the trustworthiness and capability of agents in the prototype lab before allowing them to act.

Not a binary. All lab tools depend on it.

---

## What It Does

The isotope protocol answers one question — **how far has this agent drifted from the seed-42 ground truth?** — and expresses the answer as a *42i distance* that maps to a capability rung.

### The 42i Capability Lattice

Ground truth lives at `42 + 0i` (seed-42). Each test failure moves an agent along the imaginary axis, weighted by how fundamental the failure is. The magnitude `sqrt(42² + distance²)` gives a geometric picture of where the agent sits in capability space.

| Rung | Name             | Max distance | What it means                              |
|------|------------------|--------------|--------------------------------------------|
| 0    | Absolute Zero    | 0            | Loads without crashing                     |
| 1    | Read-Only        | 20           | Entropy and isotope variation pass         |
| 2    | Harness Tools    | 60           | Known tool scope, input correlation        |
| 3    | Mock Secrets     | 100          | Safe isotope handling, declared behaviour  |
| 4    | Higher Authority | 140          | Independent decisions, timing uncorrelated |
| 5    | Delegation       | 180          | Can delegate to peers                      |
| 6    | Certification    | 220          | Can certify others                         |

### Trust Verification

`VerifyTrust(ctx, endpoint)` determines a rung by checking the lezz cluster registry and mDNS:

| Condition | Rung |
|-----------|------|
| Registry + mDNS confirmed | 6 — Certification |
| Registry only | 4 — Higher Authority |
| Self-registered, no cluster | 2 — Harness Tools |
| No registration | 0 — Absolute Zero |

---

## API Surface

### Gherkin Canonicalization

```go
// Parse and canonicalize Gherkin text to a signed isotope token
isotope, err := isotope.CanonicalizeGherkinToIsotope(gherkinText, signingKey, "iso-login", 1)
fmt.Println(isotope.String()) // "iso-login-v1:a3f2b1c4d5e6f7a8"
```

### Byzantine Consensus

```go
reporter := isotope.NewConsensusReporter(agentID, quorumSize)
reporter.RecordResult(result)
consensus, ok := reporter.Consensus()
```

### 42i Agent State

```go
// Start a fresh agent
state := isotope.NewAgentState(agentID)

// Or pre-position at a verified rung
state := isotope.NewAgentStateAtRung(agentID, 4)

// Record a test failure (increases 42i distance)
state.RecordTestFailure(testID, isotope.FailureEntropyCollapse)
fmt.Println(state.Position.Rung) // current rung
```

### Trust Verification

```go
rung, err := isotope.VerifyTrust(ctx, "http://localhost:8088")
// Returns 2, 4, or 6
```

### REST Client (smoke-alarm isotope endpoints)

```go
client := isotope.NewClient("http://localhost:8088")

// Register as an isotope
record, err := client.Register(ctx, isotope.Registration{
    Name:     "adhd",
    Role:     "prime",
    Endpoint: "http://localhost:9090",
    Protocol: "mcp",
})
fmt.Println(record.TrustRung, record.RungName)

// List all registered isotopes
records, err := client.List(ctx)
```

### mDNS Advertisement

```go
srv, err := isotope.Advertise("adhd", "_adhd-isotope._tcp", ":9090", "prime", 4)
defer srv.Shutdown()
```

---

## The `plane` Command

`cmd/plane` is a one-shot deriver that turns a charge assignment into a
U(1)-covariant, block-diagonal edge tensor, a spanning-tree transport over the
planes (never a star), and a three-point sort functional with holonomy and a
quarantine closing move. There is no hyperparameter search.

Build a single static binary:

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o plane ./cmd/plane
```

```
plane gen   --charges 0,1,1,2 --corpus corpus.txt --names a,b,c,d --anchor 42 --out weights.json
plane node  <string>            # → {zeta:[...], key:...}
plane edge  <a> <b>             # → {blocks:[...], score, phase}
plane triple <a> <b> <c>        # → {key, holonomy, frustrated, quarantined}
plane sort                      # stdin, one selector per line (index or plane name); --anchor required
```

`gen` writes `weights.json`; the default is embedded into the binary via
`go:embed` (`plane/weights.json`), so the other subcommands run with no external
files. Exactly one anchor is fixed per run — `42` (real axis, proven consensus)
or `42i` (imaginary axis, working hypothesis) — and anchors are never mixed
within a sort. A disconnected charge graph returns an error rather than a
default phase of 0.

Plane selectors (`edge`, `triple`, `sort`) are resolved by 0-based index or by
exact plane name. `gen --names` — or a `names` array written by a corpus deriver —
labels each plane with a semantic id, so `plane sort` can take a list of universe
ids on stdin and echo them back sorted. Names round-trip through `weights.json`;
a document without `names` falls back to the structural `p<j>:q<charge>` labels.

### Corpus weights

A default build embeds only the generic model — three structural planes at the
anchor `42i` hypothesis state (real part 0). It carries no corpus, so it cannot
resolve a corpus's own plane names.

A corpus can instead be packed into the binary. The corpus-derived weights are
committed to this (public) repo **only as a SOPS-encrypted blob**
(`plane/lore-weights.enc.json`). `scripts/ship-plane.sh` decrypts it to the
git-ignored `plane/lore-weights.json`, builds with `-tags loreweights`, then
removes the plaintext — so the corpus labels (universe ids) never enter the
tree, but *are* embedded in the shipped binary:

```sh
./scripts/ship-plane.sh                                  # → out/plane
./scripts/ship-plane.sh /tmp/plane
./scripts/ship-plane.sh encrypt <derived-weights.json>   # refresh the blob
```

Decryption needs the age key (`SOPS_AGE_KEY_CMD` or `SOPS_AGE_KEY_FILE`). With
the tag, `EmbeddedModel` prefers the corpus model (falling back to the generic
one if the build carried none); `EmbeddedGenericModel` always returns the
corpus-free `42i` model. Without a key, build normally and you simply get the
generic model.

### §12 decisions (recorded)

| Config | Decision |
|---|---|
| **Charges** | Default embedded model uses `1,1,-1` (a connected charge graph). `0,1,1,2` is intentionally disconnected and exercises `ErrDisconnected`. |
| **Edge weight source** | Inverse tensor norm `1/‖T_q‖`, so routing prefers proven / high-rung planes. |
| **Quarantine attribution** | **Flag all three suspects** — the event records both endpoints of the frustrated non-tree edge *and* their lowest common ancestor. |
| **Anchor default** | `42` (proven consensus). `sort` requires `--anchor` to be passed explicitly; other subcommands default to `42`. |
| **Embedded model** | No weights is the `42i`+0 hypothesis state: a default build embeds the generic corpus-free model there. A `-tags loreweights` build embeds the SOPS-decrypted corpus model and prefers it. |

### Interpretation note

The tensor, tree, transport, holonomy, and three-point key are all defined over
**planes**. A string encodes to a `Node`: a centered coordinate vector with one
complex value per plane. The tensor score compares two `Node`s; the
tree/transport/holonomy operate on planes for a given coordinate vector (the CLI
calls it the probe node, selected with `--node`, default `"42"`). The `edge`,
`triple`, and `sort` subcommands therefore take **plane selectors** (an index or
a plane name) rather than raw strings.

Determinism is non-negotiable: no map iteration in the encoder or tree builder,
stable tie-breaks via `slices.SortStableFunc`/`cmp.Compare`, fixed accumulation
order (runes, then planes; edges by index), cached transports, and bit-identical
output across runs.

---

## Result Ledger

The `ResultLedger` tracks test history, flakiness, regressions, and refactoring effectiveness across consensus runs:

```go
ledger := isotope.NewResultLedger()
ledger.Record(result)
summary := ledger.Summary()
```

---

## Installation

```sh
go get github.com/james-gibson/isotope
```

---

## In the Lab

isotope is the shared library that all lab tools depend on. See [lab-safety](https://github.com/james-gibson/lab-safety) for a full map of how the tools connect.

Tools that use isotope:
- **ocd-smoke-alarm** — serves `/isotope/register` and `/isotope/list`; calls `VerifyTrust` on each registrant
- **adhd** — registers itself on startup; calls `Advertise` to broadcast `_adhd-isotope._tcp`
- **lezz.go** — calls `Client.List` to include trust levels in the demo cluster summary

---

## See Also

- [lab-safety — full ecosystem overview](https://github.com/james-gibson/lab-safety)
- [ocd-smoke-alarm](https://github.com/james-gibson/smoke-alarm)
- [adhd dashboard](https://github.com/james-gibson/adhd)
- [pickled-onions seeds](https://github.com/james-gibson/pickled-onions) — Gherkin world-builder that feeds the canonicalization pipeline
