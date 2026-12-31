package fdtopology

import "testing"

func TestParseRDMAPortState(t *testing.T) {
	tests := []struct {
		name   string
		raw    string
		want   string
		wantOK bool
	}{
		{name: "mellanox active", raw: "4: ACTIVE\n", want: "ACTIVE", wantOK: true},
		{name: "mellanox down", raw: "1: DOWN", want: "DOWN", wantOK: true},
		{name: "bare token", raw: "ACTIVE", want: "ACTIVE", wantOK: true},
		// Broadcom bnxt_re reports bare IB port-state codes.
		{name: "broadcom down", raw: "1\n", want: "DOWN", wantOK: true},
		{name: "broadcom active", raw: "4", want: "ACTIVE", wantOK: true},
		{name: "broadcom init", raw: "2", want: "INIT", wantOK: true},
		{name: "broadcom armed", raw: "3", want: "ARMED", wantOK: true},
		{name: "broadcom nop", raw: "0", want: "NOP", wantOK: true},
		{name: "unknown code", raw: "9", want: "", wantOK: false},
		{name: "empty", raw: "   ", want: "", wantOK: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseRDMAPortState(tt.raw)
			if ok != tt.wantOK {
				t.Fatalf("ok=%v, want %v", ok, tt.wantOK)
			}
			if got != tt.want {
				t.Fatalf("state=%q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseRDMAPortRateMbps(t *testing.T) {
	tests := []struct {
		name   string
		raw    string
		want   int32
		wantOK bool
	}{
		{name: "100 gb/sec", raw: "100 Gb/sec\n", want: 100000, wantOK: true},
		{name: "with 4x hdr", raw: "200 Gb/sec (4X HDR)\n", want: 200000, wantOK: true},
		{name: "with 4x edr", raw: "100 Gb/sec (4X EDR)", want: 100000, wantOK: true},
		{name: "with 4x qdr", raw: "40 Gb/sec (4X QDR)", want: 40000, wantOK: true},
		{name: "with 1x edr", raw: "25 Gb/sec (1X EDR)\n", want: 25000, wantOK: true},
		// Broadcom bnxt_re writes a bare Gb/sec integer without unit/suffix.
		{name: "broadcom bare 100", raw: "100\n", want: 100000, wantOK: true},
		{name: "broadcom bare 200", raw: "200", want: 200000, wantOK: true},
		{name: "already mbps", raw: "100000 Mb/sec", want: 100000, wantOK: true},
		{name: "empty", raw: "", want: 0, wantOK: false},
		{name: "invalid", raw: "fast", want: 0, wantOK: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseRDMAPortRateMbps(tt.raw)
			if ok != tt.wantOK {
				t.Fatalf("ok=%v, want %v", ok, tt.wantOK)
			}
			if got != tt.want {
				t.Fatalf("rate=%d, want %d", got, tt.want)
			}
		})
	}
}
