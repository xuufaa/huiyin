package security

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"io"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const credentialAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
const dummyCredentialHash = "argon2id$v=19$m=65536,t=3,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

const (
	credentialLength = 12
	saltLength       = 16
	hashLength       = 32
	argonMemory      = 64 * 1024
	argonIterations  = 3
	argonParallelism = 1
)

func GenerateCredential() (string, error) {
	var credential strings.Builder
	credential.Grow(credentialLength)
	max := big.NewInt(int64(len(credentialAlphabet)))
	for range credentialLength {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", fmt.Errorf("generate credential: %w", err)
		}
		credential.WriteByte(credentialAlphabet[n.Int64()])
	}
	return credential.String(), nil
}

func HashCredential(credential string) (string, error) {
	if !ValidCredential(credential) {
		return "", fmt.Errorf("credential must be 12 characters from the configured alphabet")
	}
	return hashArgon2id(credential)
}

func HashAdminPassword(password string) (string, error) {
	if !utf8.ValidString(password) || len(password) < 16 || len(password) > 1024 {
		return "", fmt.Errorf("admin password must be valid UTF-8 and 16-1024 bytes")
	}
	return hashArgon2id(password)
}

func hashArgon2id(value string) (string, error) {
	salt := make([]byte, saltLength)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	hash := argon2.IDKey([]byte(value), salt, argonIterations, argonMemory, argonParallelism, hashLength)
	encoded := fmt.Sprintf(
		"argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argonMemory,
		argonIterations,
		argonParallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	)
	return encoded, nil
}

func VerifyCredential(encoded, credential string) (bool, error) {
	if !ValidCredential(credential) {
		return false, nil
	}
	return verifyArgon2id(encoded, credential)
}

func VerifyAdminPassword(encoded, password string) (bool, error) {
	if !utf8.ValidString(password) || len(password) > 1024 {
		return false, nil
	}
	return verifyArgon2id(encoded, password)
}

func ValidateAdminPasswordHash(encoded string) error {
	_, _, err := parseArgon2idHash(encoded)
	return err
}

func verifyArgon2id(encoded, value string) (bool, error) {
	salt, expected, err := parseArgon2idHash(encoded)
	if err != nil {
		return false, err
	}
	actual := argon2.IDKey([]byte(value), salt, argonIterations, argonMemory, argonParallelism, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
}

func parseArgon2idHash(encoded string) ([]byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 5 || parts[0] != "argon2id" || parts[1] != "v=19" {
		return nil, nil, fmt.Errorf("invalid Argon2id hash format")
	}

	var memory, iterations, parallelism uint32
	for _, parameter := range strings.Split(parts[2], ",") {
		key, value, ok := strings.Cut(parameter, "=")
		if !ok {
			return nil, nil, fmt.Errorf("invalid Argon2id hash parameters")
		}
		n, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid Argon2id hash parameters")
		}
		switch key {
		case "m":
			memory = uint32(n)
		case "t":
			iterations = uint32(n)
		case "p":
			parallelism = uint32(n)
		default:
			return nil, nil, fmt.Errorf("invalid Argon2id hash parameters")
		}
	}
	if memory != argonMemory || iterations != argonIterations || parallelism != argonParallelism {
		return nil, nil, fmt.Errorf("unsupported Argon2id hash parameters")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(salt) != saltLength {
		return nil, nil, fmt.Errorf("invalid Argon2id hash salt")
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(expected) != hashLength {
		return nil, nil, fmt.Errorf("invalid Argon2id hash value")
	}
	return salt, expected, nil
}

func VerifyCredentialOrDummy(encoded, credential string) (bool, error) {
	if encoded == "" {
		encoded = dummyCredentialHash
	}
	return VerifyCredential(encoded, credential)
}

func ValidCredential(credential string) bool {
	if len(credential) != credentialLength {
		return false
	}
	for _, char := range credential {
		if !strings.ContainsRune(credentialAlphabet, char) {
			return false
		}
	}
	return true
}
