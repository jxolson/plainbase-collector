package collector

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const testPassword = "plainbase-synthetic-password-marker"

func TestDryRun(t *testing.T) {
	t.Setenv("PGSSLMODE", "plainbase-invalid-ssl-mode")
	t.Setenv("PGPASSWORD", testPassword)
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"--dry-run"}, &stdout, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("dry run: code %d, stderr %q", code, &stderr)
	}
	ids := strings.Fields("V01 V02 B02 X01 X02 X03 X04 C01 I01 I02 I03 T01 T02 S01 S02 S03 D01 E01")
	files, err := queries.ReadDir("sql")
	if err != nil || len(files) != len(ids) {
		t.Fatalf("embedded files: %d, %v", len(files), err)
	}
	var expected strings.Builder
	for _, id := range ids {
		source, err := queries.ReadFile("sql/" + strings.ToLower(id) + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		expected.WriteString("-- " + id + "\n" + strings.TrimSpace(string(source)) + "\n\n")
	}
	if stdout.String() != expected.String() {
		t.Fatal("dry run did not print each complete embedded query in check order")
	}
	assertNoMarkers(t, stdout.String(), testPassword, "plainbase-invalid-ssl-mode")
}

func TestConnectionFailureProducesSanitizedReport(t *testing.T) {
	socket, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	go func() {
		for {
			conn, err := socket.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	host, port, err := net.SplitHostPort(socket.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PGHOST", host)
	t.Setenv("PGPORT", port)
	t.Setenv("PGUSER", "plainbase_test")
	t.Setenv("PGDATABASE", "postgres")
	t.Setenv("PGSSLMODE", "disable")
	t.Setenv("PGSERVICE", "")
	t.Setenv("PGTARGETSESSIONATTRS", "")
	t.Setenv("PGPASSWORD", testPassword)

	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), nil, &stdout, &stderr); code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	for _, result := range schemaReport(t, stdout.Bytes()).Checks {
		if result.Status != "not_checked" || result.Reason != "could not connect to PostgreSQL" || len(result.Evidence) != 0 {
			t.Fatalf("%s: unexpected connection failure result", result.ID)
		}
	}
	assertNoMarkers(t, stdout.String()+stderr.String(), testPassword, host, "postgresql://", "host=", "plainbase_test")

	dir := t.TempDir()
	existing := filepath.Join(dir, "existing.json")
	if err := os.WriteFile(existing, []byte("existing report"), 0600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing.json")
	for _, path := range []string{existing, missing} {
		stdout.Reset()
		stderr.Reset()
		if code := Run(context.Background(), []string{"--output", path}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
		if stdout.Len() != 0 || stderr.String() != "could not connect to PostgreSQL\n" {
			t.Fatal("expected a sanitized connection error and no stdout")
		}
	}
	if data, err := os.ReadFile(existing); err != nil || string(data) != "existing report" {
		t.Fatal("failed connection changed the existing report")
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed connection created a report")
	}
}

func TestCheckErrorRedactsAllServerFields(t *testing.T) {
	host := "192.0.2.99"
	dsn := "postgresql://user:" + testPassword + "@" + host + "/fixture"
	err := &pgconn.PgError{Code: "42501", Message: dsn, Detail: testPassword, Hint: host}
	if got := checkError(err); got != "insufficient PostgreSQL privileges" {
		t.Fatal("expected a static permission error")
	}
	if got := checkError(errors.New(dsn)); got != "could not read PostgreSQL catalog data" {
		t.Fatal("expected a static fallback error")
	}
}

func TestArgumentErrorsDoNotEchoInput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"--" + testPassword}, &stdout, &stderr); code != 2 {
		t.Fatalf("argument error exit code = %d, want 2", code)
	}
	if stdout.Len() != 0 || stderr.String() != "invalid arguments; see --help\n" {
		t.Fatal("expected a static argument error without stdout")
	}
	assertNoMarkers(t, stderr.String(), testPassword)
}

func TestWriteReportReplacesFilePrivately(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")
	if err := os.WriteFile(path, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := writeReport(path, func(w io.Writer) error {
		_, err := io.WriteString(w, "new")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "new" {
		t.Fatal("report was not replaced")
	}
	if info, err := os.Stat(path); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("report mode = %o, want 600", info.Mode().Perm())
	}
}

func TestWriteReportPreservesFileOnPartialWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")
	if err := os.WriteFile(path, []byte("original report"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeReport(path, func(w io.Writer) error {
		if _, err := io.WriteString(w, "incomplete data"); err != nil {
			t.Fatal(err)
		}
		return io.ErrShortWrite
	}); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("want write failure, got %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original report" {
		t.Fatal("failed write changed the original report")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || files[0].Name() != "report.json" {
		t.Fatal("failed write left a temporary file")
	}
}

func schemaReport(t *testing.T, data []byte) report {
	t.Helper()
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	schema, err := compiler.Compile("../schemas/collector-output.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(instance); err != nil {
		t.Fatal(err)
	}
	return decodeReport(t, data)
}

func assertNoMarkers(t *testing.T, output string, markers ...string) {
	t.Helper()
	for i, marker := range markers {
		if marker != "" && strings.Contains(output, marker) {
			t.Errorf("sensitive marker %d appeared in collector output", i+1)
		}
	}
}
