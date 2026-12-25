SELECT jsonb_build_object(
    'database_xid_age', age(datfrozenxid),
    'autovacuum_freeze_max_age', current_setting('autovacuum_freeze_max_age')::integer
)
FROM pg_catalog.pg_database
WHERE datname = current_database();
