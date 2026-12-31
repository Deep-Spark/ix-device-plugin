package kube

import (
	"math"
	"strconv"
	"testing"

	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func volcanoPod(name, devices, predicate string) v1.Pod {
	return v1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			UID:       types.UID(name),
			Annotations: map[string]string{
				ResourceNamePrefix + PodDevVolcano: devices,
				PodPredicateTime:                   predicate,
			},
		},
	}
}

func TestVolcanoPreferredIDsReturnsSchedulerSet(t *testing.T) {
	available := []string{"GPU-a", "GPU-b", "GPU-c", "GPU-d"}
	pods := []v1.Pod{volcanoPod("job", "GPU-c,GPU-d", "10")}

	ids, pod, ok := VolcanoPreferredIDs(pods, available, nil, 2, nil)
	if !ok {
		t.Fatal("expected a DevVolcano match")
	}
	if pod.Name != "job" {
		t.Fatalf("pod %s", pod.Name)
	}
	if got := stringsJoin(ids); got != "GPU-c,GPU-d" {
		t.Fatalf("ids %q", got)
	}
}

func TestVolcanoPreferredIDsPicksOldestAndSkipsClaimed(t *testing.T) {
	available := []string{"GPU-a", "GPU-b", "GPU-c", "GPU-d"}
	pods := []v1.Pod{
		volcanoPod("newer", "GPU-a,GPU-b", "20"),
		volcanoPod("older", "GPU-c,GPU-d", "10"),
	}

	ids, pod, ok := VolcanoPreferredIDs(pods, available, nil, 2, nil)
	if !ok || pod.Name != "older" || stringsJoin(ids) != "GPU-c,GPU-d" {
		t.Fatalf("oldest match: ok=%v pod=%v ids=%v", ok, pod, ids)
	}

	claimed := map[types.UID]struct{}{pod.UID: {}}
	ids, pod, ok = VolcanoPreferredIDs(pods, available, nil, 2, claimed)
	if !ok || pod.Name != "newer" || stringsJoin(ids) != "GPU-a,GPU-b" {
		t.Fatalf("second match: ok=%v pod=%v ids=%v", ok, pod, ids)
	}
}

func TestVolcanoPreferredIDsRejectsUnavailableOrConsumed(t *testing.T) {
	pods := []v1.Pod{volcanoPod("job", "GPU-c,GPU-d", "10")}
	if _, _, ok := VolcanoPreferredIDs(pods, []string{"GPU-a", "GPU-b", "GPU-c"}, nil, 2, nil); ok {
		t.Fatal("GPU-d is not available")
	}
	if _, _, ok := VolcanoPreferredIDs(pods, []string{"GPU-a", "GPU-b", "GPU-c", "GPU-d"}, []string{"GPU-a"}, 2, nil); ok {
		t.Fatal("must-include GPU-a is outside DevVolcano")
	}

	consumed := volcanoPod("done", "GPU-c,GPU-d", strconv.FormatUint(math.MaxUint64, 10))
	if _, _, ok := VolcanoPreferredIDs([]v1.Pod{consumed}, []string{"GPU-c", "GPU-d"}, nil, 2, nil); ok {
		t.Fatal("consumed predicate-time must not match")
	}
	if VolcanoAnnotationPending([]v1.Pod{consumed}, 2, nil) {
		t.Fatal("a consumed annotation is not a pending annotation")
	}
	if !VolcanoAnnotationPending(nil, 2, nil) {
		t.Fatal("no annotation yet should keep waiting")
	}
}

func stringsJoin(ids []string) string {
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += ","
		}
		out += id
	}
	return out
}

func TestVolcanoPreferredIDsIgnoresDifferentSize(t *testing.T) {
	pods := []v1.Pod{volcanoPod("eight", "GPU-a,GPU-b,GPU-c,GPU-d,GPU-e,GPU-f,GPU-g,GPU-h", "1")}
	available := []string{"GPU-a", "GPU-b", "GPU-c", "GPU-d", "GPU-e", "GPU-f", "GPU-g", "GPU-h"}
	if _, _, ok := VolcanoPreferredIDs(pods, available, nil, 2, nil); ok {
		t.Fatal("size 2 must not take an 8-GPU annotation")
	}
	if !VolcanoAnnotationPending(pods, 2, nil) {
		t.Fatal("different size is not the annotation this request is waiting for")
	}
}
