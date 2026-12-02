package router

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// EnsureWireGuardKey returns the base64 public key for the X25519 private key in path,
// generating and saving a 0600 private key if the file does not exist yet.
func EnsureWireGuardKey(path string) (string, error) {
	var priv *ecdh.PrivateKey
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		raw, decodeErr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
		if decodeErr != nil || len(raw) != 32 {
			return "", fmt.Errorf("%s is not a WireGuard private key", path)
		}
		if priv, err = ecdh.X25519().NewPrivateKey(raw); err != nil {
			return "", err
		}
	case errors.Is(err, os.ErrNotExist):
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return "", err
			}
		}
		if priv, err = ecdh.X25519().GenerateKey(rand.Reader); err != nil {
			return "", err
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return "", err
		}
		_, werr := f.WriteString(base64.StdEncoding.EncodeToString(priv.Bytes()) + "\n")
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return "", werr
		}
	default:
		return "", err
	}
	return base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes()), nil
}
