package skillpkg

import "testing"

func TestDefaultLimits(t *testing.T) {
	l := DefaultLimits()
	if l.MaxPackedBytes != 5*1024*1024 {
		t.Errorf("MaxPackedBytes = %d, want %d", l.MaxPackedBytes, 5*1024*1024)
	}
	if l.MaxTotalBytes != 20*1024*1024 {
		t.Errorf("MaxTotalBytes = %d, want %d", l.MaxTotalBytes, 20*1024*1024)
	}
	if l.MaxFiles != 100 {
		t.Errorf("MaxFiles = %d, want 100", l.MaxFiles)
	}
	if l.MaxFileBytes != 1024*1024 {
		t.Errorf("MaxFileBytes = %d, want %d", l.MaxFileBytes, 1024*1024)
	}
}

func TestLimitsClamp(t *testing.T) {
	raised := Limits{MaxPackedBytes: 6 << 20, MaxTotalBytes: 30 << 20, MaxFiles: 200, MaxFileBytes: 2 << 20}
	tests := []struct {
		name string
		in   Limits
		want Limits
	}{
		{"defaults are kept", DefaultLimits(), DefaultLimits()},
		{"raised limits are kept", raised, raised},
		{"unlimited", Limits{}, ceilings},
		{"negative", Limits{-1, -1, -1, -1}, ceilings},
		{"above the ceilings", Limits{1 << 60, 1 << 60, 1 << 30, 1 << 60}, ceilings},
		{"each limit on its own", Limits{MaxFiles: 5}, Limits{ceilings.MaxPackedBytes, ceilings.MaxTotalBytes, 5, ceilings.MaxFileBytes}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.in.Clamp(); got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
