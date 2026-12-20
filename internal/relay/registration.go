package relay

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gcode/internal/hostauth"
)

const registrationTimeout = 5 * time.Second

type hostProof struct {
	PublicKey ed25519.PublicKey     `json:"publicKey"`
	Signature []byte                `json:"signature"`
	Grants    []hostauth.RelayGrant `json:"grants"`
}

func registrationMessage(challenge []byte) []byte {
	return append([]byte("GCode relay host registration v1\x00"), challenge...)
}

func readRegistration(conn *wsConn, value any) error {
	opcode, payload, err := conn.ReadMessage(ControlFrameBytes)
	if err != nil {
		return err
	}
	if opcode != opText {
		return errors.New("expected relay registration text frame")
	}
	return json.Unmarshal(payload, value)
}

func writeRegistration(conn *wsConn, value any) error {
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return conn.WriteMessage(opText, payload)
}

func verifyHost(conn *wsConn, hostID string) ([]hostauth.RelayGrant, error) {
	_ = conn.conn.SetReadDeadline(time.Now().Add(registrationTimeout))
	defer conn.conn.SetReadDeadline(time.Time{})
	challenge := make([]byte, 32)
	if _, err := rand.Read(challenge); err != nil {
		return nil, err
	}
	if err := writeRegistration(conn, challenge); err != nil {
		return nil, err
	}
	var proof hostProof
	if err := readRegistration(conn, &proof); err != nil {
		return nil, err
	}
	if len(proof.PublicKey) != ed25519.PublicKeySize ||
		hostauth.HostIDForKey(proof.PublicKey) != hostID ||
		!ed25519.Verify(proof.PublicKey, registrationMessage(challenge), proof.Signature) {
		return nil, errors.New("invalid relay host proof")
	}
	if !validGrants(proof.Grants) {
		return nil, errors.New("invalid relay device grants")
	}
	return proof.Grants, nil
}

func validGrants(grants []hostauth.RelayGrant) bool {
	if len(grants) > maxPairedDevices {
		return false
	}
	for _, grant := range grants {
		digest, ok := strings.CutPrefix(grant.TokenHash, "sha256:")
		if !ok || !validDigest(digest) || !hostauth.Allows(grant.Scope, hostauth.Read) {
			return false
		}
	}
	return true
}

func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
