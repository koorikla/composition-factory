package main_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type workflowDoc struct {
	Jobs map[string]workflowJob `yaml:"jobs"`
}

type workflowJob struct {
	Steps []workflowStep `yaml:"steps"`
}

type workflowStep struct {
	Name string `yaml:"name"`
	Run  string `yaml:"run"`
}

func loadCIWorkflow(t *testing.T) workflowDoc {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml: %v", err)
	}
	var doc workflowDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal .github/workflows/ci.yml: %v", err)
	}
	return doc
}

func findE2EAptRepairStep(t *testing.T) string {
	t.Helper()
	doc := loadCIWorkflow(t)
	e2e, ok := doc.Jobs["e2e"]
	if !ok {
		t.Fatal("missing jobs.e2e in .github/workflows/ci.yml")
	}

	playwrightIdx := -1
	repairIdx := -1
	var repairScript string
	for i, step := range e2e.Steps {
		if strings.Contains(step.Run, "npx playwright install --with-deps chromium") {
			playwrightIdx = i
		}
		if strings.Contains(step.Run, "/etc/apt/sources.list.d/ubuntu.sources") {
			repairIdx = i
			repairScript = step.Run
		}
	}

	if playwrightIdx == -1 {
		t.Fatal("missing `npx playwright install --with-deps chromium` step in jobs.e2e")
	}
	if repairIdx == -1 {
		t.Fatal("missing APT ubuntu.sources repair step in jobs.e2e")
	}
	if repairIdx >= playwrightIdx {
		t.Fatalf("APT repair step (index %d) must run before playwright install step (index %d)", repairIdx, playwrightIdx)
	}
	return repairScript
}

func runRepairScriptInSandbox(t *testing.T, script, aptDir, osReleasePath string) (string, error) {
	t.Helper()
	rewritten := strings.NewReplacer(
		"/etc/os-release", osReleasePath,
		"/etc/apt", aptDir,
		"sudo ", "",
	).Replace(script)

	cmd := exec.Command("bash", "-euo", "pipefail", "-c", rewritten)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}

func TestCIWorkflowE2ERepairsEmptyAptSources(t *testing.T) {
	script := findE2EAptRepairStep(t)

	t.Run("repairs zero-byte ubuntu.sources using apt-mirrors.txt", func(t *testing.T) {
		root := t.TempDir()
		aptDir := filepath.Join(root, "apt")
		sourcesD := filepath.Join(aptDir, "sources.list.d")
		if err := os.MkdirAll(sourcesD, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(aptDir, "sources.list"), []byte("# Ubuntu sources have moved to /etc/apt/sources.list.d/ubuntu.sources\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sourcesD, "ubuntu.sources"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(aptDir, "apt-mirrors.txt"), []byte("http://azure.archive.ubuntu.com/ubuntu/\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		osRelease := filepath.Join(root, "os-release")
		if err := os.WriteFile(osRelease, []byte("ID=ubuntu\nUBUNTU_CODENAME=resolute\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		out, err := runRepairScriptInSandbox(t, script, aptDir, osRelease)
		if err != nil {
			t.Fatalf("repair script failed: %v\noutput:\n%s", err, out)
		}

		gotBytes, err := os.ReadFile(filepath.Join(sourcesD, "ubuntu.sources"))
		if err != nil {
			t.Fatalf("read repaired ubuntu.sources: %v", err)
		}
		got := string(gotBytes)
		for _, want := range []string{
			"Types: deb",
			"URIs: mirror+file:" + filepath.Join(aptDir, "apt-mirrors.txt"),
			"Suites: resolute resolute-updates resolute-backports",
			"URIs: http://security.ubuntu.com/ubuntu/",
			"Suites: resolute-security",
			"Components: main universe restricted multiverse",
			"Signed-By: /usr/share/keyrings/ubuntu-archive-keyring.gpg",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("repaired ubuntu.sources missing %q\ngot:\n%s", want, got)
			}
		}
	})

	t.Run("repairs missing ubuntu.sources with archive fallback when third-party list exists", func(t *testing.T) {
		root := t.TempDir()
		aptDir := filepath.Join(root, "apt")
		sourcesD := filepath.Join(aptDir, "sources.list.d")
		if err := os.MkdirAll(sourcesD, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sourcesD, "nodesource.list"), []byte("deb https://deb.nodesource.com/node_24.x nodistro main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		osRelease := filepath.Join(root, "os-release")
		if err := os.WriteFile(osRelease, []byte("ID=ubuntu\nVERSION_CODENAME=noble\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		out, err := runRepairScriptInSandbox(t, script, aptDir, osRelease)
		if err != nil {
			t.Fatalf("repair script failed: %v\noutput:\n%s", err, out)
		}

		gotBytes, err := os.ReadFile(filepath.Join(sourcesD, "ubuntu.sources"))
		if err != nil {
			t.Fatalf("read repaired ubuntu.sources: %v", err)
		}
		got := string(gotBytes)
		for _, want := range []string{
			"URIs: http://archive.ubuntu.com/ubuntu/",
			"Suites: noble noble-updates noble-backports",
			"Suites: noble-security",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("repaired ubuntu.sources missing %q\ngot:\n%s", want, got)
			}
		}
	})

	t.Run("preserves existing non-empty ubuntu.sources", func(t *testing.T) {
		root := t.TempDir()
		aptDir := filepath.Join(root, "apt")
		sourcesD := filepath.Join(aptDir, "sources.list.d")
		if err := os.MkdirAll(sourcesD, 0o755); err != nil {
			t.Fatal(err)
		}
		existing := "Types: deb\nURIs: http://azure.archive.ubuntu.com/ubuntu/\nSuites: noble\n"
		if err := os.WriteFile(filepath.Join(sourcesD, "ubuntu.sources"), []byte(existing), 0o644); err != nil {
			t.Fatal(err)
		}
		osRelease := filepath.Join(root, "os-release")
		if err := os.WriteFile(osRelease, []byte("ID=ubuntu\nUBUNTU_CODENAME=noble\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		out, err := runRepairScriptInSandbox(t, script, aptDir, osRelease)
		if err != nil {
			t.Fatalf("repair script failed: %v\noutput:\n%s", err, out)
		}

		gotBytes, err := os.ReadFile(filepath.Join(sourcesD, "ubuntu.sources"))
		if err != nil {
			t.Fatalf("read ubuntu.sources: %v", err)
		}
		if string(gotBytes) != existing {
			t.Errorf("existing ubuntu.sources was modified:\ngot:\n%s\nwant:\n%s", string(gotBytes), existing)
		}
	})

	t.Run("preserves empty ubuntu.sources when legacy sources.list has ubuntu deb line", func(t *testing.T) {
		root := t.TempDir()
		aptDir := filepath.Join(root, "apt")
		sourcesD := filepath.Join(aptDir, "sources.list.d")
		if err := os.MkdirAll(sourcesD, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(aptDir, "sources.list"), []byte("deb http://archive.ubuntu.com/ubuntu/ noble main universe\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sourcesD, "ubuntu.sources"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		osRelease := filepath.Join(root, "os-release")
		if err := os.WriteFile(osRelease, []byte("ID=ubuntu\nUBUNTU_CODENAME=noble\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		out, err := runRepairScriptInSandbox(t, script, aptDir, osRelease)
		if err != nil {
			t.Fatalf("repair script failed: %v\noutput:\n%s", err, out)
		}

		gotBytes, err := os.ReadFile(filepath.Join(sourcesD, "ubuntu.sources"))
		if err != nil {
			t.Fatalf("read ubuntu.sources: %v", err)
		}
		if len(gotBytes) != 0 {
			t.Errorf("expected ubuntu.sources to remain empty when sources.list defines ubuntu repo, got:\n%s", string(gotBytes))
		}
	})

	t.Run("fails loudly when os-release has no codename", func(t *testing.T) {
		root := t.TempDir()
		aptDir := filepath.Join(root, "apt")
		if err := os.MkdirAll(filepath.Join(aptDir, "sources.list.d"), 0o755); err != nil {
			t.Fatal(err)
		}
		osRelease := filepath.Join(root, "os-release")
		if err := os.WriteFile(osRelease, []byte("ID=ubuntu\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		if _, err := runRepairScriptInSandbox(t, script, aptDir, osRelease); err == nil {
			t.Fatal("expected repair script to fail when codename is missing")
		}
	})
}
