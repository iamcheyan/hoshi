package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/iamcheyan/hoshi/internal/chat"
)

func TestRevisionLineEdits(t *testing.T) {
	tests := []struct{ name, initial, edits, want string }{
		{"first", "a\nb\n", `[{"type":"insert_before","line":1,"new_text":"x"}]`, "x\na\nb\n"},
		{"end", "a\nb", `[{"type":"insert_after","line":2,"new_text":"x"}]`, "a\nb\nx"},
		{"endLF", "a\nb\n", `[{"type":"insert_after","line":2,"new_text":"x"}]`, "a\nb\nx\n"},
		{"empty", "", `[{"type":"insert_after","line":1,"new_text":"π"}]`, "π"},
		{"emptyBefore", "", `[{"type":"insert_before","line":1,"new_text":"π\n"}]`, "π\n"},
		{"single", "a\nb", `[{"type":"replace_lines","start_line":2,"end_line":2,"new_text":"c"}]`, "a\nc"},
		{"blank", "a\nb\n", `[{"type":"replace_lines","start_line":1,"end_line":1,"new_text":"\n"}]`, "\nb\n"},
		{"delete all", "a\nb\n", `[{"type":"delete_lines","start_line":1,"end_line":2}]`, ""},
		{"delete one", "a\nb\n", `[{"type":"delete_lines","start_line":1,"end_line":1}]`, "b\n"},
		{"empty replacement", "a\nb\n", `[{"type":"replace_lines","start_line":1,"end_line":1,"new_text":""}]`, "b\n"},
		{"mixed", "\ufeffa\r\nb\r\nc\r\nd\nlast",
			`[{"type":"insert_after","line":5,"new_text":"終"},{"type":"delete_lines","start_line":2,"end_line":2},{"type":"replace_lines","start_line":3,"end_line":4,"new_text":"\t α\nx"}]`,
			"\ufeffa\r\n\t α\r\nx\r\nlast\n終"},
		{"scoped text", "a\na\n", `[{"type":"replace_text","start_line":2,"end_line":2,"oldText":"a","new_text":"b"}]`, "a\nb\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := editFixture(t, tc.initial)
			result := runRevisionTestEdit(t, path, fileRevision(tc.initial), tc.edits)
			if result.Status != "success" || result.Previous != fileRevision(tc.initial) || result.Revision != fileRevision(tc.want) || !strings.Contains(result.Diff, "@@") {
				t.Fatalf("result: %+v", result)
			}
			checkEditFile(t, path, tc.want)
			if result.Added == nil || result.Removed == nil {
				t.Fatal("missing line statistics")
			}
		})
	}
}

func TestRevisionEditRejectsInvalidBatch(t *testing.T) {
	const original = "a\nb\nc\n"
	for _, tc := range []struct{ edits, status string }{
		{`[{"type":"delete_lines","start_line":0,"end_line":1}]`, "invalid_range"},
		{`[{"type":"delete_lines","start_line":2,"end_line":1}]`, "invalid_range"},
		{`[{"type":"delete_lines","start_line":1,"end_line":4}]`, "invalid_range"},
		{`[{"type":"delete_lines","start_line":1,"end_line":2},{"type":"delete_lines","start_line":2,"end_line":3}]`, "overlapping_edits"},
		{`[{"type":"insert_after","line":1,"new_text":"x"},{"type":"insert_before","line":2,"new_text":"y"}]`, "overlapping_edits"},
		{`[{"type":"delete_lines","start_line":1,"end_line":2},{"type":"replace_text","start_line":3,"end_line":3,"oldText":"b","new_text":"x"}]`, "text_not_found"},
		{`[{"type":"replace_text","oldText":"a","new_text":null}]`, "invalid_arguments"},
	} {
		path := editFixture(t, original)
		result := runRevisionTestEdit(t, path, fileRevision(original), tc.edits)
		if result.Status != tc.status || result.Applied != 0 {
			t.Fatalf("%s: %+v", tc.edits, result)
		}
		checkEditFile(t, path, original)
	}
	path := filepath.Join(t.TempDir(), "missing")
	if got := runRevisionTestEdit(t, path, fileRevision(original), `[{"type":"insert_before","line":1,"new_text":"x"}]`); got.Status != "file_not_found" {
		t.Fatalf("missing file: %+v", got)
	}
}

func TestRevisionReadAndRecovery(t *testing.T) {
	chdirTempWorkspace(t)
	const original = "a\r\nb\r\nc\r\n"
	path := editFixture(t, original)
	raw, _ := json.Marshal(map[string]any{"path": path, "offset": 2, "limit": 1})
	limits := normalToolLimits
	limits.allowOutside = true
	read, err := runReadTool(context.Background(), string(raw), limits)
	for _, want := range []string{fileRevision(original), "Total lines: 3", "Range: 2-2", "2 | b"} {
		if err != nil || !strings.Contains(read, want) {
			t.Fatalf("read: %v %q", err, read)
		}
	}
	// Simulate an external writer changing both the target line and a faraway line.
	current := "a\r\nnew\r\nc\r\n" + strings.Repeat("z", 5000)
	if err := os.WriteFile(path, []byte(current), 0600); err != nil {
		t.Fatal(err)
	}
	edits := `[{"type":"replace_lines","start_line":2,"end_line":2,"new_text":"x"}]`
	for attempt := 0; attempt < 2; attempt++ {
		result := runRevisionTestEdit(t, path, fileRevision(original), edits)
		if result.Status != "revision_mismatch" || result.Revision != fileRevision(current) || len(result.Candidates) != 1 ||
			result.Candidates[0].Start != 1 || !strings.Contains(result.Candidates[0].Content, "new") ||
			!result.Candidates[0].Truncated || len(result.Candidates[0].Content) > 1200 ||
			strings.Contains(result.Message, "already made no progress") != (attempt == 1) {
			t.Fatalf("recovery: %+v", result)
		}
	}
	edit := runRevisionTestEdit(t, path, fileRevision(current), edits)
	replay := runRevisionTestEdit(t, path, fileRevision(current), edits)
	noop := runRevisionTestEdit(t, path, edit.Revision, edits)
	if edit.Status != "success" || edit.Applied != 1 || replay.Status != "already_applied" || replay.Applied != 0 ||
		noop.Status != "no_op" || noop.Applied != 0 || len(edit.Updated) != 1 || !strings.Contains(edit.Updated[0].Content, "x") ||
		edit.Added == nil || *edit.Added != 1 || edit.Removed == nil || *edit.Removed != 1 {
		t.Fatalf("success=%+v replay=%+v no_op=%+v", edit, replay, noop)
	}
}

func TestRevisionConcurrentEditsAndAtomicFailure(t *testing.T) {
	path := editFixture(t, "a\n")
	alias := filepath.Join(filepath.Dir(path), "alias")
	if err := os.Symlink(path, alias); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	results := make(chan string, 2)
	var wg sync.WaitGroup
	for i, p := range []string{path, alias} {
		wg.Go(func() {
			out, _ := runEditTool(context.Background(), revisionEditArgs(p, fileRevision("a\n"), fmt.Sprintf(`[{"type":"replace_lines","start_line":1,"end_line":1,"new_text":"value%d"}]`, i)))
			var result editResult
			_ = json.Unmarshal([]byte(out.Text), &result)
			results <- result.Status
		})
	}
	wg.Wait()
	first, second := <-results, <-results
	if !(first == "success" && second == "revision_mismatch" || second == "success" && first == "revision_mismatch") {
		t.Fatalf("statuses %s, %s", first, second)
	}
	original, st, err := readEditFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := commitEdit(ctx, path, path, st, original, "changed"); !errors.Is(err, context.Canceled) {
		t.Fatalf("commit: %v", err)
	}
	checkEditFile(t, path, original)
	temps, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".hoshi-edit-*"))
	if len(temps) != 0 {
		t.Fatalf("temporary files: %v", temps)
	}
	if err := os.WriteFile(path, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := commitEdit(context.Background(), path, path, st, original, "changed"); !errors.Is(err, errEditRace) {
		t.Fatalf("commit: %v", err)
	}
	checkEditFile(t, path, "external")
}

func TestRevisionPermissionAndHardLinks(t *testing.T) {
	path := editFixture(t, "a")
	const edits = `[{"type":"replace_lines","start_line":1,"end_line":1,"new_text":"b"}]`
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	if f, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
		f.Close()
		t.Log("test user can open a read-only file; permission check skipped")
	} else {
		if got := runRevisionTestEdit(t, path, fileRevision("a"), edits); got.Status != "permission_denied" {
			t.Fatalf("%+v", got)
		}
		checkEditFile(t, path, "a")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, path+".link"); err != nil {
		t.Skip(err)
	}
	if got := runRevisionTestEdit(t, path, fileRevision("a"), edits); got.Status != "write_failed" {
		t.Fatalf("%+v", got)
	}
	checkEditFile(t, path, "a")
	checkEditFile(t, path+".link", "a")
}

func TestEditAuthorizationRunsOnResolvedPath(t *testing.T) {
	path := editFixture(t, "a")
	other := editFixture(t, "b")
	link := filepath.Join(filepath.Dir(path), "alias")
	if err := os.Symlink(path, link); err != nil {
		t.Skip(err)
	}
	out, err := fullToolHandlerWithApproval(context.Background(), chat.ToolCall{Name: "edit", Arguments: revisionEditArgs(link, fileRevision("a"),
		`[{"type":"replace_lines","start_line":1,"end_line":1,"new_text":"c"}]`)}, func(_ context.Context, call chat.ToolCall) error {
		args, _ := fullToolObject(call.Arguments)
		got, _ := fullToolString(args, "path")
		want, _ := filepath.EvalSymlinks(path)
		if got != want {
			t.Fatalf("approved %s want %s", got, want)
		}
		if err := os.Remove(link); err != nil {
			return err
		}
		return os.Symlink(other, link)
	})
	if err == nil || !strings.Contains(out.Text, "concurrent_modification") {
		t.Fatalf("%s %v", out.Text, err)
	}
	checkEditFile(t, path, "a")
	checkEditFile(t, other, "b")
}

func revisionEditArgs(path, revision, edits string) string {
	data, _ := json.Marshal(map[string]any{"path": path, "revision": revision, "edits": json.RawMessage(edits)})
	return string(data)
}

func runRevisionTestEdit(t *testing.T, path, revision, edits string) editResult {
	t.Helper()
	out, err := runEditTool(context.Background(), revisionEditArgs(path, revision, edits))
	var result editResult
	if e := json.Unmarshal([]byte(out.Text), &result); e != nil {
		t.Fatalf("edit response: %q %v (%v)", out.Text, err, e)
	}
	if (err == nil) != (result.Status == "success" || result.Status == "no_op" || result.Status == "already_applied") ||
		(out.Delta != nil) != (result.Status == "success") {
		t.Fatalf("inconsistent response: %+v %v", result, err)
	}
	return result
}

func editFixture(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func checkEditFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("got %q, want %q: %v", got, want, err)
	}
}

func TestRevisionSparseEditsProduceActualDiff(t *testing.T) {
	original := "start\n" + strings.Repeat("middle\n", 5000) + "end\n"
	path := editFixture(t, original)
	result := runRevisionTestEdit(t, path, fileRevision(original),
		`[{"type":"insert_before","line":1,"new_text":"new first"},{"type":"replace_lines","start_line":5002,"end_line":5002,"new_text":"new last"}]`)
	checkEditFile(t, path, "new first\nstart\n"+strings.Repeat("middle\n", 5000)+"new last\n")
	if result.DiffOmitted || strings.Count(result.Diff, "@@ -") != 2 || !strings.Contains(result.Diff, "-end\n+new last") ||
		result.Added == nil || *result.Added != 2 || result.Removed == nil || *result.Removed != 1 ||
		len(result.Updated) != 2 || result.Updated[1].End != 5003 {
		t.Fatalf("sparse edit result: %+v", result)
	}
}
