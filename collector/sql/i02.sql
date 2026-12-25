WITH indexes AS (
    SELECT s.schemaname, s.relname, s.indexrelname, i.indrelid, c.relam,
           i.indnatts, i.indnkeyatts, i.indisunique, i.indnullsnotdistinct, i.indimmediate,
           i.indisprimary, i.indisexclusion, con.conexclop, i.indkey, i.indcollation, i.indclass, i.indoption,
           pg_get_expr(i.indexprs, i.indrelid) AS expressions,
           pg_get_expr(i.indpred, i.indrelid) AS predicate,
           ARRAY(
               SELECT to_jsonb(a.attoptions) FROM pg_catalog.pg_attribute AS a
               WHERE a.attrelid = i.indexrelid AND a.attnum > 0 AND a.attoptions IS NOT NULL
               ORDER BY a.attnum
           ) AS opclass_options,
           ARRAY(
               SELECT a.attnum FROM pg_catalog.pg_attribute AS a
               WHERE a.attrelid = i.indexrelid AND a.attnum > 0 AND a.attoptions IS NOT NULL
               ORDER BY a.attnum
           ) AS opclass_option_positions
    FROM pg_catalog.pg_stat_user_indexes AS s
    JOIN pg_catalog.pg_index AS i ON i.indexrelid = s.indexrelid
    JOIN pg_catalog.pg_class AS c ON c.oid = s.indexrelid
    LEFT JOIN pg_catalog.pg_constraint AS con ON con.conindid = i.indexrelid AND con.contype = 'x'
    WHERE i.indisvalid
)
SELECT jsonb_build_object(
    'schema', schemaname, 'table', relname,
    'indexes', array_agg(indexrelname ORDER BY indexrelname)
)
FROM indexes
GROUP BY schemaname, relname, indrelid, relam, indnatts, indnkeyatts, indisunique,
         indnullsnotdistinct, indimmediate, indisprimary, indisexclusion, conexclop,
         indkey, indcollation, indclass, indoption, expressions, predicate,
         opclass_options, opclass_option_positions
HAVING count(*) > 1
ORDER BY schemaname, relname, min(indexrelname);
