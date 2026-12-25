SELECT jsonb_build_object(
    'schema', s.schemaname,
    'table', s.relname,
    'estimated_live_tuples', s.n_live_tup,
    'estimated_dead_tuples', s.n_dead_tup,
    'last_vacuum_at', s.last_vacuum,
    'last_autovacuum_at', s.last_autovacuum
)
FROM pg_catalog.pg_stat_user_tables AS s
ORDER BY s.schemaname, s.relname;
