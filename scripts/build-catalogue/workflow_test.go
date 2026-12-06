package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type fakePR struct {
	Number      int      `json:"number"`
	HeadRefName string   `json:"headRefName"`
	State       string   `json:"state"`
	Title       string   `json:"title"`
	Body        string   `json:"body"`
	Comments    []string `json:"comments"`
}

func loadCataloguePRStep(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "catalogue.yml"))
	if err != nil {
		t.Fatalf("read catalogue.yml: %v", err)
	}
	var wf struct {
		Jobs map[string]struct {
			Steps []struct {
				Name string `yaml:"name"`
				Run  string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatalf("parse catalogue.yml: %v", err)
	}
	job, ok := wf.Jobs["refresh"]
	if !ok {
		t.Fatal("catalogue.yml missing jobs.refresh")
	}
	for _, s := range job.Steps {
		if s.Name == "Open a PR if the catalogue changed" {
			if strings.TrimSpace(s.Run) == "" {
				t.Fatal("step has empty run script")
			}
			return s.Run
		}
	}
	t.Fatal("catalogue.yml missing step \"Open a PR if the catalogue changed\"")
	return ""
}

type workflowHarness struct {
	bareDir   string
	workDir   string
	binDir    string
	stateFile string
}

func setupWorkflowHarness(t *testing.T, initialPRs []fakePR) *workflowHarness {
	t.Helper()
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq is required for workflow harness")
	}

	tmp := t.TempDir()
	bareDir := filepath.Join(tmp, "origin.git")
	seedDir := filepath.Join(tmp, "seed")
	workDir := filepath.Join(tmp, "work")
	binDir := filepath.Join(tmp, "bin")
	stateFile := filepath.Join(tmp, "prs.json")

	runGit(t, tmp, "init", "--bare", "-b", "main", bareDir)
	runGit(t, tmp, "clone", bareDir, seedDir)
	runGit(t, seedDir, "config", "user.name", "seed")
	runGit(t, seedDir, "config", "user.email", "seed@example.com")

	catPath := filepath.Join(seedDir, "catalogue", "providers.json")
	if err := os.MkdirAll(filepath.Dir(catPath), 0o755); err != nil {
		t.Fatalf("mkdir seed catalogue: %v", err)
	}
	writeFile(t, catPath, `[{"name":"provider-a","ref":"ghcr.io/crossplane-contrib/provider-a:v1.0.0"}]`+"\n")
	runGit(t, seedDir, "add", "catalogue/providers.json")
	runGit(t, seedDir, "commit", "-m", "initial catalogue")
	runGit(t, seedDir, "push", "origin", "main")

	for _, pr := range initialPRs {
		runGit(t, seedDir, "checkout", "-b", pr.HeadRefName, "main")
		writeFile(t, catPath, `[{"name":"provider-a","ref":"ghcr.io/crossplane-contrib/provider-a:v1.1.0"}]`+"\n")
		runGit(t, seedDir, "add", "catalogue/providers.json")
		runGit(t, seedDir, "commit", "-m", "branch "+pr.HeadRefName)
		runGit(t, seedDir, "push", "origin", pr.HeadRefName)
		runGit(t, seedDir, "checkout", "main")
	}

	runGit(t, tmp, "clone", bareDir, workDir)

	if initialPRs == nil {
		initialPRs = []fakePR{}
	}
	prBytes, err := json.MarshalIndent(initialPRs, "", "  ")
	if err != nil {
		t.Fatalf("marshal initialPRs: %v", err)
	}
	writeFile(t, stateFile, string(prBytes))

	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir binDir: %v", err)
	}
	fakeGH := `#!/bin/bash
set -euo pipefail
STATE="${FAKE_GH_STATE:?}"
BARE="${FAKE_GH_BARE:?}"

cmd="${1:-} ${2:-}"
case "$cmd" in
"pr list")
  shift 2
  state="open"
  head=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --state) state="$2"; shift 2 ;;
      --head) head="$2"; shift 2 ;;
      --limit|--json) shift 2 ;;
      *) shift ;;
    esac
  done
  jq --arg state "$state" --arg head "$head" '[.[]
    | select($state == "all" or (.state | ascii_downcase) == ($state | ascii_downcase))
    | select($head == "" or .headRefName == $head)
  ]' "$STATE"
  ;;
"pr create")
  shift 2
  title=""
  body=""
  head=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --title) title="$2"; shift 2 ;;
      --body) body="$2"; shift 2 ;;
      --head) head="$2"; shift 2 ;;
      *) shift ;;
    esac
  done
  if jq -e --arg head "$head" 'any(.[]; .state == "OPEN" and .headRefName == $head)' "$STATE" >/dev/null; then
    echo "a pull request for branch \"$head\" into branch \"main\" already exists" >&2
    exit 1
  fi
  next_num=$(jq '([.[].number] | max // 400) + 1' "$STATE")
  jq --argjson n "$next_num" --arg title "$title" --arg body "$body" --arg head "$head" \
    '. + [{number: $n, headRefName: $head, state: "OPEN", title: $title, body: $body, comments: []}]' \
    "$STATE" > "$STATE.tmp" && mv "$STATE.tmp" "$STATE"
  echo "https://github.com/example/repo/pull/$next_num"
  ;;
"pr close")
  num="${3:?}"
  shift 3
  comment=""
  delete_branch="false"
  while [ $# -gt 0 ]; do
    case "$1" in
      --comment) comment="$2"; shift 2 ;;
      --delete-branch) delete_branch="true"; shift ;;
      *) shift ;;
    esac
  done
  branch=$(jq -r --argjson n "$num" '.[] | select(.number == $n) | .headRefName' "$STATE")
  [ -n "$branch" ] || { echo "PR #$num not found" >&2; exit 1; }
  jq --argjson n "$num" --arg c "$comment" 'map(
    if .number == $n then
      .state = "CLOSED" | (if $c != "" then .comments += [$c] else . end)
    else . end
  )' "$STATE" > "$STATE.tmp" && mv "$STATE.tmp" "$STATE"
  if [ "$delete_branch" = "true" ]; then
    git -C "$BARE" branch -D "$branch" >/dev/null
  fi
  ;;
*)
  echo "fake gh: unsupported command: $*" >&2
  exit 2
  ;;
esac
`
	ghPath := filepath.Join(binDir, "gh")
	if err := os.WriteFile(ghPath, []byte(fakeGH), 0o755); err != nil {
		t.Fatalf("write fake gh: %v", err)
	}

	return &workflowHarness{
		bareDir:   bareDir,
		workDir:   workDir,
		binDir:    binDir,
		stateFile: stateFile,
	}
}

func (h *workflowHarness) runStep(t *testing.T, script string) {
	t.Helper()
	cmd := exec.Command("bash", "-c", script)
	cmd.Dir = h.workDir
	cmd.Env = append(os.Environ(),
		"PATH="+h.binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GH_TOKEN=fake-token",
		"FAKE_GH_STATE="+h.stateFile,
		"FAKE_GH_BARE="+h.bareDir,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("workflow step failed: %v\noutput:\n%s", err, string(out))
	}
}

func (h *workflowHarness) readPRs(t *testing.T) []fakePR {
	t.Helper()
	var prs []fakePR
	if err := json.Unmarshal(readFile(t, h.stateFile), &prs); err != nil {
		t.Fatalf("read fake PR state: %v", err)
	}
	return prs
}

func (h *workflowHarness) remoteBranchExists(t *testing.T, branch string) bool {
	t.Helper()
	cmd := exec.Command("git", "-C", h.bareDir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return cmd.Run() == nil
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestCatalogueWorkflowDeduplicatesRefreshPRs(t *testing.T) {
	script := loadCataloguePRStep(t)

	t.Run("supersedes prior open refresh PRs and deletes their branches", func(t *testing.T) {
		h := setupWorkflowHarness(t, []fakePR{
			{Number: 435, HeadRefName: "routine/2026-09-16-1200", State: "OPEN", Title: "docs: light oracle run"},
			{Number: 438, HeadRefName: "catalogue/weekly-refresh-2026-09-21", State: "OPEN", Title: "catalogue: weekly refresh"},
			{Number: 458, HeadRefName: "catalogue/weekly-refresh-2026-11-30", State: "OPEN", Title: "catalogue: weekly refresh"},
		})

		writeFile(t, filepath.Join(h.workDir, "catalogue", "providers.json"),
			`[{"name":"provider-a","ref":"ghcr.io/crossplane-contrib/provider-a:v1.2.0"}]`+"\n")

		h.runStep(t, script)

		prs := h.readPRs(t)
		var openRefresh []fakePR
		byNum := make(map[int]fakePR, len(prs))
		for _, pr := range prs {
			byNum[pr.Number] = pr
			if pr.State == "OPEN" && strings.HasPrefix(pr.HeadRefName, "catalogue/weekly-refresh") {
				openRefresh = append(openRefresh, pr)
			}
		}

		if len(openRefresh) != 1 {
			t.Fatalf("got %d open catalogue refresh PRs, want 1: %+v", len(openRefresh), openRefresh)
		}
		for _, oldNum := range []int{438, 458} {
			oldPR := byNum[oldNum]
			if oldPR.State != "CLOSED" {
				t.Errorf("prior refresh PR #%d state = %q, want CLOSED", oldNum, oldPR.State)
			}
			if h.remoteBranchExists(t, oldPR.HeadRefName) {
				t.Errorf("prior refresh branch %q still exists on origin, want deleted", oldPR.HeadRefName)
			}
		}
		if byNum[435].State != "OPEN" {
			t.Errorf("unrelated PR #435 state = %q, want OPEN", byNum[435].State)
		}
		if !h.remoteBranchExists(t, "routine/2026-09-16-1200") {
			t.Error("unrelated branch routine/2026-09-16-1200 was deleted")
		}
	})

	t.Run("same-day rerun updates open PR without failing", func(t *testing.T) {
		h := setupWorkflowHarness(t, []fakePR{
			{Number: 458, HeadRefName: "catalogue/weekly-refresh-2026-11-30", State: "OPEN", Title: "catalogue: weekly refresh"},
		})

		catPath := filepath.Join(h.workDir, "catalogue", "providers.json")
		writeFile(t, catPath, `[{"name":"provider-a","ref":"ghcr.io/crossplane-contrib/provider-a:v1.2.0"}]`+"\n")
		h.runStep(t, script)

		// Simulate a second run on the same UTC date from a fresh checkout of main.
		runGit(t, h.workDir, "checkout", "main")
		writeFile(t, catPath, `[{"name":"provider-a","ref":"ghcr.io/crossplane-contrib/provider-a:v1.3.0"}]`+"\n")
		h.runStep(t, script)

		prs := h.readPRs(t)
		var openRefresh []fakePR
		for _, pr := range prs {
			if pr.State == "OPEN" && strings.HasPrefix(pr.HeadRefName, "catalogue/weekly-refresh") {
				openRefresh = append(openRefresh, pr)
			}
		}
		if len(openRefresh) != 1 {
			t.Fatalf("got %d open catalogue refresh PRs after same-day rerun, want 1: %+v", len(openRefresh), openRefresh)
		}
		if !h.remoteBranchExists(t, openRefresh[0].HeadRefName) {
			t.Errorf("active refresh branch %q missing from origin", openRefresh[0].HeadRefName)
		}
		runGit(t, h.workDir, "fetch", "origin", openRefresh[0].HeadRefName)
		gotCat := runGit(t, h.workDir, "show", "origin/"+openRefresh[0].HeadRefName+":catalogue/providers.json")
		if !strings.Contains(gotCat, "v1.3.0") {
			t.Errorf("origin/%s catalogue/providers.json = %q, want v1.3.0 update", openRefresh[0].HeadRefName, gotCat)
		}
	})

	t.Run("unchanged catalogue closes stale refresh PRs", func(t *testing.T) {
		h := setupWorkflowHarness(t, []fakePR{
			{Number: 435, HeadRefName: "routine/2026-09-16-1200", State: "OPEN", Title: "docs: light oracle run"},
			{Number: 458, HeadRefName: "catalogue/weekly-refresh-2026-11-30", State: "OPEN", Title: "catalogue: weekly refresh"},
		})

		h.runStep(t, script)

		prs := h.readPRs(t)
		byNum := make(map[int]fakePR, len(prs))
		for _, pr := range prs {
			byNum[pr.Number] = pr
		}
		if byNum[458].State != "CLOSED" {
			t.Errorf("stale refresh PR #458 state = %q, want CLOSED", byNum[458].State)
		}
		if h.remoteBranchExists(t, "catalogue/weekly-refresh-2026-11-30") {
			t.Error("stale refresh branch catalogue/weekly-refresh-2026-11-30 still exists on origin")
		}
		if byNum[435].State != "OPEN" {
			t.Errorf("unrelated PR #435 state = %q, want OPEN", byNum[435].State)
		}
	})
}
