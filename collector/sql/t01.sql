SELECT jsonb_build_object('schema', s.schemaname, 'table', s.relname)
FROM pg_catalog.pg_stat_user_tables AS s
JOIN pg_catalog.pg_class AS c ON c.oid = s.relid
WHERE c.relkind IN ('r', 'p') AND NOT c.relispartition
  AND NOT EXISTS (
      SELECT 1 FROM pg_catalog.pg_index AS i
      WHERE i.indrelid = c.oid AND i.indisprimary AND i.indisvalid
  )
ORDER BY s.schemaname, s.relname;
