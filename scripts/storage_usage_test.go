package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStorageUsageCompare(t *testing.T) {
	t.Parallel()
	compare := func(t *testing.T, before, after string) (string, error) {
		t.Helper()
		dir := t.TempDir()
		b, a := filepath.Join(dir, "before.tsv"), filepath.Join(dir, "after.tsv")
		for path, content := range map[string]string{b: before, a: after} {
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		out, err := exec.Command("bash", "storage_usage.sh", "compare", b, a).CombinedOutput()
		return string(out), err
	}

	// Two days apart: deleted rows leave reusable space and no smaller files, one table is new and one is dropped.
	out, err := compare(t,
		"time\t0\nsql.data\t1000\nsql.reusable\t0\ntable.runs.data\t500\ntable.runs.rows\t50\ntable.old.data\t7\nvalkey.used_memory\t900\ndisk.mariadb.used\t600\ndisk.mariadb.free\t10000\ndisk.valkey.free\t4000\n",
		"time\t172800\nsql.data\t3000\nsql.reusable\t400\ntable.runs.data\t100\ntable.runs.rows\t0\ntable.new.data\t9\nvalkey.used_memory\t700\ndisk.mariadb.used\t600\ndisk.mariadb.free\t8000\ndisk.valkey.free\t4500\n")
	if err != nil {
		t.Fatalf("compare: %v\n%s", err, out)
	}
	for _, want := range []string{
		"sql.data\t1000\t3000\t2000\t1000\n",
		"sql.reusable\t0\t400\t400\t200\n",
		"table.runs.data\t500\t100\t-400\t-200\n",
		"disk.mariadb.used\t600\t600\t0\t0\n",
		"table.runs.rows\t50\t0\t-50\t-25\n",
		"table.new.data\t-\t9\t-\t-\n",
		"table.old.data\t7\t-\t-\t-\n",
		"valkey.used_memory\t900\t700\t-200\t-100\n",
		"days_until_full.mariadb\t-\t8\t-\t-\n",
		"days_until_full.valkey\t-\tno growth\t-\t-\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	same := "time\t5\nsql.data\t1\n"
	if out, err := compare(t, same, same); err == nil {
		t.Errorf("compare accepted files taken at the same time:\n%s", out)
	}
	for _, files := range [][2]string{{"sql.data\t1\n", same}, {same, "sql.data\t1\n"}, {"", same}} {
		if out, err := compare(t, files[0], files[1]); err == nil || !strings.Contains(out, "need a time line") {
			t.Errorf("compare %q: err %v, output:\n%s", files, err, out)
		}
	}

	bad, err := exec.Command("bash", "storage_usage.sh", "comprae").CombinedOutput()
	if err == nil || !strings.HasPrefix(string(bad), "Usage:") {
		t.Errorf("unknown argument: err %v, output:\n%s", err, bad)
	}
}
