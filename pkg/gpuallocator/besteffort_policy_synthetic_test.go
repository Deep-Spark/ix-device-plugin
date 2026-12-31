package gpuallocator

import (
	"fmt"
	"math"
	"os"
	"testing"
	"time"
)

func TestBestEffortAllocateSynthetic32DevicesFallbackByEstimate(t *testing.T) {
	devices := buildSyntheticDevices(32)
	required := []*Device{devices[0]}

	setBestEffortBudgetsForTest(t, 1, math.MaxInt64, 5*time.Second)

	start := time.Now()
	ids := NewBestEffortPolicy().Allocate(BestPolicyArgs{
		Available: devices,
		Required:  required,
		Size:      4,
	})
	elapsed := time.Since(start)

	if len(ids) != 4 {
		t.Fatalf("unexpected allocation size, got=%d want=4 ids=%v", len(ids), ids)
	}
	if !containsString(ids, devices[0].UUID) {
		t.Fatalf("required device %q not found in allocation: %v", devices[0].UUID, ids)
	}

	estimated := estimatePartitionCount(32, 4).String()
	t.Logf("synthetic 32-devices allocation completed in %s, estimated partitions=%s", elapsed, estimated)
}

func TestBestEffortAllocateSyntheticInterruptByEnumeratedBudget(t *testing.T) {
	devices := buildSyntheticDevices(20)
	required := []*Device{devices[1]}

	// Keep estimated-partition guard effectively disabled and force interruption
	// via enumerated partition budget to verify bounded execution.
	setBestEffortBudgetsForTest(t, math.MaxInt64, 1, 5*time.Second)

	start := time.Now()
	ids := NewBestEffortPolicy().Allocate(BestPolicyArgs{
		Available: devices,
		Required:  required,
		Size:      2,
	})
	elapsed := time.Since(start)

	if len(ids) != 2 {
		t.Fatalf("unexpected allocation size, got=%d want=2 ids=%v", len(ids), ids)
	}
	if !containsString(ids, devices[1].UUID) {
		t.Fatalf("required device %q not found in allocation: %v", devices[1].UUID, ids)
	}

	t.Logf("synthetic interrupted allocation completed in %s", elapsed)
}

func TestBestEffortAllocateSyntheticLegacyHangRepro(t *testing.T) {
	if os.Getenv("IX_REPRO_HANG") != "1" {
		t.Skip("set IX_REPRO_HANG=1 to run hang reproduction (intentional long-running path)")
	}

	devices := buildSyntheticDevices(32)

	// Disable all guards to reproduce legacy exhaustive behavior:
	// 32 devices with allocation size=4 has astronomical partition count.
	setBestEffortBudgetsForTest(t, math.MaxInt64, math.MaxInt64, 24*time.Hour)

	_ = NewBestEffortPolicy().Allocate(BestPolicyArgs{
		Available: devices,
		Required:  nil,
		Size:      4,
	})

	t.Fatalf("legacy hang repro unexpectedly finished; expected to be terminated by go test timeout")
}

func setBestEffortBudgetsForTest(t *testing.T, maxEstimated int64, maxEnumerated int64, timeout time.Duration) {
	t.Helper()
	oldEstimated := bestEffortMaxEstimatedPartitions
	oldEnumerated := bestEffortMaxEnumeratedPartitions
	oldTimeout := bestEffortSearchTimeout

	bestEffortMaxEstimatedPartitions = maxEstimated
	bestEffortMaxEnumeratedPartitions = maxEnumerated
	bestEffortSearchTimeout = timeout

	t.Cleanup(func() {
		bestEffortMaxEstimatedPartitions = oldEstimated
		bestEffortMaxEnumeratedPartitions = oldEnumerated
		bestEffortSearchTimeout = oldTimeout
	})
}

func buildSyntheticDevices(count int) []*Device {
	devices := make([]*Device, count)
	for i := 0; i < count; i++ {
		devices[i] = &Device{
			UUID:  fmt.Sprintf("synthetic-gpu-%02d", i),
			Links: make(map[string][]P2PLink),
		}
	}

	for i := 0; i < count; i++ {
		for j := i + 1; j < count; j++ {
			linkType := syntheticLinkType(i, j)
			devices[i].Links[devices[j].UUID] = []P2PLink{{GPU: devices[j], Type: linkType}}
			devices[j].Links[devices[i].UUID] = []P2PLink{{GPU: devices[i], Type: linkType}}
		}
	}
	return devices
}

func syntheticLinkType(i int, j int) P2PLinkType {
	if i/2 == j/2 {
		return P2PLinkSameBoard
	}
	if i/8 == j/8 {
		return P2PLinkSameCPU
	}
	return P2PLinkCrossCPU
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}
