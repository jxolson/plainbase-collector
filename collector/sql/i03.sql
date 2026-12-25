SELECT jsonb_build_object(
    'schema', s.schemaname,
    'table', s.relname,
    'index', s.indexrelname,
    'index_bytes', pg_relation_size(s.indexrelid),
    'index_scans', s.idx_scan,
    'database_stats_reset_at', d.stats_reset,
    'is_standby', pg_is_in_recovery()
)
FROM pg_catalog.pg_stat_user_indexes AS s
JOIN pg_catalog.pg_index AS i ON i.indexrelid = s.indexrelid
JOIN pg_catalog.pg_stat_database AS d ON d.datname = current_database()
WHERE s.idx_scan = 0 AND i.indisvalid
  AND NOT EXISTS (
      SELECT 1 FROM pg_catalog.pg_constraint AS c WHERE c.conindid = s.indexrelid
  )
ORDER BY s.schemaname, s.relname, s.indexrelname;
