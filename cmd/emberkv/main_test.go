package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abishekp123/emberkv"
)

func TestCLIWorkflow(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "db")
	for _, tc := range []struct {
		args   []string
		output string
	}{
		{[]string{"-cmd", "set", "-key", "a", "-value", "one"}, ""},
		{[]string{"-cmd", "get", "-key", "a"}, "one\n"},
		{[]string{"-cmd", "set", "-key", "empty", "-value", ""}, ""},
		{[]string{"-cmd", "get", "-key", "empty"}, "\n"},
		{[]string{"-cmd", "compact"}, ""},
		{[]string{"-cmd", "get", "-key", "a"}, "one\n"},
		{[]string{"-cmd", "delete", "-key", "a"}, ""},
		{[]string{"-cmd", "get", "-key", "a"}, "<missing>\n"},
	} {
		var out, stderr bytes.Buffer
		code := run(append([]string{"-dir", dir}, tc.args...), &out, &stderr)
		if code != 0 || out.String() != tc.output || stderr.Len() != 0 {
			t.Fatalf("%v: code=%d out=%q stderr=%q", tc.args, code, out.String(), stderr.String())
		}
	}
}

func TestCLIInvalidArgumentsDoNotCreateDatabase(t *testing.T) {
	for _, args := range [][]string{
		{"-cmd", "unknown"}, {"-cmd", "set"}, {"-cmd", "get"}, {"-cmd", "delete"},
		{"-cmd", "compact", "unexpected"}, {"-invalid-flag"},
	} {
		dir := filepath.Join(t.TempDir(), "db")
		var out, stderr bytes.Buffer
		if code := run(append([]string{"-dir", dir}, args...), &out, &stderr); code != 2 || stderr.Len() == 0 {
			t.Fatalf("args=%v code=%d stderr=%q", args, code, stderr.String())
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("invalid command created database: %v", err)
		}
	}
	var out, stderr bytes.Buffer
	if code := run([]string{"-cmd", "get"}, &out, &stderr); code != 2 {
		t.Fatalf("missing dir code=%d", code)
	}
	if code := run([]string{"-h"}, &out, &stderr); code != 0 {
		t.Fatalf("help code=%d", code)
	}
}

func TestCLIOpenFailure(t *testing.T) {
	dir := t.TempDir()
	db, err := emberkv.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var out, stderr bytes.Buffer
	if code := run([]string{"-dir", dir, "-cmd", "compact"}, &out, &stderr); code != 1 || !strings.Contains(stderr.String(), "locked") {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
}

type errorWriter struct{}

func (errorWriter) Write([]byte) (int, error) { return 0, errors.New("output unavailable") }

func TestCLIOutputFailureReleasesDatabase(t *testing.T) {
	dir := t.TempDir()
	var stderr bytes.Buffer
	if code := run([]string{"-dir", dir, "-cmd", "get", "-key", "missing"}, errorWriter{}, &stderr); code != 1 {
		t.Fatalf("code=%d", code)
	}
	db, err := emberkv.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
}
