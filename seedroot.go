package isotope

import (
	"crypto/ed25519"
	"fmt"
)

// PublicSeedCluster is the conventional *name* of the lab's public base seed.
//
// It is only a name. No key is embedded for it, on purpose: a cluster launched
// offline must have exactly the same trust as one launched online, and a root
// baked into the binary would make "trusted by seed-42" a property of the build
// rather than of what the operator pinned. The key travels with the seed — in
// seed.json, or in the alarm config a cluster generates — and verification never
// reaches the network for it (docs/trust-roots.md).
const PublicSeedCluster = "seed-42"

// ParseRoots turns a name→base64 configuration into the roots a verifier pins.
//
// There is no implicit root. An empty map pins nothing, so nothing is attested;
// naming seed-42 is not enough, its key has to be there. That is what makes an
// offline cluster trust exactly what an online one does: the difference between
// them is connectivity, never authority.
// ParseRoots is the Ed25519-only form kept for callers written before ML-DSA
// support. New code should use ParseRootKeys, which also accepts ML-DSA-65 roots;
// an ML-DSA key here is an error rather than a silently dropped pin.
func ParseRoots(configured map[string]string) (map[string]ed25519.PublicKey, error) {
	keys, err := ParseRootKeys(configured)
	if err != nil {
		return nil, err
	}
	roots := make(map[string]ed25519.PublicKey, len(keys))
	for name, key := range keys {
		if key.AlgorithmName() != AlgorithmEd25519 {
			return nil, fmt.Errorf("root %q is %s; use ParseRootKeys to pin a post-quantum root", name, key.AlgorithmName())
		}
		roots[name] = key.Ed25519
	}
	return roots, nil
}
