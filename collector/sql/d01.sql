SELECT jsonb_build_object('data_checksums_enabled', current_setting('data_checksums')::boolean);
