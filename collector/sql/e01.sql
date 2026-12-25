SELECT jsonb_build_object(
    'extension', e.extname,
    'installed_version', e.extversion,
    'default_version', a.default_version
)
FROM pg_catalog.pg_extension AS e
JOIN pg_catalog.pg_available_extensions AS a ON a.name = e.extname
WHERE e.extversion <> a.default_version
  AND EXISTS (
      SELECT 1 FROM pg_catalog.pg_extension_update_paths(e.extname) AS u
      WHERE u.source = e.extversion AND u.target = a.default_version AND u.path IS NOT NULL
  )
ORDER BY e.extname;
