-- Case 4's candidate for a stamped create: the trigger's lookup in
-- external_identity keeps its plan. nava_app's force_custom_plan (TICK-339)
-- reaches into the function, so section 6 as written plans it for every
-- stamped ticket. Only this function changes; its lock, lookup and checks stay.
-- Without sequential scans, so a plan made while the table is empty is a good
-- one when it has grown.
ALTER FUNCTION records_stamp_check()
    SET plan_cache_mode = force_generic_plan
    SET enable_seqscan = off;
