package main

import (
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	cfmcp "github.com/koorikla/compositionfactory/internal/mcp"
)

func repoPath(t *testing.T, rel string) string {
	t.Helper()
	p := filepath.Join("..", "..", rel)
	if _, err := os.Stat(p); err == nil {
		return p
	}
	if _, err := os.Stat(rel); err == nil {
		return rel
	}
	t.Fatalf("could not locate %s from working directory", rel)
	return ""
}

func registeredMCPTools(t *testing.T) []string {
	t.Helper()
	tmp := t.TempDir()
	bpPath := filepath.Join(tmp, "doc.cf.yaml")
	if _, err := ensureBlueprint(bpPath); err != nil {
		t.Fatalf("ensureBlueprint: %v", err)
	}
	opts, err := buildAPIOptions(bpPath, filepath.Join(tmp, "cache"), tmp, filepath.Join(tmp, ".cf.lock"), nil, false)
	if err != nil {
		t.Fatalf("buildAPIOptions: %v", err)
	}
	srv, err := cfmcp.New(opts, "test")
	if err != nil {
		t.Fatalf("cfmcp.New: %v", err)
	}

	ctx := context.Background()
	ct, st := sdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer func() { _ = ss.Close() }()

	client := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "1.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer func() { _ = cs.Close() }()

	res, err := cs.ListTools(ctx, &sdk.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	names := make([]string, 0, len(res.Tools))
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func registeredHTTPRoutes(t *testing.T) []string {
	t.Helper()
	serverPath := repoPath(t, filepath.Join("internal", "api", "server.go"))
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, serverPath, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", serverPath, err)
	}

	var routes []string
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "HandleFunc" || len(call.Args) < 1 {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		val, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatalf("unquote route literal %s: %v", lit.Value, err)
		}
		routes = append(routes, val)
		return true
	})
	if len(routes) == 0 {
		t.Fatalf("found 0 mux.HandleFunc routes in %s", serverPath)
	}
	return routes
}

func parseMarkdownTableRows(section string) [][]string {
	var rows [][]string
	inTable := false
	for _, line := range strings.Split(section, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "|") {
			if inTable {
				break
			}
			continue
		}
		inTable = true
		cells := strings.Split(strings.Trim(trimmed, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		// Skip separator rows like |---|---|
		isSep := true
		for _, c := range cells {
			if strings.Trim(c, "-: ") != "" {
				isSep = false
				break
			}
		}
		if isSep {
			continue
		}
		rows = append(rows, cells)
	}
	if len(rows) <= 1 {
		return nil
	}
	// Drop header row.
	return rows[1:]
}

func extractMarkdownSection(doc, heading string) (string, bool) {
	idx := strings.Index(doc, heading)
	if idx < 0 {
		return "", false
	}
	return doc[idx:], true
}

func TestCF516DocsMCPInventoryAndCounts(t *testing.T) {
	tools := registeredMCPTools(t)
	routes := registeredHTTPRoutes(t)

	mcpDocBytes, err := os.ReadFile(repoPath(t, filepath.Join("docs", "mcp.md")))
	if err != nil {
		t.Fatalf("read docs/mcp.md: %v", err)
	}
	mcpDoc := string(mcpDocBytes)
	normalized := strings.Join(strings.Fields(mcpDoc), " ")

	wantToolsPhrase := fmt.Sprintf("%d MCP tools", len(tools))
	if got := strings.Count(normalized, wantToolsPhrase); got < 2 {
		t.Errorf("docs/mcp.md should state %q in both intro and summary (found %d times)", wantToolsPhrase, got)
	}

	wantRoutesPhrase := fmt.Sprintf("%d HTTP routes", len(routes))
	if !strings.Contains(normalized, wantRoutesPhrase) {
		t.Errorf("docs/mcp.md should state %q", wantRoutesPhrase)
	}

	// Verify tool table matches registered MCP tools.
	toolsSec, ok := extractMarkdownSection(mcpDoc, "## Tools")
	if !ok {
		t.Fatal("docs/mcp.md missing '## Tools' section")
	}
	toolRows := parseMarkdownTableRows(toolsSec)
	docTools := make(map[string]bool, len(toolRows))
	for _, row := range toolRows {
		name := strings.Trim(row[0], "`")
		docTools[name] = true
	}
	for _, name := range tools {
		if !docTools[name] {
			t.Errorf("docs/mcp.md Tools table missing registered MCP tool %q", name)
		}
	}
	if len(toolRows) != len(tools) {
		t.Errorf("docs/mcp.md Tools table has %d rows, want %d", len(toolRows), len(tools))
	}

	// Verify HTTP API route inventory table matches mux.HandleFunc registrations.
	routesSec, ok := extractMarkdownSection(mcpDoc, "### Complete HTTP API Route Inventory")
	if !ok {
		t.Fatal("docs/mcp.md missing '### Complete HTTP API Route Inventory' section")
	}
	routeRows := parseMarkdownTableRows(routesSec)
	docRoutes := make(map[string]bool, len(routeRows))
	for _, row := range routeRows {
		if len(row) < 2 {
			continue
		}
		method := strings.Trim(row[0], "`")
		path := strings.Trim(row[1], "`")
		docRoutes[method+" "+path] = true
	}
	for _, route := range routes {
		if !docRoutes[route] {
			t.Errorf("docs/mcp.md HTTP API Route Inventory missing registered route %q", route)
		}
	}
	if len(routeRows) != len(routes) {
		t.Errorf("docs/mcp.md HTTP API Route Inventory has %d rows, want %d", len(routeRows), len(routes))
	}
}

func TestCF516DocsCLIAdoptFlags(t *testing.T) {
	cliDocBytes, err := os.ReadFile(repoPath(t, filepath.Join("docs", "cli.md")))
	if err != nil {
		t.Fatalf("read docs/cli.md: %v", err)
	}
	cliDoc := string(cliDocBytes)

	adoptStart := strings.Index(cliDoc, "### `cf adopt`")
	if adoptStart < 0 {
		t.Fatal("docs/cli.md missing '### `cf adopt`' section")
	}
	rest := cliDoc[adoptStart:]
	nextSection := strings.Index(rest[1:], "\n### ")
	if nextSection >= 0 {
		rest = rest[:nextSection+1]
	}

	// Verify via Kong parser what flags `cf adopt` (and its alias `cf import`) registers.
	var stdout, stderr bytes.Buffer
	var cli CLI
	parser, err := kong.New(&cli, append(kongOptions(), kong.Writers(&stdout, &stderr))...)
	if err != nil {
		t.Fatalf("kong.New: %v", err)
	}
	ctx, err := parser.Parse([]string{"help", "import"})
	if err != nil {
		t.Fatalf("parse 'help import': %v (stderr: %s)", err, stderr.String())
	}
	if err := ctx.Run(); err != nil {
		t.Fatalf("run 'help import': %v", err)
	}
	helpOut := stdout.String()

	// Find every flag defined on the adopt command node.
	var adoptNode *kong.Node
	for _, child := range parser.Model.Children {
		if child.Name == "adopt" {
			adoptNode = child
			break
		}
	}
	if adoptNode == nil {
		t.Fatal("kong model missing 'adopt' command")
	}

	for _, flag := range adoptNode.Flags {
		if flag.Hidden || flag.Name == "help" || flag.Name == "version" {
			continue
		}
		longPattern := regexp.MustCompile(`(^|[^a-zA-Z0-9-])--` + regexp.QuoteMeta(flag.Name) + `([^a-zA-Z0-9-]|$)`)
		if !longPattern.MatchString(rest) {
			t.Errorf("docs/cli.md cf adopt section missing long flag --%s (present in `cf import --help`:\n%s)", flag.Name, helpOut)
		}
		if flag.Short != 0 {
			shortPattern := regexp.MustCompile(`(^|[^a-zA-Z0-9-])-` + regexp.QuoteMeta(string(flag.Short)) + `([^a-zA-Z0-9-]|$)`)
			if !shortPattern.MatchString(rest) {
				t.Errorf("docs/cli.md cf adopt section missing short flag -%c for --%s", flag.Short, flag.Name)
			}
		}
	}
}
