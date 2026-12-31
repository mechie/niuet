package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

var b64 = base64.RawURLEncoding

// mostText is how long what's sent can be: with the rest of the body, the
// 4096 bytes that every service takes.
const mostText = 4096 - headerSize - 1 - 16

const (
	pointSize  = 65 // of a P-256 public key, uncompressed
	headerSize = 16 + 4 + 1 + pointSize
)

// encrypt writes text so that only the browser that made the public key
// and the secret can read it (RFC 8291, in RFC 8188's aes128gcm).
func encrypt(text, public, secret []byte) ([]byte, error) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	return seal(text, public, secret, salt, key)
}

func seal(text, public, secret, salt []byte, key *ecdh.PrivateKey) ([]byte, error) {
	if len(text) > mostText {
		return nil, errors.New("push: too long to send")
	}
	theirs, err := ecdh.P256().NewPublicKey(public)
	if err != nil {
		return nil, err
	}
	shared, err := key.ECDH(theirs)
	if err != nil {
		return nil, err
	}
	ours := key.PublicKey().Bytes()
	derive := func(secret, salt []byte, info string, n int) []byte {
		k, e := hkdf.Key(sha256.New, secret, salt, info, n)
		err = errors.Join(err, e)
		return k
	}
	ikm := derive(shared, secret, "WebPush: info\x00"+string(public)+string(ours), 32)
	cek := derive(ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce := derive(ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	head := binary.BigEndian.AppendUint32(slices.Clone(salt), 4096) // the size of a record: there's one
	head = append(append(head, pointSize), ours...)
	return gcm.Seal(head, nonce, append(slices.Clone(text), 2), nil), nil // 2: it's the last
}

// signed is a token that says to the service at audience who's sending, and
// how to reach them (RFC 8292).
func signed(key *ecdsa.PrivateKey, audience string, until time.Time) (string, error) {
	claims, err := json.Marshal(map[string]any{"aud": audience, "exp": until.Unix(), "sub": "https://github.com/mechie/niuet"})
	if err != nil {
		return "", err
	}
	text := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(text))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return text + "." + b64.EncodeToString(sig), nil
}
