/*
Copyright (c) 2024, Shanghai Iluvatar CoreX Semiconductor Co., Ltd.
All Rights Reserved.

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
package kube

import (
	"math"
	"strconv"
	"strings"

	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
)

// VolcanoPreferredIDs returns the DevVolcano set kubelet should lock.
// The match is the oldest unconsumed pod whose annotation length equals size,
// whose IDs are all available, and which contains every must-include ID.
func VolcanoPreferredIDs(pods []v1.Pod, available, mustInclude []string, size int, claimed map[types.UID]struct{}) ([]string, *v1.Pod, bool) {
	avail := make(map[string]struct{}, len(available))
	for _, id := range available {
		avail[id] = struct{}{}
	}

	best := -1
	var bestTime uint64
	var bestIDs []string
	for i := range pods {
		pod := &pods[i]
		if _, skip := claimed[pod.UID]; skip {
			continue
		}
		if isShouldDeletePod(pod) || predicateConsumed(pod) {
			continue
		}
		ids, ok := devVolcanoIDs(pod)
		if !ok || len(ids) != size || !allAvailable(ids, avail) || !containsAll(ids, mustInclude) {
			continue
		}
		ts := getPredicateTimeFromPodAnnotation(pod)
		if best < 0 || ts < bestTime {
			best = i
			bestTime = ts
			bestIDs = ids
		}
	}
	if best < 0 {
		return nil, nil, false
	}
	chosen := pods[best]
	return append([]string(nil), bestIDs...), &chosen, true
}

// VolcanoAnnotationPending reports that this request should keep waiting.
// A right-size DevVolcano annotation, including one already consumed or whose
// UUIDs are not allocatable, means the annotation for this size is already
// visible. A different size does not satisfy this request.
func VolcanoAnnotationPending(pods []v1.Pod, size int, claimed map[types.UID]struct{}) bool {
	for i := range pods {
		pod := &pods[i]
		if _, skip := claimed[pod.UID]; skip {
			continue
		}
		if isShouldDeletePod(pod) {
			continue
		}
		ids, ok := devVolcanoIDs(pod)
		if ok && len(ids) == size {
			return false
		}
	}
	return true
}

// MarkPredicateConsumed stamps predicate-time on the pod and the in-memory
// cache so a later allocation cannot select the same pod. The API patch is
// the caller's responsibility and happens only when a client exists.
func MarkPredicateConsumed(pod *v1.Pod) {
	if pod == nil {
		return
	}
	stamp := strconv.FormatUint(math.MaxUint64, 10)
	if pod.Annotations == nil {
		pod.Annotations = map[string]string{}
	}
	pod.Annotations[PodPredicateTime] = stamp

	lock.Lock()
	defer lock.Unlock()
	pi, ok := podCache[pod.UID]
	if !ok || pi == nil || pi.Pod == nil {
		return
	}
	if pi.Annotations == nil {
		pi.Annotations = map[string]string{}
	}
	pi.Annotations[PodPredicateTime] = stamp
}

func devVolcanoIDs(pod *v1.Pod) ([]string, bool) {
	if pod.Annotations == nil {
		return nil, false
	}
	raw, ok := pod.Annotations[ResourceNamePrefix+PodDevVolcano]
	if !ok || raw == "" {
		return nil, false
	}
	return strings.Split(raw, CommaSepDev), true
}

func predicateConsumed(pod *v1.Pod) bool {
	if pod.Annotations == nil {
		return false
	}
	raw, ok := pod.Annotations[PodPredicateTime]
	if !ok {
		return false
	}
	v, err := strconv.ParseUint(raw, 10, 64)
	return err == nil && v == math.MaxUint64
}

func allAvailable(ids []string, avail map[string]struct{}) bool {
	for _, id := range ids {
		if _, ok := avail[id]; !ok {
			return false
		}
	}
	return true
}

func containsAll(ids, required []string) bool {
	if len(required) == 0 {
		return true
	}
	have := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		have[id] = struct{}{}
	}
	for _, id := range required {
		if _, ok := have[id]; !ok {
			return false
		}
	}
	return true
}
