SELECT pg_advisory_xact_lock_shared(hashtextextended('external_sharing:' || $1::text, 0));
