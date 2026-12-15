package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const issuer = "esimproduct"

type accessClaims struct {
	SessionID string `json:"sid"`
	jwt.RegisteredClaims
}

// signAccessToken issues a short-lived HS256 JWT bound to a session.
func signAccessToken(secret []byte, userID, sessionID uuid.UUID, ttl time.Duration, now time.Time) (string, error) {
	c := accessClaims{
		SessionID: sessionID.String(),
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: issuer, Subject: userID.String(),
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(secret)
}

// parseAccessToken validates signature, issuer and expiry and returns user and session ids.
func parseAccessToken(secret []byte, token string) (userID, sessionID uuid.UUID, err error) {
	var c accessClaims
	_, err = jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(issuer), jwt.WithExpirationRequired())
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if userID, err = uuid.Parse(c.Subject); err != nil {
		return uuid.Nil, uuid.Nil, errors.New("bad subject")
	}
	if sessionID, err = uuid.Parse(c.SessionID); err != nil {
		return uuid.Nil, uuid.Nil, errors.New("bad session id")
	}
	return userID, sessionID, nil
}

// randomToken returns n random bytes, base64url-encoded.
func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken returns the hex SHA-256 of a high-entropy token (refresh tokens, API keys).
func HashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// NewAPIKey generates a new API key and returns (plaintext, displayPrefix, hash).
func NewAPIKey() (key, prefix, hash string, err error) {
	t, err := randomToken(32)
	if err != nil {
		return "", "", "", err
	}
	key = "esk_" + t
	return key, key[:8], HashToken(key), nil
}
