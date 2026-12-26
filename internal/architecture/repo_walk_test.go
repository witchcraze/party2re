package architecture_test

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// repoBaselineSkipDirs are always skipped at directory boundaries during
// repo-wide lint walks, even in temporary fixtures without a .gitignore file.
var repoBaselineSkipDirs = map[string]bool{
	".git":       true,
	"vendor":     true,
	".cache":     true,
	".worktrees": true,
}

type gitignoreRule struct {
	pattern  string
	anchored bool
	dirOnly  bool
	negated  bool
}

type repoIgnoreMatcher struct {
	rulesByDir map[string][]gitignoreRule
}

func newRepoIgnoreMatcher() *repoIgnoreMatcher {
	return &repoIgnoreMatcher{rulesByDir: make(map[string][]gitignoreRule)}
}

func (m *repoIgnoreMatcher) loadDir(dirPath, relDir string) error {
	data, err := os.ReadFile(filepath.Join(dirPath, ".gitignore"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	rules := parseGitignore(string(data))
	if len(rules) > 0 {
		m.rulesByDir[relDir] = rules
	}
	return nil
}

func parseGitignore(content string) []gitignoreRule {
	var rules []gitignoreRule
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimRight(rawLine, " \t\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var r gitignoreRule
		if strings.HasPrefix(line, "!") {
			r.negated = true
			line = line[1:]
		} else if strings.HasPrefix(line, `\#`) || strings.HasPrefix(line, `\!`) {
			line = line[1:]
		}
		if strings.HasSuffix(line, "/") {
			r.dirOnly = true
			line = strings.TrimRight(line, "/")
		}
		if line == "" {
			continue
		}
		if strings.Contains(line, "/") {
			r.anchored = true
			line = strings.TrimLeft(line, "/")
		}
		r.pattern = line
		rules = append(rules, r)
	}
	return rules
}

func (m *repoIgnoreMatcher) isIgnored(relSlash string, isDir bool) bool {
	ignored := false
	// Evaluate ancestor .gitignore files from repo root down to parent directory.
	ancestors := []string{""}
	for i := 0; i < len(relSlash); i++ {
		if relSlash[i] == '/' {
			ancestors = append(ancestors, relSlash[:i])
		}
	}
	for _, base := range ancestors {
		rules := m.rulesByDir[base]
		if len(rules) == 0 {
			continue
		}
		subRel := relSlash
		if base != "" {
			subRel = strings.TrimPrefix(relSlash, base+"/")
		}
		for _, r := range rules {
			if r.dirOnly && !isDir {
				continue
			}
			if r.matches(subRel) {
				ignored = !r.negated
			}
		}
	}
	return ignored
}

func (r gitignoreRule) matches(subRel string) bool {
	if !r.anchored {
		ok, err := path.Match(r.pattern, path.Base(subRel))
		return err == nil && ok
	}
	return matchGlobSegments(strings.Split(r.pattern, "/"), strings.Split(subRel, "/"))
}

func matchGlobSegments(pat, name []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for len(pat) > 1 && pat[1] == "**" {
				pat = pat[1:]
			}
			if len(pat) == 1 {
				return len(name) > 0
			}
			for i := 0; i <= len(name); i++ {
				if matchGlobSegments(pat[1:], name[i:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 {
			return false
		}
		ok, err := path.Match(pat[0], name[0])
		if err != nil || !ok {
			return false
		}
		pat = pat[1:]
		name = name[1:]
	}
	return len(name) == 0
}

// walkRepoDir walks repoRoot with filepath.WalkDir, returning filepath.SkipDir
// at directory boundaries for .git, vendor, .cache, .worktrees, and directories
// matched by .gitignore files.
func walkRepoDir(repoRoot string, fn fs.WalkDirFunc) error {
	cleanRoot := filepath.Clean(repoRoot)
	matcher := newRepoIgnoreMatcher()

	return filepath.WalkDir(cleanRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fn(p, d, err)
		}
		if p == cleanRoot {
			if d.IsDir() {
				if loadErr := matcher.loadDir(p, ""); loadErr != nil {
					return loadErr
				}
			}
			return fn(p, d, nil)
		}

		rel, relErr := filepath.Rel(cleanRoot, p)
		if relErr != nil {
			return relErr
		}
		relSlash := filepath.ToSlash(rel)

		if d.IsDir() {
			if repoBaselineSkipDirs[d.Name()] || matcher.isIgnored(relSlash, true) {
				return filepath.SkipDir
			}
			if loadErr := matcher.loadDir(p, relSlash); loadErr != nil {
				return loadErr
			}
			return fn(p, d, nil)
		}

		if matcher.isIgnored(relSlash, false) {
			return nil
		}
		return fn(p, d, nil)
	})
}

func TestWalkRepoDirSkipsBaselineAndGitignoredDirs(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write(".gitignore", strings.Join([]string{
		"# comment",
		"local-checkout/",
		"/generated/",
		"nested/**/scratch/",
		"/partial/*",
		"!/partial/keep/",
		"tree/**",
		"!tree/keep.txt",
	}, "\n")+"\n")
	write("web/.gitignore", "/node_modules/\n/dist/*\n!/dist/.gitkeep\n")

	// Files that must be visited.
	write("README.md", "# root\n")
	write("internal/app/main.go", "package app\n")
	write("sub/generated/kept.go", "package kept\n") // anchored /generated/ must not skip nested sub/generated
	write("partial/keep/ok.go", "package keep\n")
	write("tree/keep.txt", "keep\n")
	write("tree/drop.txt", "drop\n")
	write("web/src/app.ts", "export {}\n")
	write("web/dist/.gitkeep", "")

	// Directories that must be skipped via filepath.SkipDir.
	skippedDirs := []string{
		".git",
		"vendor",
		".cache",
		".worktrees",
		"local-checkout",
		"deep/local-checkout",
		"generated",
		"nested/a/b/scratch",
		"partial/drop",
		"tree/sub",
		"web/node_modules",
		"web/dist/assets",
	}
	for _, dir := range skippedDirs {
		write(dir+"/probe.go", "package ignored\n")
		// Dangling symlinks prove walkRepoDir skips at the directory boundary without descending.
		if err := os.Symlink("nonexistent-target.go", filepath.Join(root, filepath.FromSlash(dir), "dangling.go")); err != nil {
			t.Logf("symlink unsupported: %v", err)
		}
	}

	var visitedFiles []string
	var visitedDirs []string
	err := walkRepoDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			visitedDirs = append(visitedDirs, relSlash)
		} else {
			visitedFiles = append(visitedFiles, relSlash)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walkRepoDir failed: %v", err)
	}

	for _, dir := range skippedDirs {
		if slices.Contains(visitedDirs, dir) {
			t.Errorf("skipped directory %q was visited", dir)
		}
		probe := dir + "/probe.go"
		if slices.Contains(visitedFiles, probe) {
			t.Errorf("file inside skipped directory %q was visited", probe)
		}
	}

	for _, wantFile := range []string{
		"README.md",
		"internal/app/main.go",
		"sub/generated/kept.go",
		"partial/keep/ok.go",
		"tree/keep.txt",
		"web/src/app.ts",
		"web/dist/.gitkeep",
	} {
		if !slices.Contains(visitedFiles, wantFile) {
			t.Errorf("expected file %q to be visited; visited = %v", wantFile, visitedFiles)
		}
	}
	if slices.Contains(visitedFiles, "tree/drop.txt") {
		t.Errorf("ignored file %q was visited", "tree/drop.txt")
	}
}
