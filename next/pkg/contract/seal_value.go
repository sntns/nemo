package contract

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
)

// SealValue encrypts a value with AES-256-GCM. The associated data is not in
// the result, but OpenValue needs the same. The result is the nonce and the
// ciphertext in base64.
func SealValue(key, plaintext, associatedData []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	// Seal appends the ciphertext to the nonce.
	sealedData := aead.Seal(nonce, nonce, plaintext, associatedData)
	return base64.StdEncoding.EncodeToString(sealedData), nil
}

// OpenValue decrypts what SealValue returned. It returns an error if the key or
// the associated data is different, or if the value was changed.
func OpenValue(key []byte, sealedValue string, associatedData []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	sealedData, err := base64.StdEncoding.DecodeString(sealedValue)
	if err != nil {
		return nil, errors.New("the encrypted value cannot be decrypted")
	}
	if len(sealedData) < aead.NonceSize() {
		return nil, errors.New("the encrypted value cannot be decrypted")
	}
	nonce := sealedData[:aead.NonceSize()]
	ciphertext := sealedData[aead.NonceSize():]
	plaintext, err := aead.Open(nil, nonce, ciphertext, associatedData)
	if err != nil {
		return nil, errors.New("the encrypted value cannot be decrypted")
	}
	return plaintext, nil
}
