package architecture_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	goDirectivePattern   = regexp.MustCompile(`(?m)^go\s+(\S+)\s*$`)
	dockerGolangPattern  = regexp.MustCompile(`(?m)^FROM\s+(?:--\S+\s+)*golang:([^\s@-]+)(?:-[^\s@]+)?(?:@\S+)?(?:\s|$)`)
	dockerNodePattern    = regexp.MustCompile(`(?m)^FROM\s+(?:--\S+\s+)*node:(\d+)(?:[.\-@][^\s]*)?(?:\s|$)`)
	ciNodeVersionLine    = regexp.MustCompile(`(?m)^\s*node-version:\s*(.+?)\s*$`)
	majorVersionPattern  = regexp.MustCompile(`^(\d+)(?:[.\-].*)?$`)
	singleRequirePattern = regexp.MustCompile(`^require\s+(\S+)\s+(\S+)`)
	blockRequirePattern  = regexp.MustCompile(`^(\S+)\s+(v\S+)`)
)

type goModRequirement struct {
	module   string
	version  string
	indirect bool
}

type dependabotUpdateEntry struct {
	ecosystem string
	directory string
	interval  string
	hasGroups bool
}

func parseGoDirective(data []byte) (string, error) {
	m := goDirectivePattern.FindSubmatch(data)
	if m == nil {
		return "", fmt.Errorf("missing go directive")
	}
	return string(m[1]), nil
}

func parseDockerfileGolangVersion(data []byte) (string, error) {
	m := dockerGolangPattern.FindSubmatch(data)
	if m == nil {
		return "", fmt.Errorf("missing FROM golang:<version> instruction")
	}
	return string(m[1]), nil
}

func parseDockerfileNodeMajorVersion(data []byte) (string, error) {
	matches := dockerNodePattern.FindAllSubmatch(data, -1)
	if len(matches) == 0 {
		return "", fmt.Errorf("missing FROM node:<major> instruction")
	}
	major := string(matches[0][1])
	for _, m := range matches[1:] {
		if got := string(m[1]); got != major {
			return "", fmt.Errorf("inconsistent FROM node major versions: %s vs %s", major, got)
		}
	}
	return major, nil
}

func parseCINodeMajorVersions(data []byte) ([]string, error) {
	matches := ciNodeVersionLine.FindAllSubmatch(data, -1)
	if len(matches) == 0 {
		return nil, fmt.Errorf("missing node-version setting")
	}
	var majors []string
	for _, m := range matches {
		raw, _, _ := strings.Cut(string(m[1]), "#")
		val := strings.TrimSpace(raw)
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = strings.TrimSpace(val[1 : len(val)-1])
		}
		vm := majorVersionPattern.FindStringSubmatch(val)
		if vm == nil {
			return nil, fmt.Errorf("unsupported node-version %q (expected numeric major version)", val)
		}
		majors = append(majors, vm[1])
	}
	return majors, nil
}

func parseGoModRequirements(data []byte) []goModRequirement {
	var reqs []goModRequirement
	inRequireBlock := false
	for _, rawLine := range strings.Split(string(data), "\n") {
		code, comment, hasComment := strings.Cut(rawLine, "//")
		line := strings.TrimSpace(code)
		indirect := hasComment && strings.Contains(comment, "indirect")

		if line == "" {
			continue
		}
		if line == "require (" {
			inRequireBlock = true
			continue
		}
		if inRequireBlock {
			if line == ")" {
				inRequireBlock = false
				continue
			}
			if m := blockRequirePattern.FindStringSubmatch(line); m != nil {
				reqs = append(reqs, goModRequirement{module: m[1], version: m[2], indirect: indirect})
			}
			continue
		}
		if m := singleRequirePattern.FindStringSubmatch(line); m != nil {
			reqs = append(reqs, goModRequirement{module: m[1], version: m[2], indirect: indirect})
		}
	}
	return reqs
}

func parseThirdPartyLicenseRows(data []byte) map[string]string {
	rows := make(map[string]string)
	inInventorySection := false
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if heading, ok := strings.CutPrefix(line, "## "); ok {
			switch strings.TrimSpace(heading) {
			case "Direct dependencies", "Development tools", "Indirect dependencies", "Browser client dependencies":
				inInventorySection = true
			default:
				inInventorySection = false
			}
			continue
		}
		if !inInventorySection || !strings.HasPrefix(line, "|") {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 4 {
			continue
		}
		pkg := strings.TrimSpace(parts[1])
		pkg = strings.Trim(pkg, "`")
		version := strings.TrimSpace(parts[2])
		if pkg == "" || pkg == "Package" || strings.HasPrefix(pkg, "---") || version == "" || strings.HasPrefix(version, "---") {
			continue
		}
		rows[pkg] = version
	}
	return rows
}

func checkToolchainAlignment(root string) []string {
	type target struct {
		path  string
		parse func([]byte) (string, error)
	}
	targets := []target{
		{path: "go.mod", parse: parseGoDirective},
		{path: "tools/go.mod", parse: parseGoDirective},
		{path: "Dockerfile", parse: parseDockerfileGolangVersion},
		{path: "Dockerfile.dev", parse: parseDockerfileGolangVersion},
	}

	versions := make(map[string]string, len(targets))
	var problems []string
	for _, tgt := range targets {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(tgt.path)))
		if err != nil {
			problems = append(problems, fmt.Sprintf("read %s: %v", tgt.path, err))
			continue
		}
		ver, err := tgt.parse(data)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", tgt.path, err))
			continue
		}
		versions[tgt.path] = ver
	}
	if len(problems) > 0 {
		return problems
	}

	baseline := versions["go.mod"]
	for _, tgt := range targets[1:] {
		if got := versions[tgt.path]; got != baseline {
			problems = append(problems, fmt.Sprintf("Go version mismatch: go.mod has %s, %s has %s (keep go.mod, tools/go.mod, Dockerfile, and Dockerfile.dev aligned)",
				baseline, tgt.path, got))
		}
	}
	return problems
}

func checkNodeToolchainAlignment(root string) []string {
	var problems []string
	dockerData, err := os.ReadFile(filepath.Join(root, "Dockerfile"))
	if err != nil {
		problems = append(problems, fmt.Sprintf("read Dockerfile: %v", err))
	}
	ciData, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "ci.yml"))
	if err != nil {
		problems = append(problems, fmt.Sprintf("read .github/workflows/ci.yml: %v", err))
	}
	if len(problems) > 0 {
		return problems
	}

	dockerMajor, err := parseDockerfileNodeMajorVersion(dockerData)
	if err != nil {
		problems = append(problems, fmt.Sprintf("Dockerfile: %v", err))
	}
	ciMajors, err := parseCINodeMajorVersions(ciData)
	if err != nil {
		problems = append(problems, fmt.Sprintf(".github/workflows/ci.yml: %v", err))
	}
	if len(problems) > 0 {
		return problems
	}

	for _, ciMajor := range ciMajors {
		if ciMajor != dockerMajor {
			problems = append(problems, fmt.Sprintf("Node.js major version mismatch: Dockerfile has %s, .github/workflows/ci.yml has %s (keep Dockerfile and .github/workflows/ci.yml aligned)",
				dockerMajor, ciMajor))
		}
	}
	return problems
}

func checkThirdPartyLicensesSync(root string) ([]string, error) {
	rootModData, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil, err
	}
	toolsModData, err := os.ReadFile(filepath.Join(root, "tools", "go.mod"))
	if err != nil {
		return nil, err
	}
	webPackageData, err := os.ReadFile(filepath.Join(root, "web", "package.json"))
	if err != nil {
		return nil, err
	}
	var webPackage struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(webPackageData, &webPackage); err != nil {
		return nil, fmt.Errorf("web/package.json: %w", err)
	}
	licensesData, err := os.ReadFile(filepath.Join(root, "THIRD_PARTY_LICENSES.md"))
	if err != nil {
		return nil, err
	}

	licensed := parseThirdPartyLicenseRows(licensesData)
	matched := make(map[string]bool)
	var problems []string

	for _, req := range parseGoModRequirements(rootModData) {
		gotVer, ok := licensed[req.module]
		if !ok {
			problems = append(problems, fmt.Sprintf("go.mod requires %s %s, missing from THIRD_PARTY_LICENSES.md (review license and update THIRD_PARTY_LICENSES.md)", req.module, req.version))
			continue
		}
		matched[req.module] = true
		if gotVer != req.version {
			problems = append(problems, fmt.Sprintf("%s: go.mod has %s, THIRD_PARTY_LICENSES.md has %s (review license changes and update THIRD_PARTY_LICENSES.md)", req.module, req.version, gotVer))
		}
	}

	for _, req := range parseGoModRequirements(toolsModData) {
		if req.indirect {
			continue
		}
		var found []string
		for pkg := range licensed {
			if pkg == req.module || strings.HasPrefix(pkg, req.module+"/") {
				found = append(found, pkg)
			}
		}
		slices.Sort(found)
		if len(found) == 0 {
			problems = append(problems, fmt.Sprintf("tools/go.mod requires %s %s, missing from THIRD_PARTY_LICENSES.md (review license and update THIRD_PARTY_LICENSES.md)", req.module, req.version))
			continue
		}
		for _, pkg := range found {
			matched[pkg] = true
			if gotVer := licensed[pkg]; gotVer != req.version {
				problems = append(problems, fmt.Sprintf("%s: tools/go.mod has %s %s, THIRD_PARTY_LICENSES.md has %s (review license changes and update THIRD_PARTY_LICENSES.md)", pkg, req.module, req.version, gotVer))
			}
		}
	}

	for _, deps := range []map[string]string{webPackage.Dependencies, webPackage.DevDependencies} {
		for pkg, version := range deps {
			gotVer, ok := licensed[pkg]
			if !ok {
				problems = append(problems, fmt.Sprintf("web/package.json requires %s %s, missing from THIRD_PARTY_LICENSES.md (review license and update THIRD_PARTY_LICENSES.md)", pkg, version))
				continue
			}
			matched[pkg] = true
			if gotVer != version {
				problems = append(problems, fmt.Sprintf("%s: web/package.json has %s, THIRD_PARTY_LICENSES.md has %s (review license changes and update THIRD_PARTY_LICENSES.md)", pkg, version, gotVer))
			}
		}
	}

	var extra []string
	for pkg := range licensed {
		if !matched[pkg] {
			extra = append(extra, pkg)
		}
	}
	slices.Sort(extra)
	for _, pkg := range extra {
		problems = append(problems, fmt.Sprintf("THIRD_PARTY_LICENSES.md lists %s %s, which is not in go.mod, direct tools/go.mod or web/package.json", pkg, licensed[pkg]))
	}

	return problems, nil
}

func parseDependabotConfig(data []byte) (string, []dependabotUpdateEntry, error) {
	var version string
	var entries []dependabotUpdateEntry
	var current *dependabotUpdateEntry
	inUpdates := false
	entryDashIndent := -1
	entryKeyIndent := -1
	inSchedule := false
	inGroups := false

	unquote := func(s string) string {
		s = strings.TrimSpace(s)
		if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
			return s[1 : len(s)-1]
		}
		return s
	}

	applyEntryKey := func(trimmed string) {
		inSchedule = false
		inGroups = false
		switch {
		case strings.HasPrefix(trimmed, "package-ecosystem:"):
			current.ecosystem = unquote(strings.TrimPrefix(trimmed, "package-ecosystem:"))
		case strings.HasPrefix(trimmed, "directory:"):
			current.directory = unquote(strings.TrimPrefix(trimmed, "directory:"))
		case trimmed == "schedule:":
			inSchedule = true
		case trimmed == "groups:":
			inGroups = true
		}
	}

	for _, rawLine := range strings.Split(string(data), "\n") {
		code, _, _ := strings.Cut(rawLine, "#")
		if strings.TrimSpace(code) == "" {
			continue
		}
		indent := len(code) - len(strings.TrimLeft(code, " "))
		trimmed := strings.TrimSpace(code)

		if indent == 0 && !strings.HasPrefix(trimmed, "- ") {
			current = nil
			inUpdates = trimmed == "updates:"
			entryDashIndent = -1
			entryKeyIndent = -1
			inSchedule = false
			inGroups = false
			if val, ok := strings.CutPrefix(trimmed, "version:"); ok {
				version = unquote(val)
			}
			continue
		}

		if inUpdates && strings.HasPrefix(trimmed, "- ") && (entryDashIndent == -1 || indent == entryDashIndent) {
			entries = append(entries, dependabotUpdateEntry{})
			current = &entries[len(entries)-1]
			entryDashIndent = indent
			entryKeyIndent = indent + 2
			afterDash := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
			applyEntryKey(afterDash)
			continue
		}
		if current == nil {
			continue
		}
		if indent == entryKeyIndent {
			applyEntryKey(trimmed)
			continue
		}
		if indent > entryKeyIndent {
			if inSchedule && strings.HasPrefix(trimmed, "interval:") {
				current.interval = unquote(strings.TrimPrefix(trimmed, "interval:"))
			}
			if inGroups && strings.HasSuffix(trimmed, ":") {
				current.hasGroups = true
			}
		}
	}

	if version == "" {
		return "", nil, fmt.Errorf("missing top-level version")
	}
	return version, entries, nil
}

func checkDependabotConfig(root string) []string {
	// Reference "dependabot.yml" as a literal so scripts/changedpkgs runs this package on config edits.
	cfgPath := filepath.Join(root, ".github", "dependabot.yml")
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return []string{fmt.Sprintf("read .github/dependabot.yml: %v", err)}
	}
	version, entries, err := parseDependabotConfig(data)
	if err != nil {
		return []string{fmt.Sprintf(".github/dependabot.yml: %v", err)}
	}

	var problems []string
	if version != "2" {
		problems = append(problems, fmt.Sprintf(".github/dependabot.yml version = %q, want \"2\"", version))
	}

	type targetKey struct {
		ecosystem string
		directory string
	}
	seen := make(map[targetKey]dependabotUpdateEntry, len(entries))
	for _, entry := range entries {
		key := targetKey{ecosystem: entry.ecosystem, directory: entry.directory}
		seen[key] = entry
		if entry.interval == "" {
			problems = append(problems, fmt.Sprintf(".github/dependabot.yml (%s, %s): missing schedule.interval", entry.ecosystem, entry.directory))
		}
		if entry.ecosystem == "gomod" && !entry.hasGroups {
			problems = append(problems, fmt.Sprintf(".github/dependabot.yml (%s, %s): missing update group configuration", entry.ecosystem, entry.directory))
		}
		if entry.directory == "" || !strings.HasPrefix(entry.directory, "/") {
			problems = append(problems, fmt.Sprintf(".github/dependabot.yml (%s): directory %q must start with '/'", entry.ecosystem, entry.directory))
			continue
		}
		rel := strings.TrimPrefix(entry.directory, "/")
		dirOnDisk := root
		if rel != "" {
			dirOnDisk = filepath.Join(root, filepath.FromSlash(rel))
		}
		if info, err := os.Stat(dirOnDisk); err != nil || !info.IsDir() {
			problems = append(problems, fmt.Sprintf(".github/dependabot.yml (%s): directory %q does not exist on disk", entry.ecosystem, entry.directory))
		}
	}

	required := []targetKey{
		{ecosystem: "gomod", directory: "/"},
		{ecosystem: "gomod", directory: "/tools"},
		{ecosystem: "npm", directory: "/web"},
		{ecosystem: "github-actions", directory: "/"},
		{ecosystem: "docker", directory: "/"},
	}
	for _, req := range required {
		if _, ok := seen[req]; !ok {
			problems = append(problems, fmt.Sprintf(".github/dependabot.yml missing required entry (%s, %s)", req.ecosystem, req.directory))
		}
	}
	return problems
}

func TestGoToolchainVersionAlignment(t *testing.T) {
	for _, problem := range checkToolchainAlignment("../..") {
		t.Error(problem)
	}
}

func TestGoToolchainVersionAlignment_SelfTest(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/app\n\ngo 1.27.4\n")
	write("tools/go.mod", "module example.com/app/tools\n\ngo 1.27.4\n")
	write("Dockerfile", "FROM --platform=$BUILDPLATFORM golang:1.27.4-trixie AS builder\n")
	write("Dockerfile.dev", "FROM golang:1.27.4-trixie\n")

	if probs := checkToolchainAlignment(root); len(probs) != 0 {
		t.Fatalf("aligned fixtures reported problems: %v", probs)
	}

	write("Dockerfile.dev", "FROM golang:1.27.5-trixie\n")
	probs := checkToolchainAlignment(root)
	if len(probs) != 1 || !strings.Contains(probs[0], "Dockerfile.dev") {
		t.Fatalf("mismatched Dockerfile.dev = %v, want mismatch for Dockerfile.dev", probs)
	}
}

func TestNodeToolchainVersionAlignment(t *testing.T) {
	for _, problem := range checkNodeToolchainAlignment("../..") {
		t.Error(problem)
	}
}

func TestNodeToolchainVersionAlignment_SelfTest(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Dockerfile", "FROM --platform=$BUILDPLATFORM node:26-trixie-slim AS web\n")
	write(".github/workflows/ci.yml", "jobs:\n  web:\n    steps:\n      - uses: actions/setup-node@v7\n        with:\n          node-version: 26\n")

	if probs := checkNodeToolchainAlignment(root); len(probs) != 0 {
		t.Fatalf("aligned fixtures reported problems: %v", probs)
	}

	write(".github/workflows/ci.yml", "jobs:\n  web:\n    steps:\n      - uses: actions/setup-node@v7\n        with:\n          node-version: \"26.x\" # aligned major\n")
	if probs := checkNodeToolchainAlignment(root); len(probs) != 0 {
		t.Fatalf("aligned quoted major fixture reported problems: %v", probs)
	}

	write(".github/workflows/ci.yml", "jobs:\n  web:\n    steps:\n      - uses: actions/setup-node@v7\n        with:\n          node-version: 24\n")
	probs := checkNodeToolchainAlignment(root)
	if len(probs) != 1 || !strings.Contains(probs[0], ".github/workflows/ci.yml") {
		t.Fatalf("mismatched ci.yml = %v, want mismatch for .github/workflows/ci.yml", probs)
	}

	write(".github/workflows/ci.yml", "jobs:\n  web:\n    steps:\n      - uses: actions/setup-node@v7\n        with:\n          node-version: lts/*\n")
	probs = checkNodeToolchainAlignment(root)
	if len(probs) != 1 || !strings.Contains(probs[0], "unsupported node-version") {
		t.Fatalf("non-numeric node-version = %v, want unsupported node-version", probs)
	}
}

func TestThirdPartyLicensesSync(t *testing.T) {
	problems, err := checkThirdPartyLicensesSync("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range problems {
		t.Error(problem)
	}
}

func TestThirdPartyLicensesSync_SelfTest(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/app\n\ngo 1.27.4\n\nrequire example.com/a v1.0.0\n\nrequire (\n\texample.com/b v2.0.0 // indirect\n)\n")
	write("tools/go.mod", "module example.com/app/tools\n\ngo 1.27.4\n\nrequire (\n\texample.com/t v0.5.0\n\texample.com/ignored v0.1.0 // indirect\n)\n")
	write("web/package.json", `{"dependencies":{"w":"1.0.0"},"devDependencies":{"@scope/d":"2.0.0"}}`)
	write("THIRD_PARTY_LICENSES.md", strings.Join([]string{
		"## Browser client dependencies",
		"| Package | Version | Purpose | License | Source |",
		"| --- | --- | --- | --- | --- |",
		"| `w` | 1.0.0 | W | MIT | https://example.com/w |",
		"| `@scope/d` | 2.0.0 | D | MIT | https://example.com/d |",
		"",
		"## Direct dependencies",
		"| Package | Version | Purpose | License | Source |",
		"| --- | --- | --- | --- | --- |",
		"| `example.com/a` | v1.0.0 | A | MIT | https://example.com/a |",
		"",
		"## Development tools",
		"| Package | Version | Purpose | License | Source |",
		"| --- | --- | --- | --- | --- |",
		"| `example.com/t/cmd/tool` | v0.5.0 | T | BSD-3-Clause | https://example.com/t |",
		"",
		"## Indirect dependencies",
		"| Package | Version | Purpose | License | Source |",
		"| --- | --- | --- | --- | --- |",
		"| `example.com/b` | v2.0.0 | B | MIT | https://example.com/b |",
		"",
		"## Distribution notices",
		"| Notice | Scope |",
		"| --- | --- |",
		"| `ignored-table-row` | not an inventory section |",
	}, "\n"))

	probs, err := checkThirdPartyLicensesSync(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) != 0 {
		t.Fatalf("synced fixtures reported problems: %v", probs)
	}

	write("go.mod", "module example.com/app\n\ngo 1.27.4\n\nrequire example.com/a v1.1.0\n\nrequire (\n\texample.com/b v2.0.0 // indirect\n)\n")
	probs, err = checkThirdPartyLicensesSync(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) != 1 || !strings.Contains(probs[0], "example.com/a") {
		t.Fatalf("drifted version = %v, want drift for example.com/a", probs)
	}

	write("go.mod", "module example.com/app\n\ngo 1.27.4\n\nrequire example.com/a v1.0.0\n\nrequire (\n\texample.com/b v2.0.0 // indirect\n)\n")
	write("web/package.json", `{"dependencies":{"w":"1.0.1"},"devDependencies":{"@scope/d":"2.0.0"}}`)
	probs, err = checkThirdPartyLicensesSync(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) != 1 || !strings.Contains(probs[0], "web/package.json has 1.0.1") {
		t.Fatalf("drifted npm version = %v, want drift for w", probs)
	}
}

func TestDependabotConfigValid(t *testing.T) {
	for _, problem := range checkDependabotConfig("../..") {
		t.Error(problem)
	}
}

func TestDependabotConfigValid_SelfTest(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(".github/dependabot.yml", `version: 2
updates:
  - package-ecosystem: "gomod"
    directory: "/"
    schedule:
      interval: "weekly"
    groups:
      go-modules:
        patterns: ["*"]
  - package-ecosystem: "gomod"
    directory: "/tools"
    schedule:
      interval: "weekly"
    groups:
      go-tools:
        patterns: ["*"]
  - package-ecosystem: "npm"
    directory: "/web"
    schedule:
      interval: "weekly"
    groups:
      web:
        patterns: ["*"]
  - package-ecosystem: "github-actions"
    directory: "/"
    schedule:
      interval: "weekly"
    groups:
      actions:
        patterns: ["*"]
  - package-ecosystem: "docker"
    directory: "/"
    schedule:
      interval: "weekly"
    groups:
      golang-images:
        patterns: ["golang"]
`)
	if probs := checkDependabotConfig(root); len(probs) != 0 {
		t.Fatalf("valid dependabot fixture reported problems: %v", probs)
	}

	write(".github/dependabot.yml", `version: 2
updates:
- package-ecosystem: "gomod"
  directory: "/"
  schedule:
    interval: "weekly"
  groups:
    go-modules:
      patterns: ["*"]
- package-ecosystem: "gomod"
  directory: "/tools"
  schedule:
    interval: "weekly"
  groups:
    go-tools:
      patterns: ["*"]
- package-ecosystem: "npm"
  directory: "/web"
  schedule:
    interval: "weekly"
- package-ecosystem: "github-actions"
  directory: "/"
  schedule:
    interval: "weekly"
- package-ecosystem: "docker"
  directory: "/"
  schedule:
    interval: "weekly"
`)
	if probs := checkDependabotConfig(root); len(probs) != 0 {
		t.Fatalf("valid dependabot fixture (0-indented sequence, ungrouped non-gomod) reported problems: %v", probs)
	}

	write(".github/dependabot.yml", `version: 2
updates:
  - package-ecosystem: "gomod"
    directory: "/"
    schedule:
      interval: "weekly"
  - package-ecosystem: "gomod"
    directory: "/tools"
    schedule:
      interval: "weekly"
    groups:
      go-tools:
        patterns: ["*"]
  - package-ecosystem: "npm"
    directory: "/web"
    schedule:
      interval: "weekly"
  - package-ecosystem: "github-actions"
    directory: "/"
    schedule:
      interval: "weekly"
  - package-ecosystem: "docker"
    directory: "/"
    schedule:
      interval: "weekly"
`)
	if probs := checkDependabotConfig(root); len(probs) != 1 || !strings.Contains(probs[0], "missing update group configuration") {
		t.Fatalf("ungrouped gomod fixture = %v, want missing update group configuration", probs)
	}

	write(".github/dependabot.yml", `version: 2
updates:
  - package-ecosystem: "gomod"
    directory: "/"
    schedule:
      interval: "weekly"
    groups:
      go-modules:
        patterns: ["*"]
  - package-ecosystem: "gomod"
    directory: "/tools"
    schedule:
      interval: "weekly"
    groups:
      go-tools:
        patterns: ["*"]
  - package-ecosystem: "github-actions"
    directory: "/"
    schedule:
      interval: "weekly"
  - package-ecosystem: "docker"
    directory: "/"
    schedule:
      interval: "weekly"
`)
	if probs := checkDependabotConfig(root); len(probs) != 1 || !strings.Contains(probs[0], "missing required entry (npm, /web)") {
		t.Fatalf("missing npm fixture = %v, want missing required entry (npm, /web)", probs)
	}

	write(".github/dependabot.yml", "version: 2\nupdates:\n  - package-ecosystem: \"gomod\"\n    directory: \"/missing\"\n")
	if probs := checkDependabotConfig(root); len(probs) == 0 {
		t.Fatal("invalid dependabot fixture reported no problems")
	}
}
