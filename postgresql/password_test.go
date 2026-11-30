package postgresql

import (
	"encoding/base64"
	"strings"
	"testing"
)

// Made by PostgreSQL 17 for the same password and salt:
// SET password_encryption = 'scram-sha-256';
// CREATE ROLE r LOGIN PASSWORD 'p@ssw0rd_Example-1';
const postgresVerifier = "SCRAM-SHA-256$4096:mKo5XNkHk89Iw/rrYFz8aQ==$" +
	"R7Ju6pwk+5D8DJOGTC3PVNXqDYoGUVRQoicAAs1hfk8=:dL8V0BCDh4PJVVNOV0kDeq+MT5vHyXTbgsP68NqJYIo="

func TestScramSHA256Verifier(t *testing.T) {
	salt, err := base64.StdEncoding.DecodeString("mKo5XNkHk89Iw/rrYFz8aQ==")
	if err != nil {
		t.Fatal(err)
	}
	got, err := scramSHA256Verifier("p@ssw0rd_Example-1", salt, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if got != postgresVerifier {
		t.Errorf("verifier\n%s\nexpected (PostgreSQL)\n%s", got, postgresVerifier)
	}
}

func TestShouldHashPassword(t *testing.T) {
	cases := map[string]bool{
		"":                               false,
		"plain_Password-1 with spaces":   true,
		"md5" + strings.Repeat("a1", 16): false, // already an MD5 hash
		"md5-not-a-hash":                 true,
		postgresVerifier:                 false, // already a verifier
		"pässwörd":                       false, // SASLprep left to PostgreSQL
		"tab\tinside":                    false,
	}
	for password, expected := range cases {
		if got := shouldHashPassword(password); got != expected {
			t.Errorf("shouldHashPassword(%q) = %v, expected %v", password, got, expected)
		}
	}
}
