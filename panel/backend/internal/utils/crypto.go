package utils

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
)

// Backup encryption: AES-256-GCM, key = SHA-256(PANEL_ENC_KEY).
// File format: magic "MTPENC1\n" + 12-byte nonce + ciphertext.

var encMagic = []byte("MTPENC1\n")

func deriveKey(passphrase string) []byte {
	h := sha256.Sum256([]byte(passphrase))
	return h[:]
}

func EncryptBackup(plaintext []byte, passphrase string) ([]byte, error) {
	if passphrase == "" {
		return nil, errors.New("PANEL_ENC_KEY is not set")
	}
	block, err := aes.NewCipher(deriveKey(passphrase))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	out := append([]byte{}, encMagic...)
	out = append(out, nonce...)
	out = gcm.Seal(out, nonce, plaintext, nil)
	return out, nil
}

func DecryptBackup(data []byte, passphrase string) ([]byte, error) {
	if passphrase == "" {
		return nil, errors.New("PANEL_ENC_KEY is not set; cannot decrypt backup")
	}
	if len(data) < len(encMagic)+12 || string(data[:len(encMagic)]) != string(encMagic) {
		return nil, errors.New("not an encrypted MTProxy backup (bad magic)")
	}
	block, err := aes.NewCipher(deriveKey(passphrase))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	rest := data[len(encMagic):]
	nonce, ct := rest[:gcm.NonceSize()], rest[gcm.NonceSize():]
	return gcm.Open(nil, nonce, ct, nil)
}

func IsEncryptedBackup(data []byte) bool {
	return len(data) >= len(encMagic) && string(data[:len(encMagic)]) == string(encMagic)
}
