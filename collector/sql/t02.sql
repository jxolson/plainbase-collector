SELECT jsonb_build_object(
    'schema', s.schemaname,
    'sequence', s.sequencename,
    'last_value', s.last_value,
    'min_value', s.min_value,
    'max_value', s.max_value,
    'increment_by', s.increment_by,
    'cycle', s.cycle,
    'owning_column_base_type', CASE WHEN a.attnum IS NOT NULL
        THEN format_type(COALESCE(NULLIF(t.typbasetype, 0), t.oid), NULL)
    END
), has_sequence_privilege(c.oid, 'SELECT, USAGE')
   AND NOT (c.relpersistence = 'u' AND pg_is_in_recovery())
FROM pg_catalog.pg_sequences AS s
JOIN pg_catalog.pg_namespace AS n ON n.nspname = s.schemaname
JOIN pg_catalog.pg_class AS c ON c.relnamespace = n.oid AND c.relname = s.sequencename AND c.relkind = 'S'
LEFT JOIN pg_catalog.pg_depend AS d
  ON d.classid = 'pg_catalog.pg_class'::regclass AND d.objid = c.oid
 AND d.refclassid = 'pg_catalog.pg_class'::regclass AND d.refobjsubid > 0
 AND d.deptype IN ('a', 'i')
LEFT JOIN pg_catalog.pg_attribute AS a ON a.attrelid = d.refobjid AND a.attnum = d.refobjsubid
LEFT JOIN pg_catalog.pg_type AS t ON t.oid = a.atttypid
ORDER BY s.schemaname, s.sequencename;
