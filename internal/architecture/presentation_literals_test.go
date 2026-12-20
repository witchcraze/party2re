package architecture_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTempGoFile(t *testing.T, root, relPath, src string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPresentationLiterals_Errors(t *testing.T) {
	for _, tc := range []struct {
		name string
		file string
		src  string
		want string
	}{
		{
			name: "english errors.New and fmt.Errorf pass",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport (\"errors\"; \"fmt\")\nvar _ = errors.New(\"limit exceeded\")\nvar _ = fmt.Errorf(\"wrap: %w\", errors.New(\"bad\"))\n",
		},
		{
			name: "japanese error in http passes",
			file: "internal/api/http/sample.go",
			src:  "package http\nimport \"errors\"\nvar _ = errors.New(\"これ以上お預かりできません\")\n",
		},
		{
			name: "japanese error in test file passes",
			file: "internal/sample/sample_test.go",
			src:  "package sample\nimport \"errors\"\nvar _ = errors.New(\"これ以上お預かりできません\")\n",
		},
		{
			name: "local parameter shadowing package japanese const passes",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport \"fmt\"\nconst name = \"薬草\"\nfunc f(name string) error { return fmt.Errorf(\"bad: %s\", name) }\n",
		},
		{
			name: "inline errors.New fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport \"errors\"\nvar _ = errors.New(\"これ以上お預かりできません\")\n",
			want: "prohibited Japanese literal in error (\"これ以上お預かりできません\")",
		},
		{
			name: "inline fmt.Errorf fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport \"fmt\"\nfunc f(err error) error { return fmt.Errorf(\"%w: Lv99が必要\", err) }\n",
			want: "prohibited Japanese literal in error (\"%w: Lv99が必要\")",
		},
		{
			name: "file-local const concatenation fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport \"errors\"\nconst msg = \"日本語\"\nvar _ = errors.New(\"prefix: \" + msg)\n",
			want: "prohibited Japanese literal in error (\"prefix: 日本語\")",
		},
		{
			name: "nested fmt.Sprintf inside errors.New fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport (\"errors\"; \"fmt\")\nvar _ = errors.New(fmt.Sprintf(\"日本語 %d\", 1))\n",
			want: "prohibited Japanese literal in error (\"日本語 %d\")",
		},
		{
			name: "ascii prefix concatenated with dynamic fmt.Sprintf fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport (\"errors\"; \"fmt\")\nvar _ = errors.New(\"prefix: \" + fmt.Sprintf(\"日本語 %d\", 1))\n",
			want: "prohibited Japanese literal in error (\"日本語 %d\")",
		},
		{
			name: "ascii prefix concatenated with dynamic fmt.Sprintf referencing japanese const fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport (\"errors\"; \"fmt\")\nconst msg = \"日本語\"\nvar _ = errors.New(\"prefix: \" + fmt.Sprintf(\"%s\", msg))\n",
			want: "prohibited Japanese literal in error (\"日本語\")",
		},
		{
			name: "ignore directive inline passes",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport \"errors\"\nvar _ = errors.New(\"これ以上お預かりできません\") //lint:ignore presentation persisted legacy value\n",
		},
		{
			name: "ignore directive preceding line passes",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport \"errors\"\n//lint:ignore presentation persisted legacy value\nvar _ = errors.New(\"これ以上お預かりできません\")\n",
		},
		{
			name: "ignore directive missing reason fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport \"errors\"\n//lint:ignore presentation\nvar _ = errors.New(\"これ以上お預かりできません\")\n",
			want: "prohibited Japanese literal in error",
		},
		{
			name: "ignore directive blank reason fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport \"errors\"\n//lint:ignore presentation   \nvar _ = errors.New(\"これ以上お預かりできません\")\n",
			want: "prohibited Japanese literal in error",
		},
		{
			name: "wrong ignore directive fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport \"errors\"\n//lint:ignore error-swallow persisted\nvar _ = errors.New(\"これ以上お預かりできません\")\n",
			want: "prohibited Japanese literal in error",
		},
		{
			name: "ignore directive on unrelated earlier line fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport \"errors\"\n//lint:ignore presentation persisted\nvar ok = 1\nvar _ = errors.New(\"これ以上お預かりできません\")\n",
			want: "prohibited Japanese literal in error",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTempGoFile(t, root, tc.file, tc.src)
			got, err := evaluatePresentationLiterals(root, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("unexpected violations: %v", got)
				}
			} else if len(got) != 1 || !strings.Contains(got[0], tc.want) {
				t.Fatalf("want 1 violation containing %q, got %v", tc.want, got)
			}
		})
	}
}

func TestPresentationLiterals_Comparisons(t *testing.T) {
	for _, tc := range []struct {
		name string
		file string
		src  string
		want string
	}{
		{
			name: "english comparisons switch and map keys pass",
			file: "internal/sample/sample.go",
			src:  "package sample\nfunc f(s string, m map[string]int) bool {\n\tswitch s { case \"ok\": }\n\tm[\"k\"] = 1\n\tdelete(m, \"k\")\n\treturn s == \"ok\" && s != \"no\"\n}\n",
		},
		{
			name: "japanese comparisons in http pass",
			file: "internal/api/http/sample.go",
			src:  "package http\nfunc f(s string) bool { return s == \"ギルマス\" }\n",
		},
		{
			name: "struct field literal value passes",
			file: "internal/sample/sample.go",
			src:  "package sample\ntype Item struct { Name string }\nvar _ = Item{Name: \"薬草\"}\n",
		},
		{
			name: "named constant comparison passes",
			file: "internal/sample/sample.go",
			src:  "package sample\nconst StatusExplosion = \"大爆発\"\nfunc f(s string) bool { return s == StatusExplosion }\n",
		},
		{
			name: "rhs equality fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nfunc f(x string) bool { return x == \"ギルマス\" }\n",
			want: "prohibited Japanese literal in comparison (\"ギルマス\")",
		},
		{
			name: "lhs inequality fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nfunc f(x string) bool { return \"ギルマス\" != x }\n",
			want: "prohibited Japanese literal in comparison (\"ギルマス\")",
		},
		{
			name: "tagged switch case fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nfunc f(x string) { switch x { case \"お金がほしい\": } }\n",
			want: "prohibited Japanese literal in comparison (\"お金がほしい\")",
		},
		{
			name: "tagless switch case fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport \"strings\"\nfunc f(s string) { switch { case strings.Contains(s, \"ギルマス\"): } }\n",
			want: "prohibited Japanese literal in comparison (\"ギルマス\")",
		},
		{
			name: "tagless switch case equality reported once",
			file: "internal/sample/sample.go",
			src:  "package sample\nfunc f(s string) { switch { case s == \"ギルマス\": } }\n",
			want: "prohibited Japanese literal in comparison (\"ギルマス\")",
		},
		{
			name: "tagless switch case inequality wrapping call fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport \"strings\"\nfunc f(s string) { switch { case strings.Index(s, \"ギルマス\") != -1: } }\n",
			want: "prohibited Japanese literal in comparison (\"ギルマス\")",
		},
		{
			name: "tagless switch case equality wrapping call fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nimport \"strings\"\nfunc f(s string) { switch { case strings.Count(s, \"ギルマス\") == 1: } }\n",
			want: "prohibited Japanese literal in comparison (\"ギルマス\")",
		},
		{
			name: "tagless switch case equality wrapping dynamic map index fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nfunc fn(s string) string { return s }\nfunc f(m map[string]int) { switch { case m[fn(\"待機中\")] == 1: } }\n",
			want: "prohibited Japanese literal in comparison (\"待機中\")",
		},
		{
			name: "tagless switch case equality wrapping literal map index reported once",
			file: "internal/sample/sample.go",
			src:  "package sample\nfunc f(m map[string]int) { switch { case m[\"待機中\"] == 1: } }\n",
			want: "prohibited Japanese literal in comparison (\"待機中\")",
		},
		{
			name: "map literal key fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nvar _ = map[string]int{\"待機中\": 1}\n",
			want: "prohibited Japanese literal in comparison (\"待機中\")",
		},
		{
			name: "named map literal key fails",
			file: "internal/sample/sample.go",
			src:  "package sample\ntype MyMap map[string]int\nvar _ = MyMap{\"待機中\": 1}\n",
			want: "prohibited Japanese literal in comparison (\"待機中\")",
		},
		{
			name: "map index lookup fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nfunc f(m map[string]int) int { return m[\"待機中\"] }\n",
			want: "prohibited Japanese literal in comparison (\"待機中\")",
		},
		{
			name: "map delete fails",
			file: "internal/sample/sample.go",
			src:  "package sample\nfunc f(m map[string]int) { delete(m, \"待機中\") }\n",
			want: "prohibited Japanese literal in comparison (\"待機中\")",
		},
		{
			name: "ignore directive inline on comparison passes",
			file: "internal/sample/sample.go",
			src:  "package sample\nfunc f(x string) bool { return x == \"ギルマス\" } //lint:ignore presentation persisted legacy value\n",
		},
		{
			name: "ignore directive preceding map key passes",
			file: "internal/sample/sample.go",
			src:  "package sample\nvar _ = map[string]int{\n\t//lint:ignore presentation persisted legacy value\n\t\"待機中\": 1,\n}\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTempGoFile(t, root, tc.file, tc.src)
			got, err := evaluatePresentationLiterals(root, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("unexpected violations: %v", got)
				}
			} else if len(got) != 1 || !strings.Contains(got[0], tc.want) {
				t.Fatalf("want 1 violation containing %q, got %v", tc.want, got)
			}
		})
	}
}

func TestPresentationLiterals_CmdParty2(t *testing.T) {
	for _, tc := range []struct {
		name string
		file string
		src  string
		want string
	}{
		{
			name: "english literal passes",
			file: "cmd/party2/wire.go",
			src:  "package main\nconst msg = \"gold arrived\"\n",
		},
		{
			name: "japanese comment passes",
			file: "cmd/party2/wire.go",
			src:  "package main\n// お金が届いています\nconst msg = \"gold arrived\"\n",
		},
		{
			name: "japanese literal in test file passes",
			file: "cmd/party2/wire_test.go",
			src:  "package main\nconst msg = \"お金が届いています\"\n",
		},
		{
			name: "japanese literal in production file fails",
			file: "cmd/party2/wire.go",
			src:  "package main\nconst msg = \"お金が届いています\"\n",
			want: "prohibited Japanese literal in cmd (\"お金が届いています\")",
		},
		{
			name: "ignore directive inline passes",
			file: "cmd/party2/wire.go",
			src:  "package main\nconst msg = \"お金が届いています\" //lint:ignore presentation persisted legacy value\n",
		},
		{
			name: "ignore directive preceding line passes",
			file: "cmd/party2/wire.go",
			src:  "package main\n//lint:ignore presentation persisted legacy value\nconst msg = \"お金が届いています\"\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTempGoFile(t, root, tc.file, tc.src)
			got, err := evaluatePresentationLiterals(root, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("unexpected violations: %v", got)
				}
			} else if len(got) != 1 || !strings.Contains(got[0], tc.want) {
				t.Fatalf("want 1 violation containing %q, got %v", tc.want, got)
			}
		})
	}
}

func TestPresentationLiterals_AllowlistRatchet(t *testing.T) {
	site := presentationLiteralSite{Kind: "error", File: "internal/sample/sample.go", Literal: "これ以上お預かりできません"}

	t.Run("exact match passes", func(t *testing.T) {
		root := t.TempDir()
		writeTempGoFile(t, root, site.File, "package sample\nimport \"errors\"\nvar _ = errors.New(\"これ以上お預かりできません\")\n")
		got, err := evaluatePresentationLiterals(root, map[presentationLiteralSite]string{site: "#1234"})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Fatalf("unexpected violations: %v", got)
		}
	})

	t.Run("stale allowlist entry fails", func(t *testing.T) {
		root := t.TempDir()
		writeTempGoFile(t, root, site.File, "package sample\nimport \"errors\"\nvar _ = errors.New(\"fixed\")\n")
		got, err := evaluatePresentationLiterals(root, map[presentationLiteralSite]string{site: "#1234"})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || !strings.Contains(got[0], "stale allowlist entry") {
			t.Fatalf("want stale allowlist entry violation, got %v", got)
		}
	})

	t.Run("duplicate occurrence fails", func(t *testing.T) {
		root := t.TempDir()
		writeTempGoFile(t, root, site.File, "package sample\nimport \"errors\"\nvar a = errors.New(\"これ以上お預かりできません\")\nvar b = errors.New(\"これ以上お預かりできません\")\n")
		got, err := evaluatePresentationLiterals(root, map[presentationLiteralSite]string{site: "#1234"})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || !strings.Contains(got[0], "prohibited Japanese literal") {
			t.Fatalf("want 1 duplicate violation, got %v", got)
		}
	})

	t.Run("invalid issue reference fails", func(t *testing.T) {
		root := t.TempDir()
		writeTempGoFile(t, root, site.File, "package sample\nimport \"errors\"\nvar _ = errors.New(\"これ以上お預かりできません\")\n")
		got, err := evaluatePresentationLiterals(root, map[presentationLiteralSite]string{site: "1234"})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || !strings.Contains(got[0], "invalid allowlist entry") {
			t.Fatalf("want invalid allowlist entry violation, got %v", got)
		}
	})
}
