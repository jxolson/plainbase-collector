SELECT jsonb_build_object(
    'public_create', EXISTS (
        SELECT 1
        FROM aclexplode(COALESCE(nspacl, acldefault('n', nspowner))) AS acl
        WHERE acl.grantee = 0 AND acl.privilege_type = 'CREATE'
    )
)
FROM pg_catalog.pg_namespace
WHERE nspname = 'public';
