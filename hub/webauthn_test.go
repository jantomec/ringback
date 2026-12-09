package main

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

// testAuthenticator stands for a phone's passkey: it makes one, and signs in with it, as
// navigator.credentials does, with an ES256 or an EdDSA key and a counter of its own.
type testAuthenticator struct {
	id      []byte
	es256   *ecdsa.PrivateKey
	ed      ed25519.PrivateKey
	counter uint32
}

func newTestAuthenticator(t *testing.T, alg int) *testAuthenticator {
	a := &testAuthenticator{id: randomBytes(16)}
	if alg == coseES256 {
		a.es256, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	} else {
		_, a.ed, _ = ed25519.GenerateKey(rand.Reader)
	}
	return a
}

func clientDataFor(kind string, challenge []byte, origin string) []byte {
	data, _ := json.Marshal(map[string]any{"type": kind, "challenge": b64url(challenge), "origin": origin, "crossOrigin": false})
	return data
}

func authDataFor(rpID string, flags byte, counter uint32, attested []byte) []byte {
	rp := sha256.Sum256([]byte(rpID))
	data := append(rp[:], flags)
	data = binary.BigEndian.AppendUint32(data, counter)
	return append(data, attested...)
}

// create is the answer to navigator.credentials.create: its client data and attestation object.
func (a *testAuthenticator) create(challenge []byte, origin, rpID string) ([]byte, []byte) {
	var key map[any]any
	if a.es256 != nil {
		point, _ := a.es256.PublicKey.Bytes()
		key = map[any]any{int64(1): int64(2), int64(3): int64(coseES256), int64(-1): int64(1), int64(-2): point[1:33], int64(-3): point[33:]}
	} else {
		key = map[any]any{int64(1): int64(1), int64(3): int64(coseEdDSA), int64(-1): int64(6), int64(-2): []byte(a.ed.Public().(ed25519.PublicKey))}
	}
	attested := append(make([]byte, 16), byte(len(a.id)>>8), byte(len(a.id)))
	attested = append(append(attested, a.id...), cborEncode(key)...)
	auth := authDataFor(rpID, flagUP|flagUV|flagAT, a.counter, attested)
	object := cborEncode(map[any]any{"fmt": "none", "attStmt": map[any]any{}, "authData": auth})
	return clientDataFor("webauthn.create", challenge, origin), object
}

// get is the answer to navigator.credentials.get: its client data, authenticator data and
// signature.
func (a *testAuthenticator) get(challenge []byte, origin, rpID string) ([]byte, []byte, []byte) {
	if a.counter > 0 {
		a.counter++
	}
	client := clientDataFor("webauthn.get", challenge, origin)
	auth := authDataFor(rpID, flagUP|flagUV, a.counter, nil)
	hash := sha256.Sum256(client)
	signed := append(append([]byte{}, auth...), hash[:]...)
	if a.es256 != nil {
		digest := sha256.Sum256(signed)
		signature, _ := ecdsa.SignASN1(rand.Reader, a.es256, digest[:])
		return client, auth, signature
	}
	return client, auth, ed25519.Sign(a.ed, signed)
}

// cborEncode writes what the tests need: integers, byte and text strings, and maps (keys in a
// fixed order).
func cborEncode(v any) []byte {
	head := func(major byte, n uint64) []byte {
		switch {
		case n < 24:
			return []byte{major<<5 | byte(n)}
		case n < 256:
			return []byte{major<<5 | 24, byte(n)}
		default:
			return []byte{major<<5 | 25, byte(n >> 8), byte(n)}
		}
	}
	switch x := v.(type) {
	case int64:
		if x < 0 {
			return head(1, uint64(-1-x))
		}
		return head(0, uint64(x))
	case []byte:
		return append(head(2, uint64(len(x))), x...)
	case string:
		return append(head(3, uint64(len(x))), x...)
	case map[any]any:
		keys := make([]any, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return string(cborEncode(keys[i])) < string(cborEncode(keys[j])) })
		out := head(5, uint64(len(x)))
		for _, k := range keys {
			out = append(append(out, cborEncode(k)...), cborEncode(x[k])...)
		}
		return out
	}
	panic("cborEncode: a kind the tests don't use")
}

func TestPasskeys(t *testing.T) {
	const origin, rpID = "https://ringback.example.dev:8787", "ringback.example.dev"
	for _, alg := range []int{coseES256, coseEdDSA} {
		a := newTestAuthenticator(t, alg)
		challenge := randomBytes(32)
		e := webauthnExpect{challenge, origin, rpID}
		client, object := a.create(challenge, origin, rpID)
		key, err := verifyRegistration(client, object, a.id, e)
		if err != nil || key.Alg != alg {
			t.Fatalf("alg %d: registration: %v %v", alg, key.Alg, err)
		}
		if _, err := verifyRegistration(client, object, randomBytes(16), e); err == nil {
			t.Errorf("alg %d: a credential ID the browser didn't name was taken", alg)
		}

		challenge = randomBytes(32)
		e.challenge = challenge
		client, auth, signature := a.get(challenge, origin, rpID)
		if _, err := verifyAssertion(client, auth, signature, key, e); err != nil {
			t.Fatalf("alg %d: sign-in: %v", alg, err)
		}
		refusals := map[string]webauthnExpect{
			"another challenge": {randomBytes(32), origin, rpID},
			"another origin":    {challenge, "https://evil.example.dev:8787", rpID},
			"another site":      {challenge, origin, "evil.example.dev"},
		}
		for why, e := range refusals {
			if _, err := verifyAssertion(client, auth, signature, key, e); err == nil {
				t.Errorf("alg %d: %s was taken", alg, why)
			}
		}
		tampered := append([]byte{}, signature...)
		tampered[len(tampered)-1] ^= 1
		if _, err := verifyAssertion(client, auth, tampered, key, e); err == nil {
			t.Errorf("alg %d: a tampered signature was taken", alg)
		}
		unverified := append([]byte{}, auth...)
		unverified[32] &^= flagUV
		if _, err := verifyAssertion(client, unverified, signature, key, e); err == nil || !strings.Contains(err.Error(), "verified") {
			t.Errorf("alg %d: without user verification: %v", alg, err)
		}
	}

	// A passkey that keeps a counter: it must move forward.
	a := newTestAuthenticator(t, coseES256)
	a.counter = 5
	challenge := randomBytes(32)
	client, object := a.create(challenge, origin, rpID)
	key, err := verifyRegistration(client, object, a.id, webauthnExpect{challenge, origin, rpID})
	if err != nil || key.Count != 5 {
		t.Fatalf("with a counter: %d %v", key.Count, err)
	}
	client, auth, signature := a.get(challenge, origin, rpID)
	count, err := verifyAssertion(client, auth, signature, key, webauthnExpect{challenge, origin, rpID})
	if err != nil || count != 6 {
		t.Fatalf("the counter: %d %v", count, err)
	}
	key.Count = 9
	if _, err := verifyAssertion(client, auth, signature, key, webauthnExpect{challenge, origin, rpID}); err == nil {
		t.Error("a counter that went back was taken")
	}
}
