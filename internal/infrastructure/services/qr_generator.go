package services

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"

	"github.com/google/uuid"
)

// QRGenerator makes deterministic, unforgeable QR tokens. Only the hash is
// stored, but the token can be recomputed for the ticket's owner.
type QRGenerator struct {
	secret []byte
}

func NewQRGenerator(secret string) *QRGenerator {
	return &QRGenerator{secret: []byte("qr:" + secret)}
}

// Token returns "<ticket id>.<signature>".
func (g *QRGenerator) Token(ticketID uuid.UUID) string {
	id := ticketID.String()
	mac := hmac.New(sha256.New, g.secret)
	mac.Write([]byte(id))
	return id + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// Hash is what we store in the database.
func (g *QRGenerator) Hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
