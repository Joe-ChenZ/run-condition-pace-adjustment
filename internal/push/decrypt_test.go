package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"testing"

	"github.com/stretchr/testify/require"
)

// decrypt does what a phone does with a message (RFC 8291).
func decrypt(t *testing.T, key *ecdh.PrivateKey, auth string, body []byte) string {
	t.Helper()
	require.Greater(t, len(body), 86)
	salt, serverKey, text := body[:16], body[21:86], body[86:] // 16 to 20 are sizes
	public, err := ecdh.P256().NewPublicKey(serverKey)
	require.NoError(t, err)
	shared, err := key.ECDH(public)
	require.NoError(t, err)

	derive := func(secret, salt []byte, info string, size int) []byte {
		out, err := hkdf.Key(sha256.New, secret, salt, info, size)
		require.NoError(t, err)
		return out
	}
	info := "WebPush: info\x00" + string(key.PublicKey().Bytes()) + string(serverKey)
	secret := derive(shared, []byte(auth), info, 32)
	block, err := aes.NewCipher(derive(secret, salt, "Content-Encoding: aes128gcm\x00", 16))
	require.NoError(t, err)
	gcm, err := cipher.NewGCM(block)
	require.NoError(t, err)
	plain, err := gcm.Open(nil, derive(secret, salt, "Content-Encoding: nonce\x00", 12), text, nil)
	require.NoError(t, err)
	for len(plain) > 0 && plain[len(plain)-1] == 0 { // padding hides the length
		plain = plain[:len(plain)-1]
	}
	return string(plain[:len(plain)-1]) // the last byte marks the end
}
