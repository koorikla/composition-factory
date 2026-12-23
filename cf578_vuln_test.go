package main_test

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// TestKlauspostCompressVersionGuardsGO20266865 ensures github.com/klauspost/compress
// is pinned to at least v1.20.2, which fixes GO-2026-6865 (panic on two-block frames).
func TestKlauspostCompressVersionGuardsGO20266865(t *testing.T) {
	out, err := exec.Command("go", "list", "-m", "-mod=readonly", "-f", "{{.Version}}", "github.com/klauspost/compress").Output()
	if err != nil {
		t.Fatalf("go list -m github.com/klauspost/compress: %v", err)
	}
	got := strings.TrimSpace(string(out))
	const minVersion = "v1.20.2"
	if compareSemver(got, minVersion) < 0 {
		t.Fatalf("github.com/klauspost/compress version %s is < %s (vulnerable to GO-2026-6865)", got, minVersion)
	}
}

func compareSemver(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	for i := range 3 {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

func parseSemver(v string) [3]int {
	v = strings.TrimPrefix(v, "v")
	if idx := strings.IndexAny(v, "-+"); idx != -1 {
		v = v[:idx]
	}
	parts := strings.SplitN(v, ".", 3)
	var out [3]int
	for i := 0; i < len(parts) && i < 3; i++ {
		n, _ := strconv.Atoi(parts[i])
		out[i] = n
	}
	return out
}
