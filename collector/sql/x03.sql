SELECT jsonb_build_object(
    'pid', pid,
    'transaction_age_seconds', EXTRACT(EPOCH FROM statement_timestamp() - xact_start),
    'state', state
)
FROM pg_catalog.pg_stat_activity
WHERE datname = current_database()
  AND pid <> pg_backend_pid()
  AND xact_start IS NOT NULL
ORDER BY xact_start, pid;
