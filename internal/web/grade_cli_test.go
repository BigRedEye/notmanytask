package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGradeCLI(t *testing.T) {
	s, r := gradeServer(t)
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)
	alice := gradeStudent(t, s, "alice", 1)
	cookie := studentCookie(t, s, alice)
	gradeStudent(t, s, "bob", 2)
	if err := s.db.AddOverride("alice", "exercise", 70, "success"); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	nmt := filepath.Join(dir, "nmt")
	if out, err := exec.Command("go", "build", "-buildvcs=false", "-o", nmt, "../../cmd/nmt").CombinedOutput(); err != nil {
		t.Fatalf("building nmt: %v\n%s", err, out)
	}
	run := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(nmt, args...)
		cmd.Env = append(os.Environ(), "NOTMANYTASK_ENDPOINT="+server.URL, "NOTMANYTASK_TOKEN=teacher")
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("nmt %v: %v\n%s", args, err, out)
		}
		return string(out)
	}

	first := filepath.Join(dir, "first.csv")
	if err := os.WriteFile(first, []byte("login,score\nalice,7\nbob,0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	preview := run("", "grade", "import", "--task", "exam_first", "--dry-run", first)
	if !strings.Contains(preview, "alice\texam_first\tpending (default)\t7") {
		t.Fatalf("wrong preview: %s", preview)
	}
	if records, err := s.db.ListUserOverrides("alice"); err != nil || len(records) != 1 {
		t.Fatalf("dry run wrote grades: %+v, %v", records, err)
	}
	run("", "grade", "import", "--task", "exam_first", first)

	// Read all three views after each write, without clearing the standings cache.
	check := func(mark int, second, status string) {
		t.Helper()
		dump := run("", "--endpoint", server.URL, "dump", "standings", "--group", "hse")
		want := fmt.Sprintf("\t%d\t70\t7\t%s\tscored\t%s\n", mark, second, status)
		if !strings.Contains(dump, want) || !strings.Contains(dump, "\t0\t0\t0\t0\tscored\tauto\n") {
			t.Fatalf("unexpected dump, want Alice %q and Bob unchanged: %s", want, dump)
		}
		for _, path := range []string{"/standings/hse", "/"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			if path == "/" {
				req.AddCookie(cookie)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			page := w.Body.String()
			want := fmt.Sprintf("Final mark: %d / 10", mark)
			if path != "/" {
				_, page, _ = strings.Cut(page, "alice")
				page, _, _ = strings.Cut(page, "</tr>")
				want = fmt.Sprintf("<td>%d</td>", mark)
			}
			if w.Code != 200 || !strings.Contains(page, want) {
				t.Fatalf("expected %q on %s, got HTTP %d: %s", want, path, w.Code, page)
			}
		}
	}

	check(7, "7", "auto")
	run("", "grade", "set", "--user", "alice", "--task", "exam_second", "--pending")
	check(0, "pending", "pending")
	run("", "grade", "set", "--user", "alice", "--task", "exam_second", "--score", "0")
	check(5, "0", "scored")
	run("", "grade", "reset", "--user", "alice", "--task", "exam_second")
	check(7, "7", "auto")
	run("login,task,score\nalice,exam_first,7\nalice,exam_second,10\n", "grade", "import", "-")
	check(8, "10", "scored")
}
