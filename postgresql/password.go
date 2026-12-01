package postgresql

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
)

// The SCRAM-SHA-256 verifier PostgreSQL itself makes (src/common/scram-common.c).
const (
	scramIterations = 4096
	scramSaltLength = 16
	scramKeyLength  = sha256.Size
	scramPrefix     = "SCRAM-SHA-256$"
)

// passwordForSQL returns what goes into `PASSWORD '...'` of CREATE/ALTER ROLE:
// the SCRAM-SHA-256 verifier when the server stores those, so that statement
// logs do not hold the password (cyrilgdn/terraform-provider-postgresql#155).
// Hashes, MD5 servers and non-ASCII passwords (SASLprep) get the password.
func passwordForSQL(db QueryAble, password string) (string, error) {
	if !shouldHashPassword(password) {
		return password, nil
	}

	var encryption string
	if err := db.QueryRow("SELECT current_setting('password_encryption')").Scan(&encryption); err != nil {
		return "", fmt.Errorf("could not read password_encryption: %w", err)
	}
	if encryption != "scram-sha-256" {
		return password, nil
	}

	salt := make([]byte, scramSaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("could not generate a salt: %w", err)
	}
	return scramSHA256Verifier(password, salt, scramIterations)
}

// shouldHashPassword tells whether password may be turned into a verifier here.
func shouldHashPassword(password string) bool {
	if password == "" || strings.HasPrefix(password, scramPrefix) || isMD5Hash(password) {
		return false
	}
	for _, c := range password {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

// isMD5Hash recognizes a password PostgreSQL would take as an MD5 hash.
func isMD5Hash(password string) bool {
	if len(password) != 35 || !strings.HasPrefix(password, "md5") {
		return false
	}
	for _, c := range password[3:] {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

// scramSHA256Verifier computes the verifier PostgreSQL stores in pg_authid:
// SCRAM-SHA-256$<iterations>:<salt>$<StoredKey>:<ServerKey> (RFC 5802/7677).
func scramSHA256Verifier(password string, salt []byte, iterations int) (string, error) {
	salted, err := pbkdf2.Key(sha256.New, password, salt, iterations, scramKeyLength)
	if err != nil {
		return "", fmt.Errorf("could not derive the SCRAM key: %w", err)
	}

	clientKey := hmacSHA256(salted, "Client Key")
	storedKey := sha256.Sum256(clientKey)
	serverKey := hmacSHA256(salted, "Server Key")

	encode := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("%s%d:%s$%s:%s",
		scramPrefix, iterations, encode(salt), encode(storedKey[:]), encode(serverKey),
	), nil
}

func hmacSHA256(key []byte, message string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(message))
	return mac.Sum(nil)
}
