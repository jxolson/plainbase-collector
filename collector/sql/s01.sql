SELECT jsonb_build_object('role', rolname, 'can_login', rolcanlogin)
FROM pg_catalog.pg_roles
WHERE rolsuper
ORDER BY rolname;
