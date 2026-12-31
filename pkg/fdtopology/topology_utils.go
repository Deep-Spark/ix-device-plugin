package fdtopology

import (
	"os"
	"strings"
)

func choosePCIBDF(candidates ...string) string {
	for _, c := range candidates {
		if bdf := extractPCIBDF(c); bdf != "" {
			return bdf
		}
	}
	return ""
}

func extractPCIBDF(raw string) string {
	if normalized, ok := normalizePCIBDF(raw); ok {
		return normalized
	}

	raw = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, "\x00", "")))
	match := pciBDFExtractPattern.FindString(raw)
	if match == "" {
		return ""
	}
	if normalized, ok := normalizePCIBDF(match); ok {
		return normalized
	}
	return ""
}

func normalizePCIBDF(raw string) (string, bool) {
	raw = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, "\x00", "")))
	if raw == "" {
		return "", false
	}

	parts := strings.Split(raw, ":")
	if len(parts) == 3 && len(parts[0]) == 8 {
		raw = parts[0][4:] + ":" + parts[1] + ":" + parts[2]
	}

	if !pciBDFPattern.MatchString(raw) {
		return "", false
	}
	return raw, true
}

func readSysfsValue(path string) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.ToLower(strings.TrimSpace(string(content))), nil
}

func formatPCIESwitchName(bdf string) string {
	return "Pcie-" + bdf
}

func uniqueInt32(values []int32) []int32 {
	if len(values) <= 1 {
		return append([]int32(nil), values...)
	}
	seen := make(map[int32]struct{}, len(values))
	out := make([]int32, 0, len(values))
	for _, v := range values {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func uniqueString(values []string) []string {
	if len(values) <= 1 {
		return append([]string(nil), values...)
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
