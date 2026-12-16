package mobilevault

import (
	"crypto/aes"
	"crypto/cipher"
	"io"
)

type Vault struct{ aead cipher.AEAD }

// The first 32 bytes on the private pipe are binary. Leave subsequent JSON untouched.
func Start(in io.Reader) (*Vault, error) {
	var key [32]byte
	defer clear(key[:])
	if _, err := io.ReadFull(in, key[:]); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &Vault{aead}, nil
}

func (v *Vault) Crypt(owner string, data []byte, protect bool) ([]byte, error) {
	aad := []byte("WingDrive.android.v1:" + owner)
	if protect {
		return v.aead.Seal(nil, nil, data, aad), nil
	}
	return v.aead.Open(nil, nil, data, aad)
}
