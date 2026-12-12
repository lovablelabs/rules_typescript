package test_filter_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mikn/rules_typescript/tests/verify"
)

// The filter opens with `-`, which vitest reads as a flag unless it is joined to --testNamePattern.
func TestFilterRunsOnlyTheMatchingCase(t *testing.T) {
	launcher := verify.New(t).File("tests/vitest/test_filter/filtered_test_test_launcher")
	if !launcher.Exists() {
		t.FailNow()
	}
	report := filepath.Join(t.TempDir(), "report.json")
	cmd := exec.Command(launcher.Abs(), "--reporter=json", "--outputFile="+report)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains([]string{"TESTBRIDGE_TEST_ONLY", "TEST_TMPDIR", "XML_OUTPUT_FILE",
			"TEST_SHARD_INDEX", "TEST_TOTAL_SHARDS", "TEST_SHARD_STATUS_FILE"}, name)
	})
	cmd.Env = append(cmd.Env, "TESTBRIDGE_TEST_ONLY=-selected", "TEST_TMPDIR="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("filtered_test failed: %v\n%s", err, out)
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		TestResults []struct {
			AssertionResults []struct {
				Title  string `json:"title"`
				Status string `json:"status"`
			} `json:"assertionResults"`
		} `json:"testResults"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	ran := []string{}
	for _, file := range parsed.TestResults {
		for _, result := range file.AssertionResults {
			if result.Status == "passed" {
				ran = append(ran, result.Title)
			}
		}
	}
	if !slices.Equal(ran, []string{"-selected case"}) {
		t.Errorf("cases that ran = %q, want only %q\n%s", ran, "-selected case", data)
	}
}
