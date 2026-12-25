SELECT jsonb_build_object(
    'slot', slot_name,
    'slot_type', slot_type,
    'wal_status', wal_status,
    'retained_wal_bytes', pg_wal_lsn_diff(
        CASE WHEN pg_is_in_recovery()
            THEN GREATEST(pg_last_wal_receive_lsn(), pg_last_wal_replay_lsn())
            ELSE pg_current_wal_lsn()
        END,
        restart_lsn
    )
)
FROM pg_catalog.pg_replication_slots
WHERE NOT active AND restart_lsn IS NOT NULL
ORDER BY slot_name;
