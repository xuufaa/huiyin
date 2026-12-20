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
	salt := make([]byte, saltLength)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return "", fmt.Errorf("generate credential salt: %w", err)
	}
	hash := argon2.IDKey([]byte(credential), salt, argonIterations, argonMemory, argonParallelism, hashLength)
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
	parts := strings.Split(encoded, "$")
	if len(parts) != 5 || parts[0] != "argon2id" || parts[1] != "v=19" {
		return false, fmt.Errorf("invalid credential hash format")
	}

	var memory, iterations, parallelism uint32
	for _, parameter := range strings.Split(parts[2], ",") {
		key, value, ok := strings.Cut(parameter, "=")
		if !ok {
			return false, fmt.Errorf("invalid credential hash parameters")
		}
		n, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return false, fmt.Errorf("invalid credential hash parameters")
		}
		switch key {
		case "m":
			memory = uint32(n)
		case "t":
			iterations = uint32(n)
		case "p":
			parallelism = uint32(n)
		default:
			return false, fmt.Errorf("invalid credential hash parameters")
		}
	}
	if memory != argonMemory || iterations != argonIterations || parallelism != argonParallelism {
		return false, fmt.Errorf("unsupported credential hash parameters")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(salt) != saltLength {
		return false, fmt.Errorf("invalid credential hash salt")
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(expected) != hashLength {
		return false, fmt.Errorf("invalid credential hash value")
	}

	actual := argon2.IDKey([]byte(credential), salt, iterations, memory, uint8(parallelism), uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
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
