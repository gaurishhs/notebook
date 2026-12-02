package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the storage statements in PostgreSQL even on systems without sockets.
func TestPostgresStorage(t *testing.T) {
	for _, bin := range []string{"initdb", "postgres"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s missing", bin)
		}
	}
	data := filepath.Join(t.TempDir(), "cluster")
	if out, err := exec.Command("initdb", "-D", data, "--no-locale", "-A", "trust").CombinedOutput(); err != nil {
		t.Fatalf("initdb: %v %s", err, out)
	}
	run := func(sql string) string {
		cmd := exec.Command("postgres", "--single", "-D", data, "postgres")
		cmd.Stdin = strings.NewReader(strings.ReplaceAll(sql, "\n", " ") + "\n")
		out, err := cmd.CombinedOutput()
		if err != nil || strings.Contains(string(out), "ERROR:") {
			t.Fatalf("postgres: %v %s", err, out)
		}
		return string(out)
	}
	run(fmt.Sprintf(`%s; PREPARE push AS %s;
 EXECUTE push('note','a','{"cipher":"old"}');
 EXECUTE push('note','a','{"cipher":"new"}');
 EXECUTE push('note','a','{"cipher":"new"}');`, schema, upsertSQL))
	out := run("SELECT count(*) || ':' || max(payload->>'cipher') AS observed FROM nn_item;")
	if !strings.Contains(out, "1:new") {
		t.Fatal(out)
	}
}
