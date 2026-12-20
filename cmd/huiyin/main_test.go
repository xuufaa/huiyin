package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xuufaa/huiyin/internal/store"
)

func TestMigrateAndBackupCommands(t *testing.T) {
	directory := t.TempDir()
	databasePath := filepath.Join(directory, "huiyin.db")
	backupPath := filepath.Join(directory, "backup.db")
	t.Setenv("HUIYIN_DB_PATH", databasePath)
	t.Setenv("HUIYIN_CHANNELS", "default=默认")

	if err := runMigrate(); err != nil {
		t.Fatal(err)
	}
	database, err := store.Open(context.Background(), databasePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.CreateSubmission(context.Background(), store.Submission{
		ID:             "M20261220-123456",
		CredentialHash: "must-not-be-exported",
		ChannelID:      "default",
		Nickname:       "访客",
		Title:          "问题",
		Email:          "guest@example.test",
		ReplyRequested: true,
		Body:           "初始留言",
		CreatedAt:      time.Now().UTC(),
		Recipients:     []int64{1234},
	}); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if err := runBackup([]string{"--output", backupPath}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(backupPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("backup permissions = %o, want 600", info.Mode().Perm())
	}
	if err := runBackup([]string{"--output", backupPath}); err == nil {
		t.Fatal("backup command overwrote an existing backup")
	}

	exportPath := filepath.Join(directory, "export.json")
	if err := runExport([]string{"--format", "json", "--output", exportPath}); err != nil {
		t.Fatal(err)
	}
	exportInfo, err := os.Stat(exportPath)
	if err != nil {
		t.Fatal(err)
	}
	if exportInfo.Mode().Perm() != 0600 {
		t.Fatalf("export permissions = %o, want 600", exportInfo.Mode().Perm())
	}
	exportData, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(exportData), "初始留言") ||
		!strings.Contains(string(exportData), "guest@example.test") ||
		strings.Contains(string(exportData), "must-not-be-exported") ||
		strings.Contains(string(exportData), "credential_hash") {
		t.Fatalf("unexpected JSON export contents: %s", exportData)
	}
	if err := runExport([]string{"--format", "invalid", "--output", filepath.Join(directory, "invalid")}); err == nil {
		t.Fatal("export command accepted an unsupported format")
	}
}
