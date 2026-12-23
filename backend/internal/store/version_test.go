package store_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/nebari-dev/skillsctl/backend/internal/store"
	skillsctlv1 "github.com/nebari-dev/skillsctl/gen/go/skillsctl/v1"
)

func TestCheckNewVersion(t *testing.T) {
	tests := []struct {
		name, version, existing string
		want                    string // in the error, empty: no error
	}{
		{name: "new", version: "1.1.0", existing: "1.0.0"},
		{name: "same", version: "1.0.0", existing: "1.0.0", want: "version 1.0.0 of demo"},
		{name: "other spelling", version: "v1.0.0", existing: "1.0.0", want: "demo@1.0.0, and v1.0.0 is the same version"},
		{name: "same after another spelling", version: "1.0.0", existing: "1.0.0+x 1.0.0", want: "version 1.0.0 of demo"},
		// Unstamped servers seed their skill with such versions.
		{name: "not semantic versions", version: "sha-abc", existing: "main"},
		{name: "same, not a semantic version", version: "main", existing: "main", want: "version main of demo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var existing []*skillsctlv1.SkillVersion
			for v := range strings.FieldsSeq(tt.existing) {
				existing = append(existing, &skillsctlv1.SkillVersion{Version: v})
			}
			err := store.CheckNewVersion("demo", tt.version, existing)
			if tt.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if !errors.Is(err, store.ErrAlreadyExists) || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
		})
	}
}
