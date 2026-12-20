package main

import (
	"crypto/subtle"
	"fmt"
	"os"

	"github.com/xuufaa/huiyin/internal/security"
	"golang.org/x/term"
)

func runHashAdminPassword(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("hash-admin-password does not accept arguments")
	}
	stdin := int(os.Stdin.Fd())
	if !term.IsTerminal(stdin) {
		return fmt.Errorf("hash-admin-password requires an interactive terminal")
	}

	fmt.Fprint(os.Stderr, "New web admin password (16+ characters): ")
	password, err := term.ReadPassword(stdin)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return fmt.Errorf("read admin password: %w", err)
	}
	defer clear(password)

	fmt.Fprint(os.Stderr, "Confirm web admin password: ")
	confirmation, err := term.ReadPassword(stdin)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return fmt.Errorf("read admin password confirmation: %w", err)
	}
	defer clear(confirmation)
	if subtle.ConstantTimeCompare(password, confirmation) != 1 {
		return fmt.Errorf("admin passwords do not match")
	}

	hash, err := security.HashAdminPassword(string(password))
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(os.Stdout, hash)
	if err != nil {
		return fmt.Errorf("write admin password hash: %w", err)
	}
	return nil
}
