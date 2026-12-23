package server

import (
	"math"
	"testing"

	"github.com/nebari-dev/skillsctl/internal/skillpkg"
)

func TestMaxRequestBytes(t *testing.T) {
	tests := []struct {
		name         string
		packed, file int64
		want         int
	}{
		{name: "packed limit is larger", packed: 300, file: 30, want: 400 + 1<<20},
		{name: "file limit is larger", packed: 30, file: 300, want: 400 + 1<<20},
		{name: "packed unlimited", packed: 0, file: 300, want: 0},
		{name: "file unlimited", packed: 300, file: 0, want: 0},
		{name: "negative means unlimited", packed: -1, file: 300, want: 0},
		{name: "huge limit is still a limit", packed: math.MaxInt64, file: 1, want: math.MaxInt32},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := maxRequestBytes(skillpkg.Limits{MaxPackedBytes: tt.packed, MaxFileBytes: tt.file}); got != tt.want {
				t.Errorf("got %d, want %d", got, tt.want)
			}
		})
	}
}
