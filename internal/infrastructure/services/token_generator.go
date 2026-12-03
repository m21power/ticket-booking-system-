package services

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

type TokenGenerator struct{}

func NewTokenGenerator() *TokenGenerator { return &TokenGenerator{} }

// Generate returns a random 256-bit token, safe to put in a URL or JSON.
func (g *TokenGenerator) Generate() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Hash is what we store in the database.
func (g *TokenGenerator) Hash(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
