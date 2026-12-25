package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func decodeReport(t *testing.T, data []byte) report {
	t.Helper()
	var r report
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPostgreSQL(t *testing.T) {
	if os.Getenv("PLAINBASE_INTEGRATION") != "1" {
		t.Skip("set PLAINBASE_INTEGRATION=1 with a disposable PostgreSQL instance")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, "")
	if err != nil {
		t.Fatal("could not connect to integration PostgreSQL as administrator")
	}
	t.Cleanup(func() { admin.Close(ctx) })

	var version string
	if err := admin.QueryRow(ctx, "SHOW server_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	t.Logf("PostgreSQL %s", version)

	execSQL := func(t *testing.T, sql string) {
		t.Helper()
		if _, err := admin.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}

	execSQL(t, `
		CREATE SCHEMA plainbase_fixture;
		CREATE TABLE plainbase_fixture.customer_records (
			id smallserial PRIMARY KEY, amount integer, note text
		);
		INSERT INTO plainbase_fixture.customer_records (amount, note)
			VALUES (1, 'plainbase-row-value-marker');
		CREATE INDEX exact_a ON plainbase_fixture.customer_records ((amount + 1)) WHERE amount > 0;
		CREATE INDEX exact_b ON plainbase_fixture.customer_records ((amount + 1)) WHERE amount > 0;
		CREATE INDEX different ON plainbase_fixture.customer_records ((amount + 1)) WHERE amount > 1;
		CREATE TABLE plainbase_fixture.no_pk (id integer) PARTITION BY RANGE (id);
		CREATE TABLE plainbase_fixture.no_pk_child PARTITION OF plainbase_fixture.no_pk
			FOR VALUES FROM (0) TO (10);
	`)
	t.Cleanup(func() { execSQL(t, "DROP SCHEMA plainbase_fixture CASCADE") })

	t.Run("privileged_connection_is_read_only", func(t *testing.T) {
		conn, err := connect(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(ctx)
		var superuser bool
		if err := conn.QueryRow(ctx, "SELECT rolsuper FROM pg_roles WHERE rolname = current_user").Scan(&superuser); err != nil || !superuser {
			t.Fatal("test must exercise a superuser connection")
		}
		var startupStatement, startupLock string
		if err := conn.QueryRow(ctx, `SELECT current_setting('statement_timeout'),
			current_setting('lock_timeout')`).Scan(&startupStatement, &startupLock); err != nil {
			t.Fatal(err)
		}
		if startupStatement != "5s" || startupLock != "1s" {
			t.Fatalf("unexpected startup timeouts: statement=%s, lock=%s", startupStatement, startupLock)
		}
		if _, err := conn.Exec(ctx, "SET statement_timeout = 0; SET lock_timeout = 0"); err != nil {
			t.Fatal(err)
		}
		write := "INSERT INTO plainbase_fixture.customer_records (amount) VALUES (2)"
		_, err = conn.Exec(ctx, write)
		requireSQLState(t, err, "25006")
		err = readOnly(ctx, conn, func(tx pgx.Tx) error {
			var readOnly, statementTimeout, lockTimeout string
			err := tx.QueryRow(ctx, `SELECT current_setting('transaction_read_only'),
				current_setting('statement_timeout'), current_setting('lock_timeout')`).
				Scan(&readOnly, &statementTimeout, &lockTimeout)
			if err != nil {
				return err
			}
			if readOnly != "on" || statementTimeout != "5s" || lockTimeout != "1s" {
				t.Fatalf("unexpected transaction settings: %s, %s, %s", readOnly, statementTimeout, lockTimeout)
			}
			_, err = tx.Exec(ctx, write)
			return err
		})
		requireSQLState(t, err, "25006")
		var count int
		if err := admin.QueryRow(ctx, "SELECT count(*) FROM plainbase_fixture.customer_records").Scan(&count); err != nil || count != 1 {
			t.Fatalf("write changed the fixture: count=%d, error=%v", count, err)
		}
	})

	runRoleSQL(t)
	t.Cleanup(func() {
		runRoleSQL(t, "--set=teardown=1")
		var exists bool
		if err := admin.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_roles WHERE rolname = 'plainbase_monitor')").Scan(&exists); err != nil || exists {
			t.Fatalf("monitoring role was not removed: exists=%t, error=%v", exists, err)
		}
	})
	execSQL(t, "GRANT USAGE ON SCHEMA plainbase_fixture TO PUBLIC")

	activityConn, err := pgx.Connect(ctx, "")
	if err != nil {
		t.Fatal("could not connect to integration PostgreSQL for the activity fixture")
	}
	t.Cleanup(func() { activityConn.Close(ctx) })
	activity, err := activityConn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = activity.Rollback(ctx) })
	if _, err := activity.Exec(ctx, "SELECT 'plainbase-query-text-marker'"); err != nil {
		t.Fatal(err)
	}

	t.Run("pg_monitor_collects_every_check", func(t *testing.T) {
		t.Setenv("PGUSER", "plainbase_monitor")
		t.Setenv("PGPASSWORD", testPassword)
		conn, err := connect(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(ctx)

		var grants []string
		if err := conn.QueryRow(ctx, `SELECT ARRAY(
			SELECT parent.rolname FROM pg_auth_members m
			JOIN pg_roles parent ON parent.oid = m.roleid
			WHERE m.member = (SELECT oid FROM pg_roles WHERE rolname = current_user)
		)`).Scan(&grants); err != nil || !reflect.DeepEqual(grants, []string{"pg_monitor"}) {
			t.Fatalf("unexpected role grants: %v, error=%v", grants, err)
		}
		_, err = conn.Exec(ctx, "SELECT note FROM plainbase_fixture.customer_records")
		requireSQLState(t, err, "42501")

		path := filepath.Join(t.TempDir(), "report.json")
		data := runMonitor(t, path)
		r := schemaReport(t, data)
		for _, measurement := range r.Checks {
			switch measurement.ID {
			case "T02":
				if measurement.Status != "not_checked" || measurement.Reason != "one or more sequence positions are not visible to the collector" || len(measurement.Evidence) != 1 {
					t.Fatalf("expected partial sequence evidence: %+v", measurement)
				}
			case "B02":
				if len(measurement.Evidence) != 1 || (measurement.Status != "checked" && measurement.Reason != "WAL archiving is not enabled on this server") {
					t.Fatalf("expected a successful query of archiver statistics: %+v", measurement)
				}
			default:
				if measurement.Status != "checked" {
					t.Errorf("%s: %s", measurement.ID, measurement.Reason)
				}
			}
		}
		var evidence = make(map[string][]json.RawMessage)
		for _, measurement := range r.Checks {
			evidence[measurement.ID] = measurement.Evidence
		}
		if len(evidence["I01"]) != 0 {
			t.Fatal("expected no invalid indexes in a clean fixture")
		}
		if len(evidence["X03"]) == 0 {
			t.Fatal("expected the open fixture transaction in the activity snapshot")
		}
		var duplicate struct{ Indexes []string }
		if len(evidence["I02"]) != 1 || json.Unmarshal(evidence["I02"][0], &duplicate) != nil ||
			!reflect.DeepEqual(duplicate.Indexes, []string{"exact_a", "exact_b"}) {
			t.Fatal("the duplicate check did not distinguish different predicates")
		}
		var missingPK struct{ Table string }
		if len(evidence["T01"]) != 1 || json.Unmarshal(evidence["T01"][0], &missingPK) != nil ||
			missingPK.Table != "no_pk" {
			t.Fatal("expected the partitioned table once, without its partition")
		}
	})

	t.Run("failed_check_does_not_stop_later_checks", func(t *testing.T) {
		execSQL(t, "REVOKE SELECT ON pg_catalog.pg_stat_progress_create_index FROM PUBLIC")
		t.Cleanup(func() { execSQL(t, "GRANT SELECT ON pg_catalog.pg_stat_progress_create_index TO PUBLIC") })
		t.Setenv("PGUSER", "plainbase_monitor")
		t.Setenv("PGPASSWORD", testPassword)
		r := schemaReport(t, runMonitor(t, ""))
		for _, measurement := range r.Checks {
			switch measurement.ID {
			case "I01":
				if measurement.Status != "not_checked" || measurement.Reason != "insufficient PostgreSQL privileges" || len(measurement.Evidence) != 0 {
					t.Fatalf("expected a sanitized permission failure: %+v", measurement)
				}
			case "I02", "I03", "T01", "S01", "S02", "S03", "D01", "E01":
				if measurement.Status != "checked" {
					t.Errorf("%s did not complete after the I01 failure: %s", measurement.ID, measurement.Reason)
				}
			}
		}
	})

	t.Run("invalid_indexes_include_partitioned_parents_but_exclude_active_builds", func(t *testing.T) {
		execSQL(t, `
			CREATE INDEX invalid_parent ON ONLY plainbase_fixture.no_pk (id);
			CREATE TABLE plainbase_fixture.build_fixture (id integer);
			INSERT INTO plainbase_fixture.build_fixture VALUES (1), (1);
		`)
		_, err := admin.Exec(ctx, "CREATE UNIQUE INDEX CONCURRENTLY invalid_build ON plainbase_fixture.build_fixture (id)")
		requireSQLState(t, err, "23505")

		buildConn, err := pgx.Connect(ctx, "")
		if err != nil {
			t.Fatal("could not open index build connection")
		}
		defer buildConn.Close(ctx)
		blockerConn, err := pgx.Connect(ctx, "")
		if err != nil {
			t.Fatal("could not open index blocker connection")
		}
		defer blockerConn.Close(ctx)
		blocker, err := blockerConn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer blocker.Rollback(ctx)
		if _, err := blocker.Exec(ctx, "LOCK TABLE plainbase_fixture.build_fixture IN ROW EXCLUSIVE MODE"); err != nil {
			t.Fatal(err)
		}

		buildCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		done := make(chan struct{})
		var buildErr error
		go func() {
			defer close(done)
			_, buildErr = buildConn.Exec(buildCtx, "CREATE INDEX CONCURRENTLY active_build ON plainbase_fixture.build_fixture (id)")
		}()
		defer func() {
			cancel()
			<-done
		}()

		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			var active bool
			err := admin.QueryRow(buildCtx, `SELECT EXISTS (
				SELECT 1 FROM pg_stat_progress_create_index
				WHERE relid = 'plainbase_fixture.build_fixture'::regclass
				AND index_relid <> 'plainbase_fixture.invalid_build'::regclass
			)`).Scan(&active)
			if err != nil {
				t.Fatal(err)
			}
			if active {
				break
			}
			select {
			case <-done:
				t.Fatalf("index build finished before the progress check: %v", buildErr)
			case <-buildCtx.Done():
				t.Fatal("index build did not appear in the progress view")
			case <-ticker.C:
			}
		}

		t.Setenv("PGUSER", "plainbase_monitor")
		conn, err := connect(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(ctx)
		measurement := measure(ctx, conn, check{id: "I01"})
		var index struct{ Index string }
		if measurement.Status != "checked" || len(measurement.Evidence) != 1 ||
			json.Unmarshal(measurement.Evidence[0], &index) != nil || index.Index != "invalid_parent" {
			t.Fatalf("expected only the invalid partitioned index while an index build was active: %+v", measurement)
		}

		if err := blocker.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		<-done
		if buildErr != nil {
			t.Fatal(buildErr)
		}
		measurement = measure(ctx, conn, check{id: "I01"})
		if measurement.Status != "checked" || len(measurement.Evidence) != 2 ||
			json.Unmarshal(measurement.Evidence[0], &index) != nil || index.Index != "invalid_build" {
			t.Fatalf("expected the invalid index to reappear after the build completed: %+v", measurement)
		}
	})

	t.Run("duplicate_indexes_distinguish_exclusion_operators", func(t *testing.T) {
		execSQL(t, `
			CREATE TABLE plainbase_fixture.exclusions (
				span int4range,
				CONSTRAINT spans_overlap_a EXCLUDE USING gist (span WITH &&),
				CONSTRAINT spans_adjacent EXCLUDE USING gist (span WITH -|-)
			);
			ALTER TABLE plainbase_fixture.exclusions
				ADD CONSTRAINT spans_overlap_b EXCLUDE USING gist (span WITH &&);
		`)
		t.Setenv("PGUSER", "plainbase_monitor")
		conn, err := connect(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(ctx)
		measurement := measure(ctx, conn, check{id: "I02"})
		if measurement.Status != "checked" {
			t.Fatalf("could not measure duplicate indexes: %s", measurement.Reason)
		}
		var groups [][]string
		for _, row := range measurement.Evidence {
			var group struct {
				Table   string
				Indexes []string
			}
			if err := json.Unmarshal(row, &group); err != nil {
				t.Fatal(err)
			}
			if group.Table == "exclusions" {
				groups = append(groups, group.Indexes)
			}
		}
		if !reflect.DeepEqual(groups, [][]string{{"spans_overlap_a", "spans_overlap_b"}}) {
			t.Fatalf("unexpected duplicate exclusions: %v", groups)
		}
	})
}

func runRoleSQL(t *testing.T, args ...string) {
	t.Helper()
	args = append([]string{"--no-psqlrc", "--no-password", "--file=../docs/create-role.sql"}, args...)
	if out, err := exec.Command("psql", args...).CombinedOutput(); err != nil {
		t.Fatalf("role SQL failed: %v: %s", err, out)
	}
}

func requireSQLState(t *testing.T, err error, code string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != code {
		t.Fatalf("expected PostgreSQL SQLSTATE %s, got %v", code, err)
	}
}

func runMonitor(t *testing.T, path string) []byte {
	t.Helper()
	var stdout, stderr bytes.Buffer
	var args []string
	if path != "" {
		args = []string{"--output", path}
	}
	if code := Run(context.Background(), args, &stdout, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("collector failed: code=%d, stderr=%q", code, &stderr)
	}
	data := stdout.Bytes()
	if path != "" {
		if stdout.Len() != 0 {
			t.Fatal("unexpected stdout with --output")
		}
		var err error
		data, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	assertNoMarkers(t, string(data)+stderr.String(), testPassword, os.Getenv("PGHOST"), "postgresql://", "host=",
		"plainbase-row-value-marker", "plainbase-query-text-marker")
	return data
}
