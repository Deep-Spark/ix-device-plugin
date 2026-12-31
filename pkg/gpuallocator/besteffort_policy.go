/*
Copyright (c) 2024, Shanghai Iluvatar CoreX Semiconductor Co., Ltd.
Copyright (c) NVIDIA CORPORATION. All Rights Reserved.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package gpuallocator

import (
	"fmt"
	"math/big"
	"os"
	"strconv"
	"time"

	"k8s.io/klog/v2"
)

type bestEffortPolicy struct{}
type BestPolicyArgs struct {
	PolicyArgs
	Available []*Device
	Required  []*Device
	Size      int
}

const (
	defaultBestEffortMaxEstimatedPartitions  int64 = 1000000
	defaultBestEffortMaxEnumeratedPartitions int64 = 200000
	defaultBestEffortTimeoutMs               int64 = 1000
)

var (
	bestEffortMaxEstimatedPartitions  = loadBestEffortInt64("IX_BESTEFFORT_MAX_ESTIMATED_PARTITIONS", defaultBestEffortMaxEstimatedPartitions)
	bestEffortMaxEnumeratedPartitions = loadBestEffortInt64("IX_BESTEFFORT_MAX_ENUMERATED_PARTITIONS", defaultBestEffortMaxEnumeratedPartitions)
	bestEffortSearchTimeout           = loadBestEffortDurationMs("IX_BESTEFFORT_TIMEOUT_MS", defaultBestEffortTimeoutMs)
)

// NewBestEffortPolicy creates a new BestEffortPolicy.
func NewBestEffortPolicy() Policy {
	return &bestEffortPolicy{}
}

func loadBestEffortInt64(name string, defaultValue int64) int64 {
	value := os.Getenv(name)
	if value == "" {
		return defaultValue
	}

	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed <= 0 {
		klog.Warningf("invalid %s=%q, fallback to default=%d", name, value, defaultValue)
		return defaultValue
	}

	return parsed
}

func loadBestEffortDurationMs(name string, defaultMs int64) time.Duration {
	return time.Duration(loadBestEffortInt64(name, defaultMs)) * time.Millisecond
}

func estimatePartitionCount(deviceCount int, size int) *big.Int {
	if size <= 0 || deviceCount < size {
		return big.NewInt(0)
	}

	padded := deviceCount
	for padded%size != 0 {
		padded++
	}

	groupCount := padded / size
	numerator := factorialBig(padded)
	sizeFactorial := factorialBig(size)

	denominator := new(big.Int).Exp(sizeFactorial, big.NewInt(int64(groupCount)), nil)
	denominator.Mul(denominator, factorialBig(groupCount))

	return numerator.Div(numerator, denominator)
}

func factorialBig(n int) *big.Int {
	result := big.NewInt(1)
	for i := 2; i <= n; i++ {
		result.Mul(result, big.NewInt(int64(i)))
	}
	return result
}

func greedyBestEffortAllocate(available []*Device, required []*Device, size int) []string {
	if size <= 0 || len(available) < size || len(required) > size {
		return []string{}
	}

	selected := []*Device{}
	for _, req := range required {
		if req == nil || !gpuSetContains(available, req) {
			return []string{}
		}
		if !gpuSetContains(selected, req) {
			selected = append(selected, req)
		}
	}

	if len(selected) > size {
		return []string{}
	}

	remaining := make([]*Device, 0, len(available))
	for _, dev := range available {
		if dev == nil || gpuSetContains(selected, dev) {
			continue
		}
		remaining = append(remaining, dev)
	}

	if len(selected) == 0 && size >= 2 && len(remaining) >= 2 {
		first, second := bestDevicePair(remaining)
		if first != nil && second != nil {
			selected = append(selected, first, second)
			remaining = removeDevice(remaining, first)
			remaining = removeDevice(remaining, second)
		}
	}

	for len(selected) < size {
		next := selectBestNextDevice(remaining, selected)
		if next == nil {
			return []string{}
		}
		selected = append(selected, next)
		remaining = removeDevice(remaining, next)
	}

	result := make([]string, 0, size)
	for _, dev := range selected[:size] {
		result = append(result, dev.UUID)
	}
	return result
}

func bestDevicePair(devices []*Device) (*Device, *Device) {
	if len(devices) < 2 {
		return nil, nil
	}

	var bestA, bestB *Device
	bestScore := 0
	for i := 0; i < len(devices)-1; i++ {
		for j := i + 1; j < len(devices); j++ {
			score := calculateGPUPairScore(devices[i], devices[j])
			if bestA == nil || score > bestScore {
				bestA = devices[i]
				bestB = devices[j]
				bestScore = score
			}
		}
	}
	return bestA, bestB
}

func selectBestNextDevice(pool []*Device, selected []*Device) *Device {
	if len(pool) == 0 {
		return nil
	}

	var best *Device
	bestScore := 0

	for _, candidate := range pool {
		score := 0
		if len(selected) == 0 {
			for _, peer := range pool {
				score += calculateGPUPairScore(candidate, peer)
			}
		} else {
			for _, chosen := range selected {
				score += calculateGPUPairScore(candidate, chosen)
			}
		}

		if best == nil || score > bestScore {
			best = candidate
			bestScore = score
		}
	}

	return best
}

func removeDevice(devices []*Device, target *Device) []*Device {
	result := make([]*Device, 0, len(devices))
	for _, dev := range devices {
		if dev != target {
			result = append(result, dev)
		}
	}
	return result
}

// Allocate finds the best set of 'size' GPUs to allocate from a list of
// available GPU devices and returns them. The algorithm is designed to
// ensure that a list of 'required' GPU devices is present in the final
// allocation.
//
// This algorithm considers all possible sets of GPUs of size 'size'.
// However, it does not settle for the greedy solution of looking for the
// single set of size 'size' with the highest score. Instead, it looks for a
// solution that maximizes the total score when dividing up all available
// GPUs on the node into sets of size 'size' and then summing their
// individual scores. It then returns the set of GPUs from that grouping
// with the highest individual score.
//
// Such a solution is necessary in the general case because of the
// non-hierarchical nature of the various links that influence the score
// calculated for each pair of GPUs.
func (p *bestEffortPolicy) Allocate(arg PolicyArgs) []string {
	bestArg, ok := (arg).(BestPolicyArgs)
	if !ok {
		return []string{}
	}
	available := bestArg.Available
	required := bestArg.Required
	size := bestArg.Size
	var ret []string
	if size <= 0 {
		return []string{}
	}

	if len(available) < size {
		return []string{}
	}

	if len(required) > size {
		return []string{}
	}

	if len(required) > len(available) {
		return []string{}
	}

	estimatedPartitions := estimatePartitionCount(len(available), size)
	if estimatedPartitions.Cmp(big.NewInt(bestEffortMaxEstimatedPartitions)) > 0 {
		klog.Warningf("bestEffort fallback to greedy: estimated partitions=%s exceeds threshold=%d (available=%d,size=%d)",
			estimatedPartitions.String(), bestEffortMaxEstimatedPartitions, len(available), size)
		return greedyBestEffortAllocate(available, required, size)
	}

	deadline := time.Now().Add(bestEffortSearchTimeout)
	evaluated := int64(0)
	shouldContinue := func() bool {
		if evaluated >= bestEffortMaxEnumeratedPartitions {
			return false
		}
		if time.Now().After(deadline) {
			return false
		}
		return true
	}

	// Find the highest scoring GPU partition with sets of of size 'size'.
	// Don't consider partitions that don't have at least one set that contains
	// all of the GPUs 'required' by the allocation.
	bestPartition := [][]*Device(nil)
	bestScore := 0
	completed := iterateGPUPartitions(available, size, shouldContinue, func(candidate [][]*Device) bool {
		evaluated++
		if !gpuPartitionContainsSetWithAll(candidate, required) {
			return true
		}
		score := calculateGPUPartitionScore(candidate)
		if score > bestScore || bestPartition == nil {
			bestPartition = candidate
			bestScore = score
		}
		return true
	})
	if !completed {
		klog.Warningf("bestEffort fallback to greedy: search interrupted (evaluated=%d, max=%d, timeout=%s, available=%d,size=%d)",
			evaluated, bestEffortMaxEnumeratedPartitions, bestEffortSearchTimeout.String(), len(available), size)
		return greedyBestEffortAllocate(available, required, size)
	}

	// Filter the 'bestPartition' to only include sets containing all of the
	// 'required' devices (which may be nil so all sets will be valid).
	filteredBestPartition := [][]*Device{}
	for _, set := range bestPartition {
		if gpuSetContainsAll(set, required) {
			filteredBestPartition = append(filteredBestPartition, set)
		}
	}

	if len(filteredBestPartition) == 0 {
		return []string{}
	}

	// Find the highest scoring GPU set in the highest scoring GPU partition.
	bestSet := filteredBestPartition[0]
	bestScore = calculateGPUSetScore(bestSet)
	for i := 1; i < len(filteredBestPartition); i++ {
		score := calculateGPUSetScore(filteredBestPartition[i])
		if score > bestScore {
			bestSet = filteredBestPartition[i]
			bestScore = score
		}
	}

	klog.Infof("best score:%v\n", bestScore)

	// Return the highest scoring GPU set.
	for _, dev := range bestSet {
		ret = append(ret, dev.UUID)
	}
	return ret
}

// Iterate through all possible partitions of the available GPU devices into
// sets of size 'size'. This function walks recursively through each possible
// partition and applies a callback function to it.
func iterateGPUPartitions(devices []*Device, size int, shouldContinue func() bool, callback func([][]*Device) bool) bool {
	if size <= 0 {
		return true
	}

	if size > len(devices) {
		return true
	}

	// Optimize for the case when size == 1.
	if size == 1 {
		for _, device := range devices {
			if !shouldContinue() {
				return false
			}
			if !callback([][]*Device{{device}}) {
				return false
			}
		}
		return true
	}

	// Otherwise, pad the list of available GPUs on the node such that the list
	// can be evenly partitioned into subsets of size 'size'. This is necessary
	// to ensure that the recursive solution does not exit early and actually
	// considers all possible sets when comparing scores between them. We use
	// the amount of expected padding to prune the search space of possible
	// partitions as described in the comments below.
	devices = gpuSetCopyAndAddPadding(devices, size)
	padding := gpuSetCountPadding(devices)

	// We wrap the recursive call to make use of an 'accum' variable to
	// build out each partition as the recursion progresses.
	var iterate func(devices []*Device, size int, accum [][]*Device) bool
	iterate = func(devices []*Device, size int, accum [][]*Device) bool {
		if !shouldContinue() {
			return false
		}
		// Padding should ensure that his never happens.
		if size > len(devices) {
			panic("Internal error in best effort allocation policy")
		}

		// Base case once we've reached 'size' number of devices.
		if size == len(devices) {
			return callback(append(accum, devices))
		}

		// For all other sizes and device lengths ...
		//
		// The code below is optimized to avoid considering duplicate
		// partitions, e.g. [[0,1],[2,3]] and [[2,3],[0,1]].
		//
		// It does this by not directly calling
		//     iterateGPUSets(devices, size, func(set []*Device)
		// to iterate over all possible GPU sets of size 'size' in 'devices'.
		//
		// Instead, it pulls out device[0], calls
		//     iterateGPUSets(devices[1:], size-1, func(set []*Device)
		// and adds device[0] back into each resulting set of size 'size-1'.
		//
		// This ensures that the _first_ device index of each set in a
		// partition is in increaing order, e.g. [[0...], [4...], [7...]] and
		// never [[0...], [7...], [4...].
		return iterateGPUSets(devices[1:], size-1, shouldContinue, func(set []*Device) bool {
			set = append([]*Device{devices[0]}, set...)

			// Only consider sets that either contain the full padding or no
			// padding at all. This helps us avoid situations, such as considering
			// the set '[[0 1 2 3 <nil>], [4 5 6 7 <nil>]]' as a candidate for
			// allocating 5 GPUs from a set of 8.
			p := gpuSetCountPadding(set)
			if !(p == 0 || p == padding) {
				return true
			}

			remaining := []*Device{}
			for _, gpu := range devices {
				if !gpuSetContains(set, gpu) {
					remaining = append(remaining, gpu)
				}
			}

			return iterate(remaining, size, append(accum, set))
		})
	}

	return iterate(devices, size, [][]*Device{})
}

// Check to see if 'gpuPartition' has at least one set containing all 'gpuSubset' devices and no padding.
func gpuPartitionContainsSetWithAll(gpuPartition [][]*Device, gpuSubset []*Device) bool {
	for _, gpuSet := range gpuPartition {
		if gpuSetContainsAll(gpuSet, gpuSubset) && gpuSetCountPadding(gpuSet) == 0 {
			return true
		}
	}
	return false
}

// Check to see if an entire subset of GPUs is contained in a GPU set.
func gpuSetContainsAll(gpuSet []*Device, gpuSubset []*Device) bool {
	for _, gpu := range gpuSubset {
		if !gpuSetContains(gpuSet, gpu) {
			return false
		}
	}
	return true
}

// Check to see if a specific GPU is contained in a GPU set.
func gpuSetContains(gpuSet []*Device, gpu *Device) bool {
	for i := range gpuSet {
		if gpuSet[i] == gpu {
			return true
		}
	}
	return false
}

// Count the amount of padding in the GPU set.
func gpuSetCountPadding(gpuSet []*Device) int {
	count := 0

	for i := range gpuSet {
		if gpuSet[i] == nil {
			count++
		}
	}

	return count
}

// Copy a GPU set and add padding to it.
//
// Pad the list of available GPUs on the node such that the list can be evenly
// partitioned into subsets of size 'size'. This is necessary to ensure that the
// recursive solution does not exit early and actually considers all possible
// sets when comparing scores between them.
func gpuSetCopyAndAddPadding(gpuSet []*Device, size int) []*Device {
	if size <= 0 {
		return []*Device{}
	}

	gpus := append([]*Device{}, gpuSet...)
	for len(gpus)%size != 0 {
		gpus = append(gpus, nil)
	}

	return gpus
}

// Iterate through all GPU sets of size 'size', applying a callback function to them.
// This function is implemented using an iterative solution for efficiency.
func iterateGPUSets(devices []*Device, size int, shouldContinue func() bool, callback func([]*Device) bool) bool {
	if size <= 0 {
		return true
	}

	if size > len(devices) {
		return true
	}

	// The logic below is a simple unrolling of the recursive loops:
	//
	// n := len(devices)
	// for i := 0; i < n; i++
	//     for j := i+1; j < n; j++
	//         for k := j+1; k < n; k++
	//             ...
	//             for z := y+1; z < n; z++
	//                 callback({devices[i], devices[j], devices[k], ..., devices[z]})
	//
	// Where 'size' represents how many logical 'for' loops there are, 'level'
	// represents how many 'for' loops deep we are, 'indices' holds the loop
	// index at each level, and 'set' builds out the list of devices to pass to
	// the callback each time the bottom most level is reached.
	level := 0
	indices := make([]int, size)
	set := make([]*Device, size)

	for {
		if !shouldContinue() {
			return false
		}
		if indices[level] == len(devices) {
			if level == 0 {
				break
			}

			level--
			indices[level]++
			continue
		}

		set[level] = devices[indices[level]]

		if level < (size - 1) {
			level++
			indices[level] = indices[level-1] + 1
			continue
		}

		candidate := append([]*Device{}, set...)
		if !callback(candidate) {
			return false
		}
		indices[level]++
	}
	return true
}

// Calculate a "link" score for a pair of GPUs.
// The score is based on the "closeness" of the two GPUs in relation to one
// another in terms of the communication links they have with another, as well
// as the PCIe hierarchy they are in. GPUs connected by an NVLINK receive 100
// points for each link connecting them. GPUs in the PCIe hierarchy receive
// points relative to how close they are to one another.
func calculateGPUPairScore(gpu0 *Device, gpu1 *Device) int {
	if gpu0 == nil || gpu1 == nil {
		return 0
	}

	if gpu0 == gpu1 {
		return 0
	}

	if len(gpu0.Links[gpu1.UUID]) != len(gpu1.Links[gpu0.UUID]) {
		err := fmt.Errorf("Internal error in bestEffort GPU allocator: all P2PLinks between 2 GPUs should be bidirectional")
		panic(err)
	}

	score := 0

	for _, link := range gpu0.Links[gpu1.UUID] {
		switch link.Type {
		case P2PLinkCrossCPU:
			score += 10
		case P2PLinkSameCPU:
			score += 20
		case P2PLinkHostBridge:
			score += 30
		case P2PLinkMultiSwitch:
			score += 40
		case P2PLinkSingleSwitch:
			score += 50
		case P2PLinkSameBoard:
			score += 60
		case SingleNVLINKLink:
			score += 100
		case TwoNVLINKLinks:
			score += 200
		case ThreeNVLINKLinks:
			score += 300
		case FourNVLINKLinks:
			score += 400
		case FiveNVLINKLinks:
			score += 500
		case SixNVLINKLinks:
			score += 600
		case SevenNVLINKLinks:
			score += 700
		case EightNVLINKLinks:
			score += 800
		case NineNVLINKLinks:
			score += 900
		case TenNVLINKLinks:
			score += 1000
		case ElevenNVLINKLinks:
			score += 1100
		case TwelveNVLINKLinks:
			score += 1200
		case ThirteenNVLINKLinks:
			score += 1300
		case FourteenNVLINKLinks:
			score += 1400
		case FifteenNVLINKLinks:
			score += 1500
		case SixteenNVLINKLinks:
			score += 1600
		case SeventeenNVLINKLinks:
			score += 1700
		case EighteenNVLINKLinks:
			score += 1800
		}
	}

	return score
}

// Get the total score of a set of GPUs. The score is calculated as the sum of
// the scores calculated for each pair of GPUs in the set.
func calculateGPUSetScore(gpuSet []*Device) int {
	score := 0

	iterateGPUSets(gpuSet, 2, func() bool { return true }, func(gpus []*Device) bool {
		score += calculateGPUPairScore(gpus[0], gpus[1])
		return true
	})

	return score
}

// Get the total score of a GPU partition. The score is calculated as the sum
// of the scores calculated for each set of GPUs within the partition.
func calculateGPUPartitionScore(gpuPartition [][]*Device) int {
	score := 0

	for _, gpuSet := range gpuPartition {
		score += calculateGPUSetScore(gpuSet)
	}

	return score
}
