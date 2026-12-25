SELECT jsonb_build_object('schema', n.nspname, 'table', t.relname, 'index', ix.relname)
FROM pg_catalog.pg_index AS i
JOIN pg_catalog.pg_class AS ix ON ix.oid = i.indexrelid
JOIN pg_catalog.pg_class AS t ON t.oid = i.indrelid
JOIN pg_catalog.pg_namespace AS n ON n.oid = t.relnamespace
WHERE NOT i.indisvalid
  AND n.nspname NOT IN ('pg_catalog', 'information_schema')
  AND n.nspname !~ '^pg_toast'
  AND NOT EXISTS (
      SELECT 1 FROM pg_catalog.pg_stat_progress_create_index AS p
      WHERE p.index_relid = i.indexrelid OR p.relid = i.indrelid
  )
ORDER BY n.nspname, t.relname, ix.relname;
