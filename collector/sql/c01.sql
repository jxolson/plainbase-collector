SELECT jsonb_build_object(
    'client_connections', count(*) FILTER (WHERE backend_type = 'client backend' AND pid <> pg_backend_pid()),
    'max_connections', current_setting('max_connections')::integer,
    'superuser_reserved_connections', current_setting('superuser_reserved_connections')::integer,
    'reserved_connections', COALESCE(current_setting('reserved_connections', true)::integer, 0)
)
FROM pg_catalog.pg_stat_activity;
