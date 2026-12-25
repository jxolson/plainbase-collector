SELECT jsonb_build_object('server_ssl_enabled', current_setting('ssl')::boolean);
