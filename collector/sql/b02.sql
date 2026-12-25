SELECT jsonb_build_object(
    'archiving_enabled', current_setting('archive_mode') <> 'off',
    'archived_count', archived_count,
    'failed_count', failed_count,
    'last_archived_at', last_archived_time,
    'last_failed_at', last_failed_time,
    'stats_reset_at', stats_reset
), current_setting('archive_mode') <> 'off'
FROM pg_catalog.pg_stat_archiver;
