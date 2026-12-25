\set ON_ERROR_STOP on

\if :{?teardown}
REVOKE pg_monitor FROM plainbase_monitor;
DROP ROLE plainbase_monitor;
\else
CREATE ROLE plainbase_monitor LOGIN IN ROLE pg_monitor;
\endif
