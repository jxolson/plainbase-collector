package collector

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const schemaVersion = "1.0.0"

//go:embed sql/*.sql
var queries embed.FS

type check struct {
	id               string
	incompleteReason string
}

var checks = []check{
	{id: "V01"}, {id: "V02"},
	{id: "B02", incompleteReason: "WAL archiving is not enabled on this server"},
	{id: "X01"}, {id: "X02"}, {id: "X03"}, {id: "X04"},
	{id: "C01"}, {id: "I01"}, {id: "I02"}, {id: "I03"},
	{id: "T01"},
	{id: "T02", incompleteReason: "one or more sequence positions are not visible to the collector"},
	{id: "S01"}, {id: "S02"}, {id: "S03"}, {id: "D01"}, {id: "E01"},
}

func (c check) sql() (string, error) {
	source, err := queries.ReadFile("sql/" + strings.ToLower(c.id) + ".sql")
	return string(source), err
}

type result struct {
	ID       string            `json:"id"`
	Status   string            `json:"status"`
	Reason   string            `json:"reason,omitempty"`
	Evidence []json.RawMessage `json:"evidence"`
}

type report struct {
	SchemaVersion string    `json:"schema_version"`
	CollectedAt   time.Time `json:"collected_at"`
	Checks        []result  `json:"checks"`
}

func dryRun(w io.Writer) error {
	for _, c := range checks {
		source, err := c.sql()
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "-- %s\n%s\n\n", c.id, strings.TrimSpace(source)); err != nil {
			return err
		}
	}
	return nil
}

var (
	errConfig  = errors.New("invalid PostgreSQL connection settings")
	errConnect = errors.New("could not connect to PostgreSQL")
)

func connect(ctx context.Context) (*pgx.Conn, error) {
	config, err := pgx.ParseConfig("")
	if err != nil {
		return nil, errConfig
	}
	config.RuntimeParams["default_transaction_read_only"] = "on"
	config.RuntimeParams["statement_timeout"] = "5000"
	config.RuntimeParams["lock_timeout"] = "1000"
	config.RuntimeParams["search_path"] = "pg_catalog"
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		return nil, errConnect
	}
	return conn, nil
}

func readOnly(ctx context.Context, conn *pgx.Conn, run func(pgx.Tx) error) error {
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '5000'"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '1000'"); err != nil {
		return err
	}
	return run(tx)
}

func collect(ctx context.Context, conn *pgx.Conn, unavailable error, catalog []check) report {
	r := report{SchemaVersion: schemaVersion, CollectedAt: time.Now().UTC(), Checks: make([]result, 0, len(catalog))}
	for _, c := range catalog {
		measurement := result{ID: c.id, Status: "not_checked", Evidence: []json.RawMessage{}}
		if unavailable != nil {
			measurement.Reason = unavailable.Error()
		} else {
			measurement = measure(ctx, conn, c)
		}
		r.Checks = append(r.Checks, measurement)
	}
	return r
}

func measure(ctx context.Context, conn *pgx.Conn, c check) result {
	r := result{ID: c.id, Status: "not_checked", Evidence: []json.RawMessage{}}
	source, err := c.sql()
	if err != nil {
		r.Reason = "check SQL is unavailable"
		return r
	}
	evidence := []json.RawMessage{}
	complete := true
	err = readOnly(ctx, conn, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, source)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item json.RawMessage
			if c.incompleteReason == "" {
				err = rows.Scan(&item)
			} else {
				var available bool
				err = rows.Scan(&item, &available)
				complete = complete && available
			}
			if err != nil {
				return err
			}
			evidence = append(evidence, item)
		}
		return rows.Err()
	})
	if err != nil {
		r.Reason = checkError(err)
		return r
	}
	r.Evidence = evidence
	if !complete {
		r.Reason = c.incompleteReason
		return r
	}
	r.Status = "checked"
	return r
}

func checkError(err error) string {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, context.Canceled):
		return "collection was canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "check timed out"
	case errors.As(err, &pgErr):
		switch pgErr.Code {
		case "42501":
			return "insufficient PostgreSQL privileges"
		case "57014":
			return "PostgreSQL canceled the check or its statement timeout elapsed"
		case "55P03":
			return "PostgreSQL could not acquire a lock before the timeout"
		case "42P01", "42703", "42883":
			return "required PostgreSQL catalog data is unavailable"
		}
	}
	return "could not read PostgreSQL catalog data"
}
