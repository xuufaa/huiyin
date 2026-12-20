package security

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"time"
)

const conversationIDAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func GenerateConversationID(now time.Time) (string, error) {
	var suffix [8]byte
	limit := big.NewInt(int64(len(conversationIDAlphabet)))
	for index := range suffix {
		value, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", fmt.Errorf("generate conversation ID: %w", err)
		}
		suffix[index] = conversationIDAlphabet[value.Int64()]
	}
	return fmt.Sprintf("M%s-%s", now.UTC().Format("20060102"), string(suffix[:])), nil
}

func ValidConversationID(id string) bool {
	if len(id) != 18 || id[0] != 'M' || id[9] != '-' {
		return false
	}
	if _, err := time.Parse("20060102", id[1:9]); err != nil {
		return false
	}
	for _, char := range id[10:] {
		if !containsConversationIDChar(char) {
			return false
		}
	}
	return true
}

func containsConversationIDChar(char rune) bool {
	for _, allowed := range conversationIDAlphabet {
		if char == allowed {
			return true
		}
	}
	return false
}
