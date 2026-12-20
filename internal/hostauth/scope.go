package hostauth

import (
	"crypto/sha256"
	"encoding/hex"
)

type Scope string

const (
	Read    Scope = "read"
	Control Scope = "control"
	Admin   Scope = "admin"
	Pair    Scope = "pair"
)

func Allows(have, need Scope) bool {
	switch need {
	case Read:
		return have == Read || have == Control || have == Admin
	case Control:
		return have == Control || have == Admin
	case Admin:
		return have == Admin
	case Pair:
		return true
	}
	return false
}

// RelayGrant contains only the credential digest and scope needed to admit a
// device to an encrypted stream. The host still authorizes each inner request.
type RelayGrant struct {
	TokenHash string `json:"tokenHash"`
	Scope     Scope  `json:"scope"`
}

func TokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return "sha256:" + hex.EncodeToString(sum[:])
}
