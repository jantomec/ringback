package main

// WebAuthn, as much as a passkey sign-in to the portal needs (W3C Web Authentication, Level
// 3, §7.1 and §7.2), checked with Go's own crypto rather than a WebAuthn library ("Security"
// in docs/design.md).
//
// What is checked:
// - The client data: its type, the challenge the hub gave, the exact origin, not cross-origin.
// - The authenticator data: the RP ID's hash, user presence and user verification (Face ID,
//   Touch ID or the device's code) both required.
// - Registration: the attested credential's ID equals the one the browser reports; its key is
//   ES256 (P-256) or EdDSA (Ed25519). The attestation statement isn't verified: the hub asks
//   for none and trusts no authenticator model over another.
// - Sign-in: the signature over the authenticator data and the client data's hash, with the
//   registered key; the signature counter, when the authenticator keeps one, must move on.

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
)

const (
	coseES256 = -7
	coseEdDSA = -8

	flagUP = 0x01 // user present
	flagUV = 0x04 // user verified
	flagAT = 0x40 // attested credential data follows
)

// webauthnExpect is what the hub expects of a ceremony it started.
type webauthnExpect struct {
	challenge []byte
	origin    string // "https://ringback.example.dev:8787", exactly
	rpID      string // the origin's host
}

// passkeyKey is a passkey's public key, as registered.
type passkeyKey struct {
	ID    []byte
	Alg   int
	Key   []byte // ES256: the uncompressed point (65 bytes); EdDSA: the 32-byte key
	Count uint32
}

func b64url(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func unb64url(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }

func checkClientData(raw []byte, kind string, e webauthnExpect) error {
	var cd struct {
		Type        string `json:"type"`
		Challenge   string `json:"challenge"`
		Origin      string `json:"origin"`
		CrossOrigin bool   `json:"crossOrigin"`
	}
	if err := json.Unmarshal(raw, &cd); err != nil {
		return errors.New("client data isn't JSON")
	}
	challenge, err := unb64url(cd.Challenge)
	switch {
	case cd.Type != kind:
		return fmt.Errorf("client data is %q, not %q", cd.Type, kind)
	case err != nil || len(e.challenge) == 0 || subtle.ConstantTimeCompare(challenge, e.challenge) != 1:
		return errors.New("not the challenge the hub gave")
	case cd.Origin != e.origin:
		return fmt.Errorf("from %q, not %q", cd.Origin, e.origin)
	case cd.CrossOrigin:
		return errors.New("cross-origin")
	}
	return nil
}

// checkAuthData checks the RP ID's hash and the user's presence and verification; it returns
// the flags and the signature counter.
func checkAuthData(data []byte, e webauthnExpect) (byte, uint32, error) {
	if len(data) < 37 {
		return 0, 0, errors.New("authenticator data too short")
	}
	rp := sha256.Sum256([]byte(e.rpID))
	if subtle.ConstantTimeCompare(data[:32], rp[:]) != 1 {
		return 0, 0, errors.New("for another site")
	}
	flags := data[32]
	if flags&flagUP == 0 || flags&flagUV == 0 {
		return 0, 0, errors.New("without the user present and verified")
	}
	return flags, binary.BigEndian.Uint32(data[33:37]), nil
}

// verifyRegistration checks a new passkey (navigator.credentials.create's answer) and gives
// its key.
func verifyRegistration(clientData, attestationObject, id []byte, e webauthnExpect) (passkeyKey, error) {
	if err := checkClientData(clientData, "webauthn.create", e); err != nil {
		return passkeyKey{}, err
	}
	value, _, err := cborDecode(attestationObject)
	if err != nil {
		return passkeyKey{}, fmt.Errorf("attestation object: %w", err)
	}
	object, _ := value.(map[any]any)
	authData, _ := object["authData"].([]byte)
	flags, count, err := checkAuthData(authData, e)
	if err != nil {
		return passkeyKey{}, err
	}
	if flags&flagAT == 0 || len(authData) < 37+16+2 {
		return passkeyKey{}, errors.New("no credential in it")
	}
	rest := authData[37+16:] // after the AAGUID
	n := int(binary.BigEndian.Uint16(rest))
	if len(rest) < 2+n {
		return passkeyKey{}, errors.New("credential ID cut short")
	}
	credential := rest[2 : 2+n]
	if subtle.ConstantTimeCompare(credential, id) != 1 {
		return passkeyKey{}, errors.New("not the credential the browser named")
	}
	cose, _, err := cborDecode(rest[2+n:])
	if err != nil {
		return passkeyKey{}, fmt.Errorf("its key: %w", err)
	}
	alg, key, err := coseKey(cose)
	if err != nil {
		return passkeyKey{}, err
	}
	return passkeyKey{ID: credential, Alg: alg, Key: key, Count: count}, nil
}

// coseKey reads a COSE public key: ES256 on P-256, or EdDSA on Ed25519.
func coseKey(value any) (int, []byte, error) {
	m, _ := value.(map[any]any)
	num := func(k int64) int64 { n, _ := m[k].(int64); return n }
	bytes := func(k int64) []byte { b, _ := m[k].([]byte); return b }
	switch {
	case num(3) == coseES256 && num(1) == 2 && num(-1) == 1:
		x, y := bytes(-2), bytes(-3)
		if len(x) != 32 || len(y) != 32 {
			return 0, nil, errors.New("not a P-256 point")
		}
		point := append(append([]byte{4}, x...), y...)
		if _, err := ecdh.P256().NewPublicKey(point); err != nil {
			return 0, nil, errors.New("not on P-256")
		}
		return coseES256, point, nil
	case num(3) == coseEdDSA && num(1) == 1 && num(-1) == 6:
		x := bytes(-2)
		if len(x) != ed25519.PublicKeySize {
			return 0, nil, errors.New("not an Ed25519 key")
		}
		return coseEdDSA, x, nil
	}
	return 0, nil, errors.New("a key the hub doesn't take: only ES256 and EdDSA")
}

// verifyAssertion checks a sign-in (navigator.credentials.get's answer) with the passkey's
// key, and gives its new signature counter.
func verifyAssertion(clientData, authData, signature []byte, key passkeyKey, e webauthnExpect) (uint32, error) {
	if err := checkClientData(clientData, "webauthn.get", e); err != nil {
		return 0, err
	}
	_, count, err := checkAuthData(authData, e)
	if err != nil {
		return 0, err
	}
	hash := sha256.Sum256(clientData)
	signed := append(append([]byte{}, authData...), hash[:]...)
	switch key.Alg {
	case coseES256:
		public, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), key.Key)
		if err != nil {
			return 0, errors.New("a stored key that isn't a point")
		}
		digest := sha256.Sum256(signed)
		if !ecdsa.VerifyASN1(public, digest[:], signature) {
			return 0, errors.New("the signature doesn't match")
		}
	case coseEdDSA:
		if !ed25519.Verify(ed25519.PublicKey(key.Key), signed, signature) {
			return 0, errors.New("the signature doesn't match")
		}
	default:
		return 0, errors.New("a stored key of another kind")
	}
	// A synced passkey keeps no counter (always 0); one that does must move forward.
	if (count != 0 || key.Count != 0) && count <= key.Count {
		return 0, errors.New("its counter went back: a copy of the passkey?")
	}
	return count, nil
}

// cborDecode reads one CBOR item (RFC 8949) of the kinds WebAuthn uses: integers, byte and
// text strings, arrays, maps, and the simple values; not indefinite lengths, tags or floats.
// It returns the item and the bytes it took.
func cborDecode(b []byte) (any, int, error) {
	if len(b) == 0 {
		return nil, 0, errors.New("CBOR: nothing to read")
	}
	major, info := b[0]>>5, b[0]&0x1f
	n, used := uint64(info), 1
	switch {
	case info < 24:
	case info >= 24 && info <= 27:
		size := 1 << (info - 24)
		if len(b) < 1+size {
			return nil, 0, errors.New("CBOR: cut short")
		}
		n = 0
		for _, c := range b[1 : 1+size] {
			n = n<<8 | uint64(c)
		}
		used += size
	default:
		return nil, 0, errors.New("CBOR: indefinite lengths aren't taken")
	}
	length := func() (int, error) {
		if n > uint64(len(b)-used) {
			return 0, errors.New("CBOR: cut short")
		}
		return int(n), nil
	}
	switch major {
	case 0:
		if n > 1<<62 {
			return nil, 0, errors.New("CBOR: integer too large")
		}
		return int64(n), used, nil
	case 1:
		if n > 1<<62 {
			return nil, 0, errors.New("CBOR: integer too large")
		}
		return -1 - int64(n), used, nil
	case 2, 3:
		l, err := length()
		if err != nil {
			return nil, 0, err
		}
		data := append([]byte{}, b[used:used+l]...)
		if major == 3 {
			return string(data), used + l, nil
		}
		return data, used + l, nil
	case 4, 5:
		if n > uint64(len(b)) {
			return nil, 0, errors.New("CBOR: cut short")
		}
		var items []any
		pairs := map[any]any{}
		for i := uint64(0); i < n; i++ {
			k, k1, err := cborDecode(b[used:])
			if err != nil {
				return nil, 0, err
			}
			used += k1
			if major == 4 {
				items = append(items, k)
				continue
			}
			v, v1, err := cborDecode(b[used:])
			if err != nil {
				return nil, 0, err
			}
			used += v1
			switch k.(type) {
			case int64, string:
				pairs[k] = v
			default:
				return nil, 0, errors.New("CBOR: a map key that isn't a number or text")
			}
		}
		if major == 4 {
			return items, used, nil
		}
		return pairs, used, nil
	case 7:
		switch info {
		case 20:
			return false, used, nil
		case 21:
			return true, used, nil
		case 22, 23:
			return nil, used, nil
		}
	}
	return nil, 0, fmt.Errorf("CBOR: a kind of item the hub doesn't take (%d/%d)", major, info)
}
