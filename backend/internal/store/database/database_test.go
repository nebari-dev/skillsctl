package database

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	tests := []struct {
		name    string
		cfg     Config
		wantErr string
	}{
		{name: "sqlite", cfg: Config{SQLitePath: path}},
		{name: "schema without URL", cfg: Config{SQLitePath: path, Schema: "s"}, wantErr: "without a PostgreSQL URL"},
		{name: "prefix without URL", cfg: Config{SQLitePath: path, TablePrefix: "p_"}, wantErr: "without a PostgreSQL URL"},
		{name: "URL selects postgres", cfg: Config{SQLitePath: path, URL: "postgres://u:hunter2@localhost:notaport/db"}, wantErr: "parse postgres URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, err := Open(context.Background(), tt.cfg)
			if err == nil {
				_ = repo.Close()
			}
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("got error %v, want one containing %q", err, tt.wantErr)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Errorf("error contains the password: %v", err)
			}
		})
	}
}

func TestConfig_String(t *testing.T) {
	tests := []struct {
		cfg  Config
		want string
	}{
		{cfg: Config{SQLitePath: "x.db"}, want: "sqlite x.db"},
		{cfg: Config{SQLitePath: "x.db", URL: "postgres://u:hunter2@host/db"}, want: "postgres"},
	}
	for _, tt := range tests {
		if got := tt.cfg.String(); got != tt.want {
			t.Errorf("got %q, want %q", got, tt.want)
		}
	}
}
