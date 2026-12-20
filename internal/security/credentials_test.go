package security

import (
	"strings"
	"testing"
)

func TestGenerateAndHashCredential(t *testing.T) {
	credential, err := GenerateCredential()
	if err != nil {
		t.Fatal(err)
	}
	if len(credential) != credentialLength {
		t.Fatalf("credential length = %d, want %d", len(credential), credentialLength)
	}
	for _, char := range credential {
		if !strings.ContainsRune(credentialAlphabet, char) {
			t.Fatalf("credential contains disallowed character %q", char)
		}
	}

	hash, err := HashCredential(credential)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(hash, credential) {
		t.Fatal("credential hash contains plaintext credential")
	}
	if ok, err := VerifyCredential(hash, credential); err != nil || !ok {
		t.Fatalf("VerifyCredential(valid) = %t, %v; want true, nil", ok, err)
	}
	if ok, err := VerifyCredential(hash, "AAAAAAAAAAA!"); err != nil || ok {
		t.Fatalf("VerifyCredential(invalid) = %t, %v; want false, nil", ok, err)
	}
	if _, err := HashCredential("short"); err == nil {
		t.Fatal("HashCredential accepted a credential with an invalid format")
	}
}

func TestGenerateConversationID(t *testing.T) {
	id, err := GenerateConversationID(testTime())
	if err != nil {
		t.Fatal(err)
	}
	if len(id) != len("M20261220-ABCDEFGH") || !strings.HasPrefix(id, "M20261220-") {
		t.Fatalf("unexpected conversation ID format %q", id)
	}
	for _, char := range id[len("M20261220-"):] {
		if !strings.ContainsRune(conversationIDAlphabet, char) {
			t.Fatalf("conversation ID contains ambiguous or unsupported character %q", char)
		}
	}
	if !ValidConversationID(id) {
		t.Fatalf("generated conversation ID %q was rejected", id)
	}
	for _, invalid := range []string{"", "M20260230-ABCDEFGH", "M20261220-ABCDEFG0", "M20261220-ABCDEFG"} {
		if ValidConversationID(invalid) {
			t.Fatalf("invalid conversation ID %q was accepted", invalid)
		}
	}
}

func TestMissingConversationCredentialUsesDummyHash(t *testing.T) {
	credential, err := GenerateCredential()
	if err != nil {
		t.Fatal(err)
	}
	if valid, err := VerifyCredentialOrDummy("", credential); err != nil || valid {
		t.Fatalf("dummy credential verification = %t, %v; want false, nil", valid, err)
	}
}

func TestAdminPasswordHashIsSaltedAndVerified(t *testing.T) {
	password := "a-long-admin-password"
	first, err := HashAdminPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	second, err := HashAdminPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("admin password hashes should use independent salts")
	}
	if err := ValidateAdminPasswordHash(first); err != nil {
		t.Fatalf("ValidateAdminPasswordHash() error = %v", err)
	}
	if ok, err := VerifyAdminPassword(first, password); err != nil || !ok {
		t.Fatalf("VerifyAdminPassword(valid) = %t, %v; want true, nil", ok, err)
	}
	if ok, err := VerifyAdminPassword(first, "a-different-admin-password"); err != nil || ok {
		t.Fatalf("VerifyAdminPassword(wrong) = %t, %v; want false, nil", ok, err)
	}
}

func TestAdminPasswordRequiresMinimumLengthAndValidHash(t *testing.T) {
	if _, err := HashAdminPassword("short-password"); err == nil {
		t.Fatal("HashAdminPassword accepted a password shorter than 16 bytes")
	}
	if err := ValidateAdminPasswordHash("not-an-argon2-hash"); err == nil {
		t.Fatal("ValidateAdminPasswordHash accepted an invalid hash")
	}
}
