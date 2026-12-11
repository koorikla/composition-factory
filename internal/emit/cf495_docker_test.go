package emit

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// requireDocker verifies that the docker binary exists on PATH and that the Docker
// daemon is reachable. If either check fails, the calling test is skipped.
// If available, it returns the path to the docker binary.
func requireDocker(t *testing.T) string {
	t.Helper()
	dockerBin, err := exec.LookPath("docker")
	if err != nil {
		t.Skipf("docker CLI not found on PATH: %v", err)
	}
	if err := exec.Command(dockerBin, "info").Run(); err != nil {
		t.Skipf("Docker daemon unavailable: %v", err)
	}
	return dockerBin
}

// isDockerDaemonError checks if command output or error indicates that the
// Docker daemon was unreachable or connection to the daemon failed.
func isDockerDaemonError(out string, err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(out)
	return strings.Contains(lower, "failed to connect to the docker api") ||
		strings.Contains(lower, "cannot connect to the docker daemon") ||
		strings.Contains(lower, "dial unix") ||
		strings.Contains(lower, "is the docker daemon running") ||
		strings.Contains(lower, "error during connect")
}

var kclDockerTests = []string{
	"TestCF415_KCLRuntimeExecution",
	"TestCF430_KCLArrayEmissionSuppressesEmptyElements",
	"TestCF433_KCLAnnotationsOptionalGuard",
	"TestCF427_KCLOptionalMetadataNameFallback",
	"TestMetadataNameByteTarget_KCL",
}

// pathWithoutDocker returns a PATH string identical to the current PATH except
// that any directory containing a docker entry is shadowed without docker.
func pathWithoutDocker(t *testing.T) string {
	t.Helper()
	var dirs []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, "docker")); err != nil {
			dirs = append(dirs, dir)
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		shadow := t.TempDir()
		for _, entry := range entries {
			if entry.Name() == "docker" {
				continue
			}
			if err := os.Symlink(filepath.Join(dir, entry.Name()), filepath.Join(shadow, entry.Name())); err != nil {
				t.Fatalf("symlink %s: %v", entry.Name(), err)
			}
		}
		dirs = append(dirs, shadow)
	}
	return strings.Join(dirs, string(os.PathListSeparator))
}

// envWithOverride returns a copy of env with key=value set, replacing any existing entry for key.
func envWithOverride(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			out = append(out, prefix+value)
			replaced = true
			continue
		}
		out = append(out, entry)
	}
	if !replaced {
		out = append(out, prefix+value)
	}
	return out
}

// assertSubtestsSkipped runs go test for tests with env and verifies each test skips with expectedReason.
func assertSubtestsSkipped(t *testing.T, goBin string, env []string, tests []string, expectedReason string) {
	t.Helper()
	pattern := "^(" + strings.Join(tests, "|") + ")$"
	cmd := exec.Command(goBin, "test", "-short", "-count=1", "-v", "-run", pattern, ".")
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	outStr := string(out)

	if err != nil {
		t.Fatalf("expected go test to succeed (tests should skip, not fail): %v\nOutput:\n%s", err, outStr)
	}

	for _, name := range tests {
		if !strings.Contains(outStr, "--- SKIP: "+name) {
			t.Errorf("expected test %s to be skipped, got output:\n%s", name, outStr)
		}
	}
	if !strings.Contains(outStr, expectedReason) {
		t.Errorf("expected skip reason to mention %q, got:\n%s", expectedReason, outStr)
	}
}

func TestCF495_KCLTestsSkipWhenDaemonUnreachable(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("go binary not found on PATH: %v", err)
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skipf("docker CLI not found on PATH: %v", err)
	}

	env := envWithOverride(os.Environ(), "DOCKER_HOST", "unix:///tmp/nonexistent-cf495.sock")
	assertSubtestsSkipped(t, goBin, env, kclDockerTests, "Docker daemon unavailable")
}

func TestCF557_KCLTestsSkipWhenDockerCLIMissing(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("go binary not found on PATH: %v", err)
	}

	tests := append([]string{"TestCF495_KCLTestsSkipWhenDaemonUnreachable"}, kclDockerTests...)
	env := envWithOverride(os.Environ(), "PATH", pathWithoutDocker(t))
	assertSubtestsSkipped(t, goBin, env, tests, "docker CLI not found on PATH")
}
